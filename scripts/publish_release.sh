#!/usr/bin/env bash
# Publishes the release TAG of GH_REPO with the files FILE... of DIR and the notes in DIR/CHANGELOG.md:
#   scripts/publish_release.sh TAG DIR FILE...
#   scripts/publish_release.sh --retire TAG [DIR FILE...]
# With --retire, it only deletes the drafts of TAG that no publication can have been requested for,
# and publishes nothing: a release that cannot be published any more leaves none in the way. Without
# the files of the build, only drafts without any asset are deleted.
# TAGS is the list of lower release tags that the files were checked against, which can be empty.
# With RELEASE_REPO, the URL of the repository, they are read again before the publication is
# requested, and must not have changed.
#
# Each step can be run again: the release is created as a draft, the files are uploaded to it, their
# digests are checked, and only then is it published. A release that is already published is only
# checked: it passes only when it has these files or those of another build of the commit. A
# publication whose response is lost is checked by reading the release again. The release workflow runs one publisher per tag at a time.
#
# The repository must have immutable releases enabled: GitHub then refuses to change the assets of a
# published release, so the changes this script makes to a draft cannot reach a release that was
# published meanwhile, and the published release must be immutable for the script to pass.
set -euo pipefail

retire_only=
if [ "${1:-}" = --retire ]; then
	retire_only=1
	shift
