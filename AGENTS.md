# GeekTerm agent instructions

Use English for project documentation, code comments, tests, release notes and agent reports. Preserve existing translations and provide both English and Danish for new user-facing strings. Read [VERSION.md](VERSION.md) before any change involving versions, packaging or releases.

## Before editing

1. Check the working directory, branch, HEAD, upstream, worktrees and local changes with `git status -sb`, `git branch -vv`, `git log -1 --oneline` and `git worktree list`. Check GitHub when the task depends on the current main branch or latest release. Local remote-tracking refs can be stale.
2. Read `README.md`, `TODO.md`, `docs/FEATURES.md`, `docs/KNOWN-ISSUES.md`, `docs/ARCHITECTURE.md`, `docs/SECURITY-ARCHITECTURE.md` and relevant guides. If something is missing, check the branch and existing documentation before creating a replacement.
3. Inspect the implementation and its tests. Extend existing features and conventions. Preserve user data and other contributors' changes. Never switch branches, reset files or rewrite history to clean up someone else's work.
4. Define the goal, acceptance criteria, risks, dependencies and test plan. Deliver the smallest complete change. Prioritize stability, upgrades and daily use before new tools, integrations and extensions.

## Architecture and security

- Keep the standalone Go, Wails, React, TypeScript, xterm.js and SQLite desktop architecture. Bundle assets locally. Require no server, account, internet connection, telemetry or paid feature unlock.
- Keep local terminals, sessions, search, scripts, calculations, history, import and backups usable offline. Test with networking blocked and state exactly which processes and connections were restricted.
- Make external services optional. Give users control over transmission and synchronization. Show unavailable states and timestamps for cached data. Preserve local data on failure.
- Use supported credential providers, OS credential stores and established cryptographic libraries. Store references. Keep secrets out of logs, command arguments, URLs, ordinary frontend state, reports and exports. Never print signing keys.
- Verify SSH host keys and TLS certificates. Require explicit action for unknown or changed identities. Restrict plaintext protocols and require explicit opt-in.
- Treat terminal output and imported data as untrusted. Preview and confirm configuration changes, multi-session commands and destructive actions. Restrict access to files, networks and secrets for scripts, plugins and AI.
- Preserve keyboard operation, screen reader support, themes, native menus and system dialogs.

## Verification and documentation

1. Automate normal, boundary and failure cases. Run relevant tests, builds, lint and security checks. Diagnose failures before retrying. Never weaken controls or assertions to pass a test.
2. Test UI, OS integrations and installers in a packaged app. Check keyboard input and visible terminal output in addition to window creation. Use isolated data. Close only processes started by the test.
3. Test migration, backup and restoration on copies. Distinguish Windows per-user Setup, all-users Setup and MSI. Follow [VERSION.md](VERSION.md).
4. Distinguish unit tests, mocks, browser tests, packaged apps, virtual labs and physical hardware. Report platform, architecture, passes, failures and gaps. Cross-compilation only establishes that a build succeeded.
5. Update relevant sections of `TODO.md`, `docs/FEATURES.md`, `docs/KNOWN-ISSUES.md`, testing guides and `CHANGELOG.md`. Review `git diff --check` and `git status -sb`. Exclude generated files and test data.
6. Summarize implementation, reused components, test evidence, offline behavior, limits, documentation and next priority. Never claim unverified platform support or SecureCRT parity.

## Release authorization

A request for a plan, version recommendation or release notes does not authorize publication. Change version files or release workflows only when the task requires it. Do not commit, push, open pull requests, merge, tag or publish without an explicit request for the relevant action. Merging to `main` can publish automatically. Follow the [release rules](VERSION.md).
