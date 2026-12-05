#!/usr/bin/env bash
# Publishes the release TAG of GH_REPO with the files FILE... of DIR and the notes in DIR/CHANGELOG.md:
#   scripts/publish_release.sh TAG DIR FILE...
#
# Each step can be run again: the release is created as a draft, the files are uploaded to it, their
# digests are checked, and only then is it published. A release that is already published is never
# changed or deleted; it passes only when it has exactly these files. A publication whose response is
# lost is checked by reading the release again.
set -euo pipefail

tag="$1" dir="$2"
shift 2
files=("$@")
: "${GH_REPO:?}" "${GH_TOKEN:?}"

sha256() {
	if command -v sha256sum >/dev/null; then
		sha256sum "$1" | awk '{ print $1 }'
	else
		shasum -a 256 "$1" | awk '{ print $1 }'
	fi
}

# The names and digests the release must have, one "name sha256:digest" per line, sorted.
want="$(for f in "${files[@]}"; do echo "$f sha256:$(sha256 "$dir/$f")"; done | sort)"

# assets ID prints the names and digests of the assets of the release ID in the same form.
assets() {
	gh api --paginate "repos/$GH_REPO/releases/$1/assets" --jq '.[] | "\(.name) \(.digest)"' | sort
}

# check ID fails unless the release ID has exactly the files, with their digests.
check() {
	local got
	got="$(assets "$1")"
	if [ "$got" != "$want" ]; then
		echo "The release $tag ($1) does not have exactly the checked files:" >&2
		diff <(printf '%s\n' "$want") <(printf '%s\n' "$got") >&2 || true
		exit 1
	fi
}

# The published release of the tag, if there is one.
published="$(gh api "repos/$GH_REPO/releases/tags/$tag" --jq .id 2>/dev/null || true)"
if [ -n "$published" ]; then
	check "$published"
	echo "$tag is already published with the checked files"
	exit 0
fi

drafts="$(gh api --paginate "repos/$GH_REPO/releases" --jq ".[] | select(.draft and .tag_name == \"$tag\") | .id")"
case "$(printf '%s' "$drafts" | grep -c .)" in
0)
	id="$(jq -n --arg tag "$tag" --rawfile body "$dir/CHANGELOG.md" \
		'{tag_name: $tag, name: $tag, body: $body, draft: true}' |
		gh api --method POST "repos/$GH_REPO/releases" --input - --jq .id)"
	;;
1) id="$drafts" ;;
*)
	echo "There are several drafts of $tag; delete all but one" >&2
	exit 1
	;;
esac
echo "Draft $id of $tag"

# Uploads what is missing; an asset of the draft with another digest is replaced, and one that is
# not to be published is deleted.
for asset in $(gh api --paginate "repos/$GH_REPO/releases/$id/assets" --jq '.[] | "\(.id)/\(.name)"'); do
	if ! printf '%s\n' "${files[@]}" | grep -qxF "${asset#*/}"; then
		gh api --method DELETE "repos/$GH_REPO/releases/assets/${asset%%/*}"
	fi
done
have="$(assets "$id")"
for f in "${files[@]}"; do
	line="$f sha256:$(sha256 "$dir/$f")"
	if grep -qxF "$line" <<<"$have"; then
		continue
	fi
	for asset in $(gh api --paginate "repos/$GH_REPO/releases/$id/assets" --jq ".[] | select(.name == \"$f\") | .id"); do
		gh api --method DELETE "repos/$GH_REPO/releases/assets/$asset"
	done
	curl -fsS --retry 3 -o /dev/null -X POST -H "Authorization: Bearer $GH_TOKEN" \
		-H "Content-Type: application/octet-stream" --data-binary "@$dir/$f" \
		"https://uploads.github.com/repos/$GH_REPO/releases/$id/assets?name=$f"
done
check "$id"

if ! gh api --method PATCH "repos/$GH_REPO/releases/$id" -F draft=false >/dev/null; then
	# The release can have been published although the response was lost.
	if [ "$(gh api "repos/$GH_REPO/releases/$id" --jq .draft)" != false ]; then
		echo "$tag could not be published; run the workflow again" >&2
		exit 1
	fi
fi
check "$id"
echo "Published $tag"
