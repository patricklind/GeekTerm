#!/bin/sh
# Tags the version after a successful main build and hands that run's artifacts
# to the tag-scoped release workflow. It does nothing after publication.
set -eu
v=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/app/services.go)
if ! printf '%s\n' "$v" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+(-[a-z0-9.]+)?'; then
	echo "\"$v\" is not a version" >&2
	exit 1
fi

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
		echo "$v already has a tag; nothing to do"
		exit 0
	fi
	if gh release view "v$v" >/dev/null 2>&1; then
		echo "$v has already been published; nothing to do"
		exit 0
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
	echo "would tag v$v"
	exit 0
fi
git fetch -q origin main
if ! git diff --quiet HEAD FETCH_HEAD -- .github/workflows; then
	echo "::notice::main has newer workflows; the build of the newer commit tags the version"
	exit 0
fi
git tag "v$v"
git push origin "refs/tags/v$v"
dispatch_release
