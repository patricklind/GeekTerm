# Making a release

## Once: the key for updates

Installed programs only accept versions signed with this key. If it is lost, they can never update themselves again, and everybody must install by hand.

1. Make the key. The private half goes in the file you name, outside the project. The public half goes in `internal/update/key.go`.

   ```bash
   go run ./packaging/release key ~/geekterm-update-key.txt
   ```

2. On GitHub, under Settings > Environments, make the environment `release`. Let only tags like `v*` use it. You can also choose yourself as required reviewer; then each release waits for you. Check the environment settings before authorizing a release. Then save the private half there as `UPDATE_KEY`:

   ```bash
   gh secret set UPDATE_KEY --env release < ~/geekterm-update-key.txt
   ```

3. Keep a copy in a password manager, since GitHub never shows a secret again. Then delete the file.
4. Commit `internal/update/key.go`.

The project already has an update verification key. Keep it when preparing a release. Signing a regular release requires the matching environment secret.

## Each time

Follow [VERSION.md](../VERSION.md) to decide whether a change needs a release. Documentation-only changes keep the current version.

1. Each change writes its line under `## Unreleased` in `CHANGELOG.md`. After each good build of `main`, the workflow `Prepare release` works out the next number, writes it on the branch `release/next`, and keeps the issue "A new version is ready" with a link that opens the pull request. To choose the number, run the workflow by hand with it; `1.0.0` and test versions such as `0.15.0-rc.1` are always chosen by a person.

   By hand it is `go run ./packaging/version -write`, which sets the version in `internal/app/services.go`, `frontend/package.json` and `frontend/package-lock.json`, and gives it a heading in `CHANGELOG.md`, such as `## 0.5.0`.
2. Merge the pull request to `main`. **This is the decision to publish.** GitHub tests and builds everything once. When all has passed, `packaging/release/tag.sh` makes the tag and creates a unique `vX.Y.Z-release.RUN_ID` helper tag at the same commit, then dispatches `release.yml` on that helper tag with the successful main Build run ID. The helper ref makes the workflow definition available and satisfies tag-only environment protection; publication still targets the version tag. The release workflow downloads the exact artifacts from that run, verifies their source and version, and publishes them without repeating the platform builds. Each main merge has its own build, so two merges close together do not stop each other. The older version must be tagged first, or it is refused. If a later merge changes workflows, the older one is not tagged and its changes come out with the later version. A version that has a tag already is not released again; a change without a new number, such as documentation, only runs the tests.
3. The release workflow runs on the helper tag ref to satisfy the `release` environment’s tag protection. It verifies that the helper tag commit exactly matches the source Build run and publishes only the requested version tag. If that environment has a required reviewer, GitHub waits under Actions > Review deployments. **The yes publishes the release**, and installed programs that look for updates find it.
4. The release has:
   - the Windows installer and the Mac disk image, which people install from
   - `.pkg` and `.msi`, for computers that an IT department manages
   - `-macos.zip` and `-windows-….exe`, which installed programs fetch
   - `update.json`, which is signed, `SHA256SUMS` and the lists of components

   The text begins with what to download, from `packaging/release/notes.md`, and goes on with the section in `CHANGELOG.md`. The release stops if a file that the text names is missing.

   GitHub also records that the files were built from this repository. Anybody can check one with:

   ```bash
   gh attestation verify GeekTerm-1.2.3.dmg --repo patricklind/GeekTerm
   ```

Without the reviewer nobody is asked, and **the merge publishes the release** once all tests pass. Then everybody who can merge to `main` or push a tag can send a program to all who have GeekTerm installed, and can use the key. Set the reviewer again before others get the right to push.

Pushing a tag alone does not dispatch the release workflow. An explicitly authorized prerelease uses the same successful main build and helper-tag dispatch. A version with a suffix such as `0.5.0-test` is published as a prerelease without a signed update manifest.

## When something goes wrong

The build of `main` and the release each keep one issue on GitHub while they fail, and close it when a later run is good. The check of a pull request says whether merging it publishes a version.

- **The build of `main` failed:** nothing was tagged. If the reason is outside the code, run the failed jobs again under Actions. If not, correct it in a new pull request; the version can stay, as it has no tag.
- **The version has a tag but no release:** run the failed Release run again, or the job `tag` of the build that made the tag. GitHub allows that for 30 days. After a later merge the job `tag` fails and says so, unless the merge changed only workflows and the release rules; then it tries to publish the version again.
- **The release is a draft or has no files:** the job `tag` fails and says so. Look at it by hand.
- **The code of a version with a tag is wrong:** correct it and use the next number; a tag is never moved.
- **The job `verify` failed:** the version is out. Run that job again. If it still fails, compare the files with those of the build at once, and warn people if they differ.

Builds of `main` run side by side, but their versions are tagged in the order they were merged. The packaging jobs use no cache, and the key is given only to the finished signing program.

## The website

`jekyll-gh-pages.yml` publishes the website from the whole project. Under Settings > Pages the source must be **GitHub Actions**. With "Deploy from a branch" GitHub also builds `docs/`, which has no front page, and the last one to finish wins.