fi
if [ -n "$retire_only" ] && [ $# -eq 1 ]; then
	set -- "$1" .
fi
tag="$1" dir="$2"
shift 2
# The name of a new draft, to which nothing has been sent yet: a creation whose response was lost can
# leave one, which the release workflow does not wait for.
staging="$tag (staging)"
# The names below carry a digest of the lower release tags that the files were checked against.
: "${TAGS?}"
snapshot="$(printf '%s' "$TAGS" | { sha256sum 2>/dev/null || shasum -a 256; } | cut -c1-16)"
# The name of a draft that this script may have sent files to. The release workflow stops a release
# of the same major version while another has such a draft, even one whose uploads are not visible yet.
marked="$tag (publishing $snapshot)"
# The name of a complete draft whose publication may have been requested.
releasing="$tag (releasing $snapshot)"
# The name of a draft that is being deleted, which is never published.
retired="$tag (deleting)"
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
# Each digest is read in its own assignment, so that a file that cannot be read stops the script
# before it writes anything.
want=
for f in "${files[@]}"; do
	digest="$(sha256 "$dir/$f")"
	if [ -z "$digest" ]; then
		echo "Cannot read the digest of $dir/$f" >&2
		exit 1
	fi
	want+="$f sha256:$digest"$'\n'
done
want="$(printf '%s' "$want" | sort)"

# assets ID prints the names and digests of the uploaded assets of the release ID in the same form. An
# asset whose upload failed can stay in the starter state; it counts as missing.
assets() {
	gh api --paginate "repos/$GH_REPO/releases/$1/assets" --jq '.[] | select(.state == "uploaded") | "\(.name) \(.digest)"' | sort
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

# complete ID tells whether the release ID has the same files, with a checksums file that lists the
# digests of its archives: those of another build of the tag. A rerun after a publication whose end
# was lost builds the archives again, and their digests can differ; that build passed the same checks.
# It is called in conditions, where set -e does not apply, so a failed request exits explicitly
# instead of passing for an incomplete release.
complete() {
	local got sums sums_id listed
	got="$(assets "$1")" || exit 1
	if [ "$(awk '{ print $1 }' <<<"$got")" != "$(awk '{ print $1 }' <<<"$want")" ]; then
		return 1
	fi
	sums="$(printf '%s\n' "${files[@]}" | grep '_checksums\.txt$')"
	sums_id="$(gh api --paginate "repos/$GH_REPO/releases/$1/assets" --jq ".[] | select(.name == \"$sums\") | .id")" || exit 1
	listed="$(gh api -H 'Accept: application/octet-stream' "repos/$GH_REPO/releases/assets/$sums_id" |
		tr -d '\r' | awk '{ print $2, "sha256:" $1 }' | sort)" || exit 1
	[ "$listed" = "$(grep -v "^$sums " <<<"$got")" ]
}

# The releases of the tag, published or drafts, from one listing: a failed request stops the script
# before it writes anything.
releases="$(gh api --paginate "repos/$GH_REPO/releases" --jq ".[] | select(.tag_name == \"$tag\") |
	\"\\(.id) \\(.draft) \\(if .name == \"$retired\" then \"deleting\" elif .name == \"$marked\" then \"publishing\"
	elif .name == \"$releasing\" then \"releasing\" elif (.name // \"\" | startswith(\"$tag (releasing \")) then \"sent\" else \"other\" end)\"")"
published="$(awk '$2 == "false" { print $1 }' <<<"$releases")"
if [ "$(printf '%s' "$published" | grep -c .)" -gt 1 ]; then
	echo "There are several published releases of $tag" >&2
	exit 1
fi
if [ -n "$published" ] && [ -n "$retire_only" ]; then
	exit 0
fi
if [ -n "$published" ]; then
	if [ "$(gh api "repos/$GH_REPO/releases/$published" --jq .immutable)" != true ]; then
		echo "$tag is published, but it is not immutable" >&2
		exit 1
	fi
	if [ "$(assets "$published")" = "$want" ]; then
		echo "$tag is already published with the checked files"
		exit 0
	fi
	if complete "$published"; then
		echo "$tag is already published, from another build of the same commit"
		exit 0
	fi
	echo "The release $tag ($published) does not have the checked files:" >&2
	diff <(printf '%s\n' "$want") <(assets "$published") >&2 || true
	exit 1
fi

# Publication and deletion never meet on one draft. Only the run that created a draft renames it
# "(releasing ...)", after its own uploads were checked and before any other run has seen it, and the
# rename is read back before the publication is requested; a later run resumes the publication only
# of such a draft. A draft that has the files of a build but was never seen renamed so can still be
# renamed by a request that takes effect late: it is kept, neither published nor deleted, and the
# release is staged on a new draft. Every other draft is retired: renamed, which keeps any later run
# from publishing it, then deleted. A draft renamed "(deleting)" was seen incomplete by a run that
# started after the run that created it ended, so no publication of it was requested. Requests to an
# earlier draft whose responses were lost, such as uploads, can still take effect, but not on another
# release; no asset is ever deleted from a draft.
id=
retire=()
while read -r d _ state; do
	if [ "$state" = deleting ]; then
		retire+=("$d")
	elif [ -n "$retire_only" ]; then
		keep="$state"
		if [ "$state" != releasing ] && [ "$state" != sent ]; then
			if [ ${#files[@]} -eq 0 ]; then
				# Read in its own assignment: a failed request stops the script.
				got="$(assets "$d")"
				[ -z "$got" ] && keep=
			elif ! complete "$d"; then
				keep=
			fi
		fi
		if [ -n "$keep" ]; then
			echo "Draft $d of $tag can have been sent for publication; it is kept"
		else
			gh api --method PATCH "repos/$GH_REPO/releases/$d" -f name="$retired" >/dev/null
			retire+=("$d")
		fi
	elif [ "$state" = releasing ] || [ "$state" = sent ]; then
		if ! complete "$d"; then
			echo "Draft $d of $tag was sent for publication, but it does not have the files of a build" >&2
			exit 1
		fi
		if [ "$state" = sent ] && [ "$(assets "$d")" != "$want" ]; then
			echo "Draft $d of $tag was sent for publication with files checked against other release tags;" >&2
			echo "it is neither published nor deleted by this run" >&2
			exit 1
		fi
		# Requests that take effect late can leave several; the first is published, the others kept.
		if [ -z "$id" ] || [ "$d" -lt "$id" ]; then
			id="$d"
		fi
	elif complete "$d"; then
		echo "Draft $d of $tag has the files of a build but was not sent for publication; it is kept"
	else
		gh api --method PATCH "repos/$GH_REPO/releases/$d" -f name="$retired" >/dev/null
		retire+=("$d")
	fi
done < <(awk '$2 == "true"' <<<"$releases")
for d in ${retire[@]+"${retire[@]}"}; do
	echo "Deleting the draft $d of $tag"
	gh api --method DELETE "repos/$GH_REPO/releases/$d"
done
if [ "${#retire[@]}" -gt 0 ]; then
	left="$(gh api --paginate "repos/$GH_REPO/releases" --jq ".[] | select(.tag_name == \"$tag\") | .id")"
	for d in "${retire[@]}"; do
		if grep -qxF "$d" <<<"$left"; then
			echo "The draft $d of $tag is not deleted yet; rerun the failed jobs of this run" >&2
			exit 1
		fi
	done
fi

if [ -n "$retire_only" ]; then
	exit 0
fi
if [ -n "$id" ]; then
	echo "Draft $id of $tag was sent for publication; publishing it"
else
	id="$(jq -n --arg tag "$tag" --arg name "$staging" --rawfile body "$dir/CHANGELOG.md" \
		'{tag_name: $tag, name: $name, body: $body, draft: true}' |
		gh api --method POST "repos/$GH_REPO/releases" --input - --jq .id)"
	echo "Draft $id of $tag"
	# Marked before the first upload, whose response can be lost while it still lands later.
	gh api --method PATCH "repos/$GH_REPO/releases/$id" -f name="$marked" >/dev/null
	for f in "${files[@]}"; do
		curl -fsS --retry 3 -o /dev/null -X POST -H "Authorization: Bearer $GH_TOKEN" \
			-H "Content-Type: application/octet-stream" --data-binary "@$dir/$f" \
			"https://uploads.github.com/repos/$GH_REPO/releases/$id/assets?name=$f"
	done
	check "$id"
	# No lower release may have been tagged, moved or published since the files were checked. A
	# draft that is not marked below is never published by another run.
	if [ -n "${RELEASE_REPO:-}" ]; then
		# The draft was created by this run and not marked for publication: when the tags cannot be
		# read or changed, it is retired before the run stops, so that it holds back no other release.
		if ! got="$("$(dirname "$0")/release_tags.sh" "$RELEASE_REPO" "$tag" lower | paste -sd ' ' -)"; then
			gh api --method PATCH "repos/$GH_REPO/releases/$id" -f name="$retired" >/dev/null
			gh api --method DELETE "repos/$GH_REPO/releases/$id"
			echo "The release tags could not be read; rerun the failed jobs of this run" >&2
			exit 1
		fi
		if [ "$got" != "$TAGS" ]; then
			gh api --method PATCH "repos/$GH_REPO/releases/$id" -f name="$retired" >/dev/null
			gh api --method DELETE "repos/$GH_REPO/releases/$id"
			echo "The release tags changed since the checks; run the release workflow again" >&2
			exit 1
		fi
	fi
	# Marked before the publication is requested, and read back: a run that later sees the draft
	# incomplete stops instead of deleting it while the request can still take effect. A draft that
	# was marked already is not renamed again: its publication can have taken effect meanwhile.
	gh api --method PATCH "repos/$GH_REPO/releases/$id" -f name="$releasing" >/dev/null
	if [ "$(gh api "repos/$GH_REPO/releases/$id" --jq .name)" != "$releasing" ]; then
		echo "Draft $id of $tag could not be marked for publication; rerun the failed jobs of this run" >&2
		exit 1
	fi
fi

if ! gh api --method PATCH "repos/$GH_REPO/releases/$id" -F draft=false -f name="$tag" >/dev/null; then
	# The release can have been published although the response was lost.
	if [ "$(gh api "repos/$GH_REPO/releases/$id" --jq .draft)" != false ]; then
		echo "$tag could not be published; rerun the failed jobs of this run" >&2
		exit 1
	fi
fi
if ! complete "$id"; then
	echo "The published release $tag ($id) does not have the checked files" >&2
	exit 1
fi
if [ "$(gh api "repos/$GH_REPO/releases/$id" --jq .immutable)" != true ]; then
	echo "$tag was published, but it is not immutable; enable immutable releases for $GH_REPO" >&2
	exit 1
fi
echo "Published $tag"
