#!/bin/sh
# Tags the version after a successful main build and hands that run's artifacts
# to the tag-scoped release workflow. It does nothing after publication.
set -eu
v=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/app/services.go)
if ! printf '%s\n' "$v" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+(-[a-z0-9.]+)?'; then
	echo "\"$v\" is not a version" >&2
	exit 1
fi

# Shown on the page of the run, and beside the changes of a pull request.
say() { # <notice or warning> <text>
	if [ "${GITHUB_ACTIONS:-}" ]; then echo "::$1::$2"; else echo "$2"; fi
	if [ "${GITHUB_STEP_SUMMARY:-}" ]; then echo "$2" >> "$GITHUB_STEP_SUMMARY"; fi
}

# What people download is made from these.
changed() {
	! git diff --quiet "v$v" HEAD -- cmd internal frontend packaging go.mod go.sum Makefile \
		':!*_test.go' ':!*.test.ts' ':!*.test.tsx' ':!*.test.mjs' ':!packaging/release'
}

dispatch_release() {
	: "${GITHUB_RUN_ID:?missing GitHub run id}"
	dispatch_ref="v$v-release.$GITHUB_RUN_ID"
	if git ls-remote --exit-code origin "refs/tags/$dispatch_ref" >/dev/null 2>&1; then
		git fetch --no-tags origin "refs/tags/$dispatch_ref:refs/tags/$dispatch_ref"
		if [ "$(git rev-parse "$dispatch_ref^{commit}")" != "$(git rev-parse HEAD)" ]; then
			echo "release dispatch tag points to a different commit: $dispatch_ref" >&2
			exit 1
		fi
	else
		git tag "$dispatch_ref"
		git push origin "refs/tags/$dispatch_ref"
	fi
	gh workflow run release.yml --ref "$dispatch_ref" -f "release_tag=v$v" -f "source_run_id=$GITHUB_RUN_ID"
}

if git rev-parse -q --verify "refs/tags/v$v" >/dev/null; then
	if [ "${DRY_RUN:-}" ]; then
		if changed; then say warning "Merging this publishes nothing: v$v is out already. Raise the version to publish the changes since then."
		else say notice "Merging this publishes nothing: v$v is out already, and the program is the same."; fi
		exit 0
	fi
	# A release that is a draft or has no files is not finished, and an answer
	# that is not understood is not a no.
	if state=$(gh release view "v$v" --json isDraft,assets --jq 'if .isDraft then "a draft" elif (.assets | length) == 0 then "without files" else "published" end' 2>&1); then
		if [ "$state" != published ]; then
			echo "the release v$v is $state; look at it by hand" >&2
			exit 1
		fi
		if changed; then say warning "Nothing was published: v$v is out already. The changes since then come out when the version is raised."
		else say notice "Nothing to publish: v$v is out already, and the program is the same."; fi
		exit 0
	fi
	case $state in
	*"release not found"*) ;;
	*)
		echo "cannot tell whether v$v is published: $state" >&2
		exit 1
		;;
	esac
	# release.yml refuses these too, but after this run has turned green.
	if ! git diff --quiet "v$v" HEAD -- . ':!.github/workflows' ':!packaging/release/tag.sh' ':!VERSION.md' ':!docs/RELEASING.md'; then
		echo "v$v has a tag but no release, and main has moved on. Run its failed Release again, or the job \"tag\" of the Build of $(git rev-parse "v$v^{commit}")" >&2
		exit 1
	fi
	dispatch_release
	exit 0
fi
if [ -z "$(awk -v v="$v" '/^## /{on=($2==v); next} on' CHANGELOG.md | tr -d '[:space:]')" ]; then
	echo "CHANGELOG.md says nothing about $v" >&2
	exit 1
fi
newest=$(git tag -l 'v[0-9]*' | grep -v -- - | sed 's/^v//' | sort -V | tail -n 1)
if [ -n "$newest" ] && [ "$(printf '%s\n%s\n' "$newest" "${v%%-*}" | sort -V | tail -n 1)" = "$newest" ]; then
	echo "$v is not newer than $newest" >&2
	exit 1
fi
if [ "${DRY_RUN:-}" ]; then
	say notice "Merging this publishes v$v when all checks on main have passed. A published version cannot be taken back."
	exit 0
fi
git fetch -q origin main
if ! git diff --quiet HEAD FETCH_HEAD -- .github/workflows; then
	say warning "v$v was not tagged here, as main has newer workflows. The build of $(git rev-parse FETCH_HEAD) does it."
	exit 0
fi
git tag "v$v"
git push origin "refs/tags/v$v"
dispatch_release
