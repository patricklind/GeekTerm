# Branches, titles and merging

`main` is the only branch that lasts, and it can always be released. Work is done on a short branch from it and comes back through a pull request.

- **Branch:** `fix/…`, `feature/…`, `security/…`, `refactor/…`, `perf/…`, `test/…`, `docs/…`, `chore/…`, `ci/…`, `hotfix/…`. Programs use `claude/…` and `dependabot/…`. `release/next` belongs to a workflow, which overwrites it.
- **Title of the pull request:** `type: what it does`, or `type(part): …`. It becomes the commit on `main`.
- **Merging:** always squash. GitHub deletes the branch and offers to restore it. Start the next work from the new `main`, and not from the old branch.
- **Behind `main`:** use "Update branch", or merge `main` into the branch. A force push is not needed.

| Type | For | Version |
|---|---|---|
| `feat` | Something new for people who use GeekTerm | Minor |
| `fix`, `perf`, `security` | A correction, something faster, a safer way | Patch |
| `docs`, `test`, `ci`, `build`, `chore`, `refactor`, `revert` | Everything else | None by itself |

An `!` before the colon says that something stops working as before, such as `feat!: …`. [VERSION.md](../VERSION.md) tells what that does to the number.

A change that people notice also gets a line under `## Unreleased` in `CHANGELOG.md`, below one of the headings Breaking changes, New features, Improvements, Fixes, Security, Performance or Known limitations. Without a line there is no new version.

A correction that cannot wait goes the same way, on `hotfix/…`. If `main` has changes that should not go out yet, take them out first; older versions are not maintained.
