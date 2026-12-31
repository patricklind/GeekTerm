#!/bin/sh
# Writes the next version on the branch release/next, which belongs to this
# script alone, and tells in an issue that it is ready. Started by
# prepare-release.yml.
set -eu
title='A new version is ready'
v=$(go run ./packaging/version -write -set "${SET:-}")
issue=$(gh issue list -R "$GITHUB_REPOSITORY" --author 'github-actions[bot]' --state open --limit 100 --json number,title --jq "[.[] | select(.title == \"$title\")][0].number // empty")
if [ -z "$v" ]; then
	if [ "$issue" ]; then gh issue close "$issue" -R "$GITHUB_REPOSITORY" --comment 'There is nothing more to publish.'; fi
	exit 0
fi
DRY_RUN=1 sh packaging/release/tag.sh

git config user.name 'github-actions[bot]'
git config user.email '41898282+github-actions[bot]@users.noreply.github.com'
git commit -qam "chore(release): prepare $v"
# Nothing is pushed when only the time differs, as each push starts the checks of
# an open pull request again.
if git fetch -q origin release/next 2>/dev/null && [ "$(git rev-parse 'FETCH_HEAD^{tree}')" = "$(git rev-parse 'HEAD^{tree}')" ]; then
	echo "release/next has $v already"
else
	git push --force origin HEAD:refs/heads/release/next
fi

url="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/compare/main...release/next?expand=1&title=chore(release):%20publish%20$v"
body="Version $v is written on the branch \`release/next\`.

1. [Open the pull request]($url) and wait for its checks. If GitHub asks, choose \"Approve workflows to run\".
2. Merging it publishes the version to everybody. Leave it if it should wait; it follows \`CHANGELOG.md\` until then.

The number follows VERSION.md. To choose another, run the workflow \"Prepare release\" with it."
if [ "$issue" ]; then gh issue edit "$issue" -R "$GITHUB_REPOSITORY" --body "$body"
else gh issue create -R "$GITHUB_REPOSITORY" --title "$title" --body "$body"; fi
if [ "${GITHUB_STEP_SUMMARY:-}" ]; then echo "$body" >> "$GITHUB_STEP_SUMMARY"; fi
