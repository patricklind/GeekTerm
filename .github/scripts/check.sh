#!/bin/sh
# What can be told at once, before a mistake reaches main or a tag. Started by
# the job "check", "make check" and "make ci". All of it runs, so that one try
# shows every mistake.
set -u
failed=''
step() { # <name> <function>
	echo "== $1"
	if ! "$2"; then
		failed="$failed$1; "
		if [ "${GITHUB_ACTIONS:-}" ]; then echo "::error::$1"; fi
	fi
}
tool() { # <module>@<version>
	go install "$1" >&2 && name=${1%@*} && name=${name%/v[0-9]*} && echo "$(go env GOPATH)/bin/${name##*/}"
}

version() {
	v=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/app/services.go)
	for f in package.json package-lock.json; do
		if [ "$v" != "$(jq -r .version "frontend/$f")" ]; then echo "frontend/$f does not say $v"; return 1; fi
	done
	DRY_RUN=1 sh packaging/release/tag.sh && go run ./packaging/version > /dev/null
}
format() {
	out=$(gofmt -d cmd internal packaging) || [ -n "$out" ] || return 1 # it also fails when there is a difference
	if [ -z "$out" ]; then return 0; fi
	echo "$out"
	echo 'Run "make fix" to put this right.'
	if [ "${GITHUB_STEP_SUMMARY:-}" ]; then
		{ echo 'Run "make fix", or use this with "git apply -p0":'; echo '````diff'; echo "$out" | head -c 60000; echo; echo '````'; } >> "$GITHUB_STEP_SUMMARY"
	fi
	return 1
}
workflows() {
	lint=$(tool github.com/rhysd/actionlint/cmd/actionlint@v1.7.12) && "$lint" && pipx run zizmor==1.34.0 --offline --persona regular .github
}
rules() { node --test .github/scripts/pr.test.mjs .github/scripts/settings.test.mjs; }
shell() { git ls-files -z '*.sh' | xargs -0 shellcheck; }
# GitHub stops known kinds of secrets when they are pushed. This also looks for
# the kinds it does not know, in everything this was made from.
secrets() {
	leaks=$(tool github.com/zricethezav/gitleaks/v8@v8.30.1) && "$leaks" git --redact --no-banner --log-opts=HEAD --exit-code 1 .
}

step 'The version is the same everywhere and can be released' version
step 'Go files are formatted' format
step 'Workflows' workflows
step 'The rules for pull requests and settings' rules
step 'Shell scripts' shell
step 'Secrets' secrets
if [ "$failed" ]; then echo "Failed: $failed" >&2; exit 1; fi
