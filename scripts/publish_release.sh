#!/usr/bin/env bash
# Publishes the release TAG of GH_REPO with the files FILE... of DIR and the notes in DIR/CHANGELOG.md:
#   scripts/publish_release.sh TAG DIR FILE...
# TAGS is the list of lower release tags that the files were checked against, which can be empty.
# With RELEASE_REPO, the URL of the repository, they are read again before the publication is
# requested, and must not have changed.
# With RELEASE_REPO and COMMIT, the commit that was built and checked, the tag must point to COMMIT
# before the publication is requested and after it.
#
# Each step can be run again: the release is created as a draft, the files are uploaded to it, their
# digests are checked, and only then is it published. A release that is already published is only
# checked: it passes only when it has these files or those of another build of the commit. A
# publication whose response is lost is checked by reading the release again. The release workflow runs one publisher at a time.
# A request whose response is lost is assumed to have taken effect, if ever, before the next publisher
# of any release reads the drafts; one that GitHub applies only later is not handled.
#
# The repository must have immutable releases enabled: GitHub then refuses to change the assets of a
# published release, so the changes this script makes to a draft cannot reach a release that was
# published meanwhile, and the published release must be immutable for the script to pass.
set -euo pipefail

tag="$1" dir="$2"
shift 2
# The name of a new draft, to which nothing has been sent yet.
staging="$tag (staging)"
# The names below carry a digest of the lower release tags that the files were checked against.
: "${TAGS?}"
snapshot="$(printf '%s' "$TAGS" | { sha256sum 2>/dev/null || shasum -a 256; } | cut -c1-16)"
# The name of a draft that this script may have sent files to.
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
	elif .name == \"$releasing\" then \"releasing\" elif (.name // \"\" | startswith(\"$tag (releasing \") and (ltrimstr(\"$tag (releasing \") | test(\"^[0-9a-f]{16}[)]$\"))) then \"sent\"
	elif .name == \"$staging\" or (.name // \"\" | startswith(\"$tag (publishing \") and (ltrimstr(\"$tag (publishing \") | test(\"^[0-9a-f]{16}[)]$\"))) then \"owned\" else \"other\" end)\"")"
published="$(awk '$2 == "false" { print $1 }' <<<"$releases")"
if [ "$(printf '%s' "$published" | grep -c .)" -gt 1 ]; then
	echo "There are several published releases of $tag" >&2
	exit 1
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

# Only the run that created a draft renames it "(releasing ...)", after its own uploads were checked,
# and the rename is read back before the publication is requested. A draft that this run finds is
# not published by a request in flight (see above). The publication is resumed on a complete draft
# marked so that was checked against the same lower release tags or holds the files checked by this
# run, the first if there are several; every other draft is retired: renamed, which keeps any later
# run from publishing it, then deleted, and the release is staged on a new draft when none is
# resumed. No asset is ever deleted from a draft.
#
# A draft of the tag under any other name was not created by this workflow: its notes and assets may
# have been prepared by hand, so the script stops before it changes any draft, for a maintainer to
# move what it holds and delete it.
foreign="$(awk '$2 == "true" && $3 == "other" { print $1 }' <<<"$releases")"
if [ -n "$foreign" ]; then
	echo "Drafts of $tag that this workflow did not create: $(paste -sd ' ' - <<<"$foreign")" >&2
	echo "Move what they hold and delete them, then rerun the failed jobs of this run" >&2
	exit 1
fi
id=
others=()
while read -r d _ state; do
	resume=
	if { [ "$state" = releasing ] || [ "$state" = sent ]; } && complete "$d"; then
		if [ "$state" = releasing ]; then
			resume=1
		else
			# Read in its own assignment: a failed request stops the script before any write.
			got="$(assets "$d")"
			[ "$got" = "$want" ] && resume=1
		fi
	fi
	if [ -n "$resume" ]; then
		if [ -z "$id" ] || [ "$d" -lt "$id" ]; then
			[ -n "$id" ] && others+=("$id")
			id="$d"
		else
			others+=("$d")
		fi
	else
		others+=("$d")
	fi
done < <(awk '$2 == "true"' <<<"$releases")
retire=()
for d in ${others[@]+"${others[@]}"}; do
	if [ "$(awk -v d="$d" '$1 == d { print $3 }' <<<"$releases")" != deleting ]; then
		gh api --method PATCH "repos/$GH_REPO/releases/$d" -f tag_name="$tag" -f name="$retired" >/dev/null
	fi
	retire+=("$d")
done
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

if [ -n "$id" ]; then
	echo "Draft $id of $tag was sent for publication; publishing it"
