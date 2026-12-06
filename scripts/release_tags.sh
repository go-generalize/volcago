#!/usr/bin/env bash
# Prints the release tags of the major version of VERSION in REPO, a URL or a path, other than VERSION
# itself, each with its commit, sorted:
#   scripts/release_tags.sh REPO VERSION
#
# The release workflow records them when it builds and requires the same tags wherever it checks
# and before it publishes, so that no earlier release appears unchecked meanwhile.
set -euo pipefail

repo="$1" version="$2"
major="${version%%.*}"
git ls-remote --tags "$repo" | awk -v m="$major" -v v="$version" '
	{
		ref = $2
		sub("^refs/tags/", "", ref)
		peeled = sub(/\^\{\}$/, "", ref)
		if (ref !~ ("^" m "\\.[0-9]+\\.[0-9]+$") || ref == v) {
			next
		}
		# The peeled line of an annotated tag names its commit.
		if (peeled || !(ref in commit)) {
			commit[ref] = $1
		}
	}
	END {
		for (t in commit) {
			print t, commit[t]
		}
	}' | sort
