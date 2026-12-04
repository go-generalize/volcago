#!/usr/bin/env bash
# Checks that the generated API stays compatible with the v1 releases.
#
# For each release, the fixtures in examples and generator/testfiles of its tag are generated twice,
# in temporary copies: with the volcago of the release and with the volcago of this checkout.
# apidiff then compares the API of the two outputs. The fixtures of HEAD are compared the same way
# with the last release, for the cases added since then. The script fails on an incompatible change,
# such as a removed method, and when a fixture cannot be generated. Since the inputs come from the
# tags, and every release since the first one checked is compared, removing a fixture in a later
# commit or release does not take a released case out of the check. A fixture at HEAD that uses a
# feature the last release does not have declares the first release that generates it, with a line
#   //api-compat:since v1.14.0
# in its file; its directives are left out of the comparison of HEAD with an older release. The
# tags are always compared in full.
#
# The tags must be in the local repository (git fetch --tags).
#
# Usage: scripts/api_compat.sh [version...]
#   Without arguments, every v1 release from v1.13.1 on is compared.
set -euo pipefail
unset CDPATH TAR_OPTIONS

# The first release compared. The fixtures of older releases are not set up for this script.
first_release=v1.13.1
# golang.org/x/exp has no tags; the pseudo-version pins a commit of 2026-11-13.
apidiff_version=v0.0.0-20261113113407-e3970619a1a4
modules=(examples generator/testfiles)
# The volcago directives: the command is volcago, by name or by a path such as ../bin/volcago.
directive='^//go:generate[[:blank:]]+([^[:blank:]]*/)?volcago([[:blank:]]|$)'
# The mockgen directives that the generated files carry, as in scripts/gen_samples.sh.
mockgen_directive='^//go:generate[[:space:]]+([^[:space:]]*/)?mockgen[[:space:]]'

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
export GOWORK=off GOFLAGS=-mod=readonly GOPACKAGESDRIVER=off

if [ "$#" -gt 0 ]; then
	releases=("$@")
else
	releases=()
	while IFS= read -r v; do
		releases+=("$v")
	done < <(git tag --list 'v1.*' | grep -E '^v1\.[0-9]+\.[0-9]+$' | sort -V |
		sed -n "/^$first_release\$/,\$p")
	if [ "${#releases[@]}" -eq 0 ]; then
		echo "no release tags from $first_release on; run git fetch --tags" >&2
		exit 1
	fi
fi
for v in "${releases[@]}"; do
	if ! git rev-parse -q --verify "refs/tags/$v^{commit}" >/dev/null; then
		echo "tag $v is not in the repository; run git fetch --tags" >&2
		exit 1
	fi
done

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

mockgen_version="$(sed -n 's/^MOCKGEN_VERSION := //p' Makefile)"
mkdir "$tmp/current"
go build -o "$tmp/current/volcago" ./cmd/volcago
GOBIN="$tmp/tools" go install "golang.org/x/exp/cmd/apidiff@$apidiff_version"
GOBIN="$tmp/tools" go install "go.uber.org/mock/mockgen@$mockgen_version"

