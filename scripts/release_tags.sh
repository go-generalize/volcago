#!/usr/bin/env bash
# Prints the release tags of the major version of VERSION in REPO, a URL or a path, other than VERSION
# itself, each with its commit and whether GH_REPO has published a release of it, sorted; with
# lower, only those of lower versions, the baselines of VERSION; with side, all of them, each followed
# by lower or higher, from one reading:
#   GH_REPO=owner/name scripts/release_tags.sh REPO VERSION [lower|side]
#
# The release workflow records them when it builds and requires the same wherever it checks and
# before it publishes, so that no earlier release appears, moves or becomes published unchecked
# meanwhile. Any failure to read them fails.
set -euo pipefail

repo="$1" version="$2" only="${3:-}"
: "${GH_REPO:?}"
major="${version%%.*}"
refs="$(git ls-remote --tags "$repo")"
published="$(gh api --paginate "repos/$GH_REPO/releases" --jq '.[] | select(.draft | not) | .tag_name')"
# The list goes through the environment: the awk of macOS refuses a newline in a -v value.
PUBLISHED="$published" awk -v m="$major" -v v="$version" -v only="$only" '
	# lower tells whether the version a is lower than b, both vX.Y.Z.
	function lower(a, b,    x, y, i) {
		split(substr(a, 2), x, ".")
		split(substr(b, 2), y, ".")
		for (i = 1; i <= 3; i++) {
			if (x[i] + 0 != y[i] + 0) {
				return x[i] + 0 < y[i] + 0
			}
		}
		return 0
	}
	BEGIN {
		n = split(ENVIRON["PUBLISHED"], list, "\n")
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
		if (only == "lower" && !lower(ref, v)) {
			next
		}
		# The peeled line of an annotated tag names its commit.
		if (peeled || !(ref in commit)) {
			commit[ref] = $1
		}
	}
	END {
		for (t in commit) {
			if (only == "side") {
				print t, commit[t], (t in released ? "published" : "unpublished"), (lower(t, v) ? "lower" : "higher")
			} else {
				print t, commit[t], (t in released ? "published" : "unpublished")
			}
		}
	}' <<<"$refs" | sort
