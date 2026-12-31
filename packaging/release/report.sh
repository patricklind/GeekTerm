#!/bin/sh
# Keeps one issue for something that fails on main, and closes it when a later
# run is good. Usage: report.sh <title> <result of a job>...
set -eu
title=$1
shift
bad='' good=''
for r in "$@"; do
	case $r in
	failure | cancelled) bad=1 ;; # a job that takes too long is cancelled
	success) good=1 ;;
	esac
done
run="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID"
text="$run at $GITHUB_SHA"
# Anybody can write an issue with the same title, so only our own count.
n=$(gh issue list -R "$GITHUB_REPOSITORY" --state open --author 'github-actions[bot]' --limit 200 --json number,title |
	jq -r --arg t "$title" '[.[] | select(.title == $t)][0].number // empty')

if [ "$bad" ]; then
	if [ "$n" ]; then
		gh issue comment "$n" -R "$GITHUB_REPOSITORY" --body "Again: $text"
	else
		gh issue create -R "$GITHUB_REPOSITORY" --title "$title" --body "$text"
	fi
elif [ "$good" ] && [ "$n" ]; then
	# Builds of main run side by side: an older good one says nothing about a
	# newer bad one.
	last=$(gh issue view "$n" -R "$GITHUB_REPOSITORY" --json body,comments |
		jq -r '[.body, (.comments[] | select(.author.login == "github-actions") | .body)] | map(scan("/actions/runs/([0-9]+)")[0] | tonumber) | max // 0')
	if [ "$GITHUB_RUN_ID" -ge "$last" ]; then # the same one may have been run again
		gh issue close "$n" -R "$GITHUB_REPOSITORY" --comment "Good again: $text"
	fi
fi
