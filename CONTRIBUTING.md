# Contributing

1. Run `make deps`, then `make test` before and after your change. With Docker, `make lab` also tests against OpenSSH, Dropbear, telnetd, `sz`/`rz`, two Kermit programs and TFTP clients; `make lab-down` removes the containers. GitHub Actions runs the same tests for every pull request.
2. A feature is finished when it has acceptance criteria, tests, and an updated line in docs/FEATURES.md. Mark a line "Done" only when a test or a described manual check supports it.
3. No placeholder buttons, no invented data in the product, and no assets loaded from the network.
4. Never copy code, icons or text from proprietary products.
5. Text in the interface goes through `t()` and needs a Danish translation in `frontend/src/i18n.ts` and one in each file in `frontend/src/lang`. The menus have theirs in `cmd/desktop/menu.go` and `cmd/desktop/lang`. The tests say what is missing, and what is not used any more.
6. Give the pull request a title such as `fix: …` or `feat(terminal): …`, and write what people notice under `## Unreleased` in `CHANGELOG.md`. [docs/BRANCHING-STRATEGY.md](docs/BRANCHING-STRATEGY.md) has the types.
7. `make check` runs the quick checks of GitHub, `make fix` corrects formatting, and `make ci` runs the Linux checks in Docker. [docs/CI-CD.md](docs/CI-CD.md) explains the rest.

Security rules that a change must not break are listed in [docs/SECURITY-ARCHITECTURE.md](docs/SECURITY-ARCHITECTURE.md). Contributions are licensed under Apache 2.0.
