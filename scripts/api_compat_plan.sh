#!/usr/bin/env bash
# Prints on one line what a run of scripts/api_compat.sh depends on: the version to be released, its
# parts and the commit of each release tag among them. CI lists the parts once and runs each in a job
# of its own; every job requires the same plan, so that none compares other releases.
# The environment is that of scripts/api_compat.sh (API_COMPAT_VERSION).
set -euo pipefail
cd "$(dirname "$0")/.."
version="$(API_COMPAT_PRINT_VERSION=1 scripts/api_compat.sh)"
parts="$(API_COMPAT_PRINT_PARTS=1 scripts/api_compat.sh)"
plan=("$version")
while IFS= read -r part; do
	if [ "$part" = head ] || [ "$part" = all ]; then
		plan+=("$part")
	else
		plan+=("$part=$(git rev-parse "refs/tags/$part^{commit}")")
	fi
done <<<"$parts"
printf '%s\n' "${plan[*]}"
