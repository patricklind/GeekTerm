# GeekTerm versioning and release rules

Read the current version from source and verify the published version on GitHub. This guide describes policy and does not maintain a separate version counter.

## 1. Choose the version by impact

Use Semantic Versioning. Write public version references and Git tags as `vMAJOR.MINOR.PATCH`, with three integers and no leading zeros. Reject mixed forms such as `v1`, `v.0.2.0` and `0.2`.

| Change | Rule | Example |
|---|---|---|
| Incompatible change | Increment MAJOR and reset MINOR and PATCH | v1.2.3 → v2.0.0 |
| Backward-compatible feature | Increment MINOR and reset PATCH | v1.2.3 → v1.3.0 |
| Compatible fix or small safe correction | Increment PATCH | v1.2.3 → v1.2.4 |
| Documentation, tests or internal changes with no user impact | Keep the current version | No release |

Apply the highest relevant level. Evaluate session data, configuration, CLI behavior, scripts, exports and updates. Never publish solely to correct a version number.

**Before v1.0.0**, GeekTerm is under development. APIs and features can change faster. Use PATCH for compatible fixes and MINOR for new features. An unavoidable breaking change during v0 requires explicit review, at least a MINOR bump, a prominent warning and documented migration and recovery. Moving to v1.0.0 requires a deliberate stability decision backed by compatibility commitments, security checks, platform tests and proven upgrades.

`packaging/version` applies these rules. It reads the headings under `## Unreleased` and the types of the commits since the last tag, and takes the larger. New features raise MINOR; Fixes, Improvements, Security and Performance raise PATCH; Breaking changes raise MINOR before v1.0.0 and MAJOR after. Tests, Documentation and Known limitations raise nothing, and an unknown heading is an error. It only proposes: a person merges the pull request that publishes.

**Internal format exception.** Go, npm, installer filenames and changelog headings use the numeric value, for example `1.2.3`. The Git tag is `v1.2.3`. Scripts add or strip the prefix. Preserve this distinction for packaging, version checks and note extraction. Follow `docs/RELEASING.md` for explicitly requested prereleases with a suffix.

## 2. Establish the baseline

Use the relevant worktree and a current clone with full history and tags. These commands are read-only.

```sh
git status -sb
git branch -vv
git log -1 --oneline
git tag --sort=-v:refname
git ls-remote --heads --tags origin
gh release list --repo patricklind/GeekTerm --limit 20
gh api repos/patricklind/GeekTerm/releases/latest --jq '.tag_name'
gh run list --repo patricklind/GeekTerm --workflow build.yml --limit 10
```

- Compare the latest published regular release, GitHub tags, main, changelog and source versions. A tag can exist while publication is pending. Exclude drafts and prereleases from the regular release baseline.
- Substitute the verified tag for TAG in `git log --oneline TAG..HEAD` and `git diff --stat TAG..HEAD`. Review the full diff, staged and untracked files separately. Distinguish local proposals from tagged code.
- Classify breaking changes, features, fixes and internal work. State missing evidence instead of guessing. Check that the proposed number is unused remotely. Never reuse or move tags.

## 3. Prepare the change

1. Start from verified main on a focused development branch. Use a reviewed pull request. The release branch is `main`.
2. When authorized to prepare a version bump, use the branch `release/next` or `go run ./packaging/version -write`. They match `const Version` in `internal/app/services.go`, `version` in `frontend/package.json`, and both the top-level version and `packages[""].version` in `frontend/package-lock.json`. Avoid unrelated dependency changes.
3. Add a nonempty section such as `## 1.2.3` to `CHANGELOG.md`. Until approved, keep changes under `## Unreleased`. Use level-three subheadings because release scripts split sections at level two.
4. Review `packaging/release/notes.md`, links and installation instructions. The script `packaging/release/notes.sh` combines this template and the changelog. Check every installation scope.
5. Check `docs/RELEASING.md`, `packaging/release/tag.sh` and `.github/workflows/build.yml` at the candidate revision. Resolve discrepancies between policy, versions and workflow before continuing.

## 4. Checks before tagging and publishing

Run from the repository root with dependencies installed.

```sh
git diff --check
DRY_RUN=1 sh packaging/release/tag.sh
make test
make scan
make sbom
```

The dry run sees only local tags and creates none. If the version has a tag already, it also asks GitHub about its release, which needs `gh`. Security scans may require internet. Run platform tests on the relevant machines.

- Confirm review and GitHub Actions results for the exact commit. Require version and changelog checks, formatting, workflow lint and safety, shell scripts, the search for secrets, Go vet, race tests on macOS and Linux, Go tests on Windows, `make lab`, TypeScript, frontend tests, production builds, relay tests, vulnerability scans and component inventories. The job `passed` is one result for all of them.
- Verify macOS packages, Windows AMD64 and ARM64 builds, startup and installation. Test keyboard input and rendered output for terminal changes. Check offline startup and recovery using isolated data. Record platform gaps. Claim Linux assets only after verified builds.
- Use clean Windows machines and separate profiles. Check restart, displayed version, user data and removal. A failed upgrade must leave a usable installation.

