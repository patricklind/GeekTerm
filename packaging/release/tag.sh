#!/bin/sh
# Tags the version in the program if it is new, and starts the build that makes
# the release. It does nothing when the version has a tag already.
set -eu
v=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/app/services.go)
if ! printf '%s\n' "$v" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+(-[a-z0-9.]+)?'; then
	echo "\"$v\" is not a version" >&2
	exit 1
fi
if git rev-parse -q --verify "refs/tags/v$v" >/dev/null; then
	if [ "${DRY_RUN:-}" ]; then
		echo "$v already has a tag; nothing to do"
		exit 0
	fi
	if gh release view "v$v" >/dev/null 2>&1; then
		echo "$v has already been published; nothing to do"
		exit 0
	fi
	# A previous dispatch may have selected a same-named branch instead of the tag.
	gh workflow run build.yml --ref main -f "release_tag=v$v"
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
# GitHub lets no job tag a commit whose workflows differ from those on main now.
# The newer commit has everything this one has, and its build tags the version.
git fetch -q origin main
if ! git diff --quiet HEAD FETCH_HEAD -- .github/workflows; then
	echo "::notice::main has newer workflows; the build of the newer commit tags the version"
	exit 0
fi
git tag "v$v"
git push origin "refs/tags/v$v"
# A branch may have the same name as this tag. Dispatch on main and pass the
# tag explicitly; the workflow verifies that it points to this exact commit.
gh workflow run build.yml --ref main -f "release_tag=v$v"
