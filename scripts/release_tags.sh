#!/usr/bin/env bash
# Prints the release tags of the major version of VERSION in REPO, a URL or a path, other than VERSION
# itself, each with its commit and whether GH_REPO has published a release of it, sorted:
#   GH_REPO=owner/name scripts/release_tags.sh REPO VERSION
#
# The release workflow records them when it builds and requires the same wherever it checks and
# before it publishes, so that no earlier release appears, moves or becomes published unchecked
# meanwhile. Any failure to read them fails.
set -euo pipefail

repo="$1" version="$2"
: "${GH_REPO:?}"
major="${version%%.*}"
refs="$(git ls-remote --tags "$repo")"
published="$(gh api --paginate "repos/$GH_REPO/releases" --jq '.[] | select(.draft | not) | .tag_name')"
awk -v m="$major" -v v="$version" -v published="$published" '
	BEGIN {
		n = split(published, list, "\n")
		for (i = 1; i <= n; i++) {
			released[list[i]] = 1
		}
	}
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
			print t, commit[t], (t in released ? "published" : "unpublished")
		}
	}' <<<"$refs" | sort