else
	id="$(jq -n --arg tag "$tag" --arg name "$staging" --rawfile body "$dir/CHANGELOG.md" \
		'{tag_name: $tag, name: $name, body: $body, draft: true}' |
		gh api --method POST "repos/$GH_REPO/releases" --input - --jq .id)"
	echo "Draft $id of $tag"
	# Marked before the first upload, whose response can be lost while it still lands later.
	gh api --method PATCH "repos/$GH_REPO/releases/$id" -f tag_name="$tag" -f name="$marked" >/dev/null
	# Each attempt has a deadline, and the retries a total one: a response that never comes stops the
	# run, which a rerun resumes on the marked draft, instead of holding the publisher of every
	# release.
	for f in "${files[@]}"; do
		curl -fsS --connect-timeout 30 --max-time 600 --retry 3 --retry-max-time 1800 -o /dev/null -X POST -H "Authorization: Bearer $GH_TOKEN" \
			-H "Content-Type: application/octet-stream" --data-binary "@$dir/$f" \
			"https://uploads.github.com/repos/$GH_REPO/releases/$id/assets?name=$f"
	done
	check "$id"
	# No lower release may have been tagged, moved or published since the files were checked. A
	# draft that is not marked below is never published by another run.
	if [ -n "${RELEASE_REPO:-}" ]; then
		# The draft was created by this run and not marked for publication: when the tags cannot be
		# read or changed, it is retired before the run stops.
		if ! got="$("$(dirname "$0")/release_tags.sh" "$RELEASE_REPO" "$tag" lower | paste -sd ' ' -)"; then
			gh api --method PATCH "repos/$GH_REPO/releases/$id" -f tag_name="$tag" -f name="$retired" >/dev/null
			gh api --method DELETE "repos/$GH_REPO/releases/$id"
			echo "The release tags could not be read; rerun the failed jobs of this run" >&2
			exit 1
		fi
		if [ "$got" != "$TAGS" ]; then
			gh api --method PATCH "repos/$GH_REPO/releases/$id" -f tag_name="$tag" -f name="$retired" >/dev/null
			gh api --method DELETE "repos/$GH_REPO/releases/$id"
			echo "The release tags changed since the checks; run the release workflow again" >&2
			exit 1
		fi
	fi
	# Marked before the publication is requested, and read back: a run that later sees the draft
	# incomplete stops instead of deleting it while the request can still take effect. A draft that
	# was marked already is not renamed again: its publication can have taken effect meanwhile.
	gh api --method PATCH "repos/$GH_REPO/releases/$id" -f tag_name="$tag" -f name="$releasing" >/dev/null
	if [ "$(gh api "repos/$GH_REPO/releases/$id" --jq .name)" != "$releasing" ]; then
		echo "Draft $id of $tag could not be marked for publication; rerun the failed jobs of this run" >&2
		exit 1
	fi
fi

# on_commit fails unless the tag points to COMMIT, when both RELEASE_REPO and COMMIT are given. The
# peeled line of an annotated tag names its commit.
on_commit() {
	local refs tagged
	if [ -z "${RELEASE_REPO:-}" ] || [ -z "${COMMIT:-}" ]; then
		return 0
	fi
	refs="$(git ls-remote "$RELEASE_REPO" "refs/tags/$tag" "refs/tags/$tag^{}")" || exit 1
	tagged="$(awk -v t="refs/tags/$tag^{}" '$2 == t { print $1 }' <<<"$refs")"
	if [ -z "$tagged" ]; then
		tagged="$(awk -v t="refs/tags/$tag" '$2 == t { print $1 }' <<<"$refs")"
	fi
	[ "$tagged" = "$COMMIT" ]
}

if ! on_commit; then
	echo "$tag does not point to $COMMIT, which was built and checked" >&2
	exit 1
fi
# Every PATCH of a release names its tag: GitHub moves a draft whose tag_name is left out of a PATCH to
# a new tag "untagged-...", and publishes it there.
if ! gh api --method PATCH "repos/$GH_REPO/releases/$id" -F draft=false -f tag_name="$tag" -f name="$tag" >/dev/null; then
	# The release can have been published although the response was lost.
	if [ "$(gh api "repos/$GH_REPO/releases/$id" --jq .draft)" != false ]; then
		echo "$tag could not be published; rerun the failed jobs of this run" >&2
		exit 1
	fi
fi
got="$(gh api "repos/$GH_REPO/releases/$id" --jq .tag_name)"
if [ "$got" != "$tag" ]; then
	echo "The release $id was published on the tag ${got:-?}, not on $tag; delete the release and that tag, then rerun the failed jobs of this run" >&2
	exit 1
fi
if ! on_commit; then
	echo "The release $tag ($id) was published, but $tag does not point to $COMMIT, which was built and checked" >&2
	exit 1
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
