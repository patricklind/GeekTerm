#!/bin/sh
# Copies the last commit into a container and runs what the jobs "check" and
# "linux" do. The container sees no file of this computer and has no login.
set -eu
if [ -n "$(git status --porcelain)" ]; then echo 'Only what is committed is tested.' >&2; fi
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
git bundle create -q "$dir/project" HEAD --tags='v*'
docker build -q -t geekterm-ci test/ci
# shellcheck disable=SC2016 # it is for the shell in the container
docker run --rm -i --init --security-opt no-new-privileges --cap-drop ALL --cap-add NET_RAW --memory 8g \
	-v geekterm-ci-cache:/cache geekterm-ci sh -euc '
	cat > /tmp/project
	git clone -q /tmp/project . && git checkout -q -B main
	failed=""
	sh .github/scripts/check.sh || failed="check "
	go vet ./cmd/... ./internal/... ./packaging/... || failed="${failed}vet "
	go test -race ./internal/... ./packaging/... || failed="${failed}test"
	if [ "$failed" ]; then echo "Failed: $failed" >&2; exit 1; fi
' < "$dir/project"
