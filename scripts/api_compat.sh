#!/usr/bin/env bash
# Checks that the generated API stays compatible with a release, the latest one by default.
#
# The fixtures in examples and generator/testfiles of the release tag are generated twice, in two
# temporary copies: with the volcago of the release and with the volcago of this checkout. apidiff
# then compares the API of the two outputs. The script fails on an incompatible change, such as a
# removed method, and when this checkout cannot generate a fixture of the release. Since the inputs
# come from the tag, changing the fixtures in a later commit does not remove a case from the check.
#
# The tag must be in the local repository (git fetch --tags).
#
# Usage: scripts/api_compat.sh [version]
set -euo pipefail
unset CDPATH TAR_OPTIONS

# golang.org/x/exp has no tags; the pseudo-version pins a commit of 2026-11-13.
apidiff_version=v0.0.0-20261113113407-e3970619a1a4
modules=(examples generator/testfiles)

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
export GOWORK=off GOFLAGS=-mod=readonly GOPACKAGESDRIVER=off

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

base="${1:-$(cd "$tmp" && go list -m -f '{{.Version}}' github.com/go-generalize/volcago@latest)}"
if ! git rev-parse -q --verify "refs/tags/$base^{commit}" >/dev/null; then
	echo "tag $base is not in the repository; run git fetch --tags" >&2
	exit 1
fi
mockgen_version="$(sed -n 's/^MOCKGEN_VERSION := //p' Makefile)"
echo "Comparing the generated API with volcago $base"

mkdir "$tmp/released" "$tmp/current"
GOBIN="$tmp/released" go install "github.com/go-generalize/volcago/cmd/volcago@$base"
go build -o "$tmp/current/volcago" ./cmd/volcago
GOBIN="$tmp/tools" go install "golang.org/x/exp/cmd/apidiff@$apidiff_version"
GOBIN="$tmp/tools" go install "go.uber.org/mock/mockgen@$mockgen_version"

# Writes the fixtures of the tag to $tmp/fixtures-$1 and generates them with the volcago in $tmp/$1.
# The directives in examples call ../bin/volcago and ../../bin/mockgen.
generate() {
	local side="$1" dir="$tmp/fixtures-$1"
	mkdir "$dir"
	git archive "refs/tags/$base" "${modules[@]}" | tar -x -C "$dir"
	mkdir "$dir/bin"
	cp "$tmp/$side/volcago" "$tmp/tools/mockgen" "$dir/bin/"
	for m in "${modules[@]}"; do
		(
			cd "$dir/$m"
			find . -name '*_gen.go' -type f -delete
			if ! PATH="$dir/bin:$PATH" go generate -run '^//go:generate (\.\./)*(bin/)?volcago ' ./...; then
				echo "the $side volcago cannot generate the fixtures of $base in $m" >&2
				exit 1
			fi
			if [ -z "$(find . -name '*_gen.go' -type f)" ]; then
				echo "the $side volcago generated nothing in $m" >&2
				exit 1
			fi
		)
	done
}
generate released
generate current

status=0
for m in "${modules[@]}"; do
	modpath="$(cd "$tmp/fixtures-released/$m" && go list -m)"
	export_file="$tmp/$(echo "$m" | tr / _).export"
	(cd "$tmp/fixtures-released/$m" && "$tmp/tools/apidiff" -m -w "$export_file" "$modpath")
	report="$(cd "$tmp/fixtures-current/$m" && "$tmp/tools/apidiff" -m -incompatible "$export_file" "$modpath")"
	if [ -n "$report" ]; then
		echo "Incompatible changes to the generated API in $m since $base:"
		echo "$report"
		status=1
	fi
done

if [ "$status" -eq 0 ]; then
	echo "The generated API is compatible with $base"
fi
exit "$status"