| Windows installation | Expected update | Required evidence |
|---|---|---|
| Per-user Setup | Replace the writable app without administrator access | Installed path, HKCU, new executable and restart in one test |
| All-users Setup | Same Setup type with elevation | HKLM, checksum rejection, update and restart |
| MSI | Matching architecture and MSI with elevation | Registered package, checksum rejection, version change and restart |

Test UAC cancellation interactively. An elevated CI runner cannot prove that interaction. Windows all-users installations older than v0.10.0 first require a manual upgrade to v0.10.0 or later.

## 5. Publish through GitHub Actions

**Explicit release authorization is required.** A merge with a new version can be the last manual step. Inspect the GitHub release environment protections before merging. Do not assume a reviewer will stop publication.

1. After review and successful checks, merge the approved change to main only when authorized. Verify the commit and workflow again. Diagnose failed checks before proceeding.
2. The tag job runs `packaging/release/tag.sh`. It checks version order and the changelog, creates and pushes the tag, then creates a unique `vX.Y.Z-release.RUN_ID` helper tag at the same commit and dispatches `release.yml` there. The helper ref lets GitHub load the release workflow and satisfy tag-only environment protection; the workflow still publishes the existing `vX.Y.Z` tag. It downloads artifacts from that exact main Build run. Do not run a parallel manual tagging process.
3. `release.yml` verifies that the successful main Build run produced artifacts from the same application source and version, then downloads those exact run-scoped artifacts. It does not rebuild or retest the application. The publishing job runs on the tag ref in the protected GitHub `release` environment. Approve a pending deployment only after verifying the tag, source run and artifacts. Never display or commit `UPDATE_KEY`.
4. The release workflow generates notes, signs the normal release update manifest, attests files, computes checksums and runs `gh release create` with `--verify-tag`. It fails if the tag already has a release or a program, installer or package is missing. The job `verify` then downloads the release and checks its checksums and attestations.
5. Report the actual tag, commit, GitHub URL, job results and verified assets. Distinguish a proposal, a tag, a running build and a published release.

## 6. Verify downloads

Expect 12 files for a regular release. X.Y.Z is the numeric version.

- macOS ships `GeekTerm-X.Y.Z.dmg`, `GeekTerm-X.Y.Z.pkg` and `GeekTerm-X.Y.Z-macos.zip`.
- Windows ships `GeekTerm-X.Y.Z-setup.exe`, `GeekTerm-X.Y.Z-x64.msi`, `GeekTerm-X.Y.Z-arm64.msi`, `GeekTerm-X.Y.Z-windows-amd64.exe` and `GeekTerm-X.Y.Z-windows-arm64.exe`.
- Component inventories are `GeekTerm-X.Y.Z-core.cdx.json` and `GeekTerm-X.Y.Z-interface.cdx.json`.
- Include `update.json` and `SHA256SUMS`.

Example macOS verification in a fresh temporary directory. Replace TAG with the verified release.

```sh
set -eu
TAG=v0.10.0
repo=patricklind/GeekTerm
dir=$(mktemp -d)
gh release view "$TAG" --repo "$repo"
gh release download "$TAG" --repo "$repo" --dir "$dir"
cd "$dir"
shasum -a 256 -c SHA256SUMS
hdiutil verify "GeekTerm-${TAG#v}.dmg"
gh attestation verify "GeekTerm-${TAG#v}.dmg" --repo "$repo"
```

Check filenames, sizes, all 11 checksum entries and links. Verify relevant artifact provenance and the update manifest signature with the project's updater. Test clean installation and upgrade from the previous release. A checksum alone cannot verify a signature or successful installation.

## 7. Failures and recovery

- Stop on failed checks or unresolved version conflicts. With approval, rerun a transient infrastructure failure against the same unchanged tag.
- For a defect in tagged code, review the fix and use a new version. Use PATCH for a compatible fix. Never move a tag or replace files under the same release number.
- If data is at risk, arrange a user advisory and assess rollout suspension. Restore a backup in a separate directory. Do not open migrated data with an older app unless compatibility is proven.
- Document affected versions, impact, workaround, regression test and verified fix.

## 8. Release notes template

```markdown
## X.Y.Z

### New features
- Explain the user benefit or state None.

### Fixes
- Describe the symptom and correction.

### Breaking changes
- List affected users, migration and recovery or state None.

### Known limitations
- Identify platform gaps, untested cases and workarounds.

### Installation and upgrade
- Specify packages, elevation requirements, backups and manual steps.
```
