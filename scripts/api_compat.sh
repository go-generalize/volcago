#!/usr/bin/env bash
# Checks that the generated API stays compatible with a release, the latest one by default.
#
# The fixtures in examples and generator/testfiles are generated again in a temporary copy of HEAD
# with the volcago of the release, and apidiff compares the API of that output with the generated
# files in the checkout. The script fails on an incompatible change, such as a removed method.
# Fixtures that the release cannot generate make it fail too.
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
mockgen_version="$(sed -n 's/^MOCKGEN_VERSION := //p' Makefile)"
echo "Comparing the generated API with volcago $base"

GOBIN="$tmp/bin" go install "github.com/go-generalize/volcago/cmd/volcago@$base"
GOBIN="$tmp/bin" go install "golang.org/x/exp/cmd/apidiff@$apidiff_version"
GOBIN="$tmp/bin" go install "go.uber.org/mock/mockgen@$mockgen_version"

# The directives in examples call ../bin/volcago and ../../bin/mockgen.
old="$tmp/old"
mkdir "$old"
git archive HEAD | tar -x -C "$old"
mkdir -p "$old/bin"
cp "$tmp/bin/volcago" "$tmp/bin/mockgen" "$old/bin/"

status=0
for m in "${modules[@]}"; do
	(
		cd "$old/$m"
		find . -name '*_gen.go' -type f -delete
		PATH="$tmp/bin:$PATH" go generate -run '^//go:generate (\.\./)*(bin/)?volcago ' ./...
		if [ -z "$(find . -name '*_gen.go' -type f)" ]; then
			echo "volcago $base generated nothing in $m" >&2
			exit 1
		fi
	)

	modpath="$(cd "$m" && go list -m)"
	export_file="$tmp/$(echo "$m" | tr / _).export"
	(cd "$old/$m" && "$tmp/bin/apidiff" -m -w "$export_file" "$modpath")
	report="$(cd "$m" && "$tmp/bin/apidiff" -m -incompatible "$export_file" "$modpath")"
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