# generate NAME REF SIDE [VERSION] writes the fixtures of REF to $tmp/NAME/SIDE, generates them with
# the volcago in $tmp/SIDE and runs the mockgen directives of the output. With VERSION, the volcago
# directives of the files that declare a later first release (//api-compat:since) are removed
# first. The directives in examples call ../bin/volcago and ../../bin/mockgen.
generate() {
	local name="$1" ref="$2" side="$3" version="${4:-}" dir="$tmp/$1/$3"
	mkdir -p "$dir"
	git archive "$ref" "${modules[@]}" | tar -x -C "$dir"
	if [ -n "$version" ]; then
		skip_newer_fixtures "$dir" "$version"
	fi
	mkdir "$dir/bin"
	cp "$tmp/$side/volcago" "$tmp/tools/mockgen" "$dir/bin/"
	for m in "${modules[@]}"; do
		(
			cd "$dir/$m"
			find . -name '*_gen.go' -type f -delete
			# Every volcago directive must run, or a case would drop out silently.
			want="$(grep -rE --include='*.go' '^//go:generate[[:space:]].*volcago' . | wc -l)"
			# go generate -n prints the commands to stderr.
			got="$(PATH="$dir/bin:$PATH" go generate -n -run "$directive" ./... 2>&1 >/dev/null | wc -l)"
			if [ "$want" -eq 0 ] || [ "$want" -ne "$got" ]; then
				echo "$name $m: $want volcago directives, $got selected" >&2
				exit 1
			fi
			if ! PATH="$dir/bin:$PATH" go generate -run "$directive" ./...; then
				echo "the $side volcago cannot generate the fixtures of $name in $m" >&2
				if [ "$name" = HEAD ] && [ "$side" = released ]; then
					echo "a fixture for a feature of the next release declares it: //api-compat:since vX.Y.Z" >&2
				fi
				exit 1
			fi
			# The mocks are part of the generated API.
			if ! PATH="$dir/bin:$PATH" go generate -run "$mockgen_directive" ./...; then
				echo "mockgen failed on the output of the $side volcago for $name in $m" >&2
				exit 1
			fi
		)
	done
}

# skip_newer_fixtures DIR VERSION removes the volcago directives of the files under DIR that declare
# a first release later than VERSION.
skip_newer_fixtures() {
	local dir="$1" version="$2" file since
	while IFS= read -r file; do
		since="$(sed -n 's|^//api-compat:since \(v[0-9][0-9.]*\)$|\1|p' "$file")"
		if ! [[ "$since" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
			echo "$file: malformed //api-compat:since line" >&2
			exit 1
		fi
		if [ "$since" != "$version" ] &&
			[ "$(printf '%s\n%s\n' "$version" "$since" | sort -V | tail -n 1)" = "$since" ]; then
			echo "Leaving out ${file#"$dir"/}, generated from $since on"
			sed -E -i.orig "\#$directive#d" "$file"
			rm "$file.orig"
		fi
	done < <(grep -rl --include='*.go' '^//api-compat:since' "$dir")
}

# compare NAME REF VERSION [SKIP] generates the fixtures of REF with volcago VERSION and with the
# volcago of this checkout, and compares their API. With SKIP, set to VERSION, the fixtures that
# declare a later first release are left out.
compare() {
	local name="$1" ref="$2" version="$3" skip_from="${4:-}"
	echo "Comparing the generated API with volcago $version, fixtures of $name"
	mkdir "$tmp/released"
	GOBIN="$tmp/released" go install "github.com/go-generalize/volcago/cmd/volcago@$version"
	generate "$name" "$ref" released "$skip_from"
	generate "$name" "$ref" current "$skip_from"
	rm -r "$tmp/released"

	for m in "${modules[@]}"; do
		modpath="$(cd "$tmp/$name/released/$m" && go list -m)"
		export_file="$tmp/$name/$(echo "$m" | tr / _).export"
		(cd "$tmp/$name/released/$m" && "$tmp/tools/apidiff" -m -w "$export_file" "$modpath")
		report="$(cd "$tmp/$name/current/$m" && "$tmp/tools/apidiff" -m -incompatible "$export_file" "$modpath")"
		if [ -n "$report" ]; then
			echo "Incompatible changes to the generated API in $m, fixtures of $name, since $version:"
			echo "$report"
			status=1
		fi
	done
}

status=0
for v in "${releases[@]}"; do
	compare "$v" "refs/tags/$v" "$v"
done
# The fixtures of HEAD cover the cases added since the last release. They run with that release.
last="${releases[${#releases[@]}-1]}"
compare HEAD HEAD "$last" "$last"

if [ "$status" -eq 0 ]; then
	echo "The generated API is compatible with ${releases[*]}"
fi
exit "$status"
