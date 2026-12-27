#!/bin/sh
# Writes the text of a release. Usage: notes.sh <version> <folder with the files>
# It stops when a file that the text names is not there.
set -eu
v=$1 dir=$2 here=$(dirname "$0")
tree=https://github.com/patricklind/GeekTerm/blob/v$v
new=$(awk -v v="$v" '/^## /{on=($2==v); next} on' "$here/../../CHANGELOG.md" | sed '/./,$!d')
test -n "$new"
sed "s/@VERSION@/$v/g" "$here/notes.md"
# A release has no folder around it, so links must be whole.
printf '%s\n' "$new" | sed -E "s#\]\(([A-Za-z][A-Za-z./-]*)\)#](${tree}/\1)#g"
for f in $(sed "s/@VERSION@/$v/g" "$here/notes.md" | grep -o "\`GeekTerm-[^\` ]*\`" | tr -d "\`"); do
	test -s "$dir/$f" || { echo "$f is missing" >&2; exit 1; }
done
