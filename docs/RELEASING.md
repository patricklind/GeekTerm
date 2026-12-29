# Making a release

## Once: the key for updates

Installed programs only accept versions signed with this key. If it is lost, they can never update themselves again, and everybody must install by hand.

1. Make the key. The private half goes in the file you name, outside the project. The public half goes in `internal/update/key.go`.

   ```bash
   go run ./packaging/release key ~/geekterm-update-key.txt
   ```

2. On GitHub, under Settings > Environments, make the environment `release`. Let only tags like `v*` use it. You can also choose yourself as required reviewer; then each release waits for you. GeekTerm itself has had none since 2026-12-28. Then save the private half there as `UPDATE_KEY`:

   ```bash
   gh secret set UPDATE_KEY --env release < ~/geekterm-update-key.txt
   ```

3. Keep a copy in a password manager, since GitHub never shows a secret again. Then delete the file.
4. Commit `internal/update/key.go`.

Until the key is made, releases are built without `update.json`, and GeekTerm does not look for updates.

## Each time

A pull request with something new also gives GeekTerm a new version number. When it is merged, the rest happens by itself.

1. In the pull request, set the version in `internal/app/services.go`, `frontend/package.json` and `package-lock.json`, and give it a heading in `CHANGELOG.md`, such as `## 0.5.0`. The last number is for corrections, the one before it for new functions.
2. Merge it to `main`. GitHub tests and builds everything once. When all has passed, `packaging/release/tag.sh` makes the tag and creates a unique `vX.Y.Z-release.RUN_ID` helper tag at the same commit, then dispatches `release.yml` on that helper tag with the successful main Build run ID. The helper ref makes the workflow definition available and satisfies tag-only environment protection; publication still targets the version tag. The release workflow downloads the exact artifacts from that run, verifies their source and version, and publishes them without repeating the platform builds. Each main merge has its own build, so two merges close together do not stop each other. The older version must be tagged first, or it is refused. If a later merge changes workflows, the older one is not tagged and its changes come out with the later version. A version that has a tag already is not released again; a change without a new number, such as documentation, only runs the tests.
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

A tag can still be pushed by hand. A version with a suffix, such as `0.5.0-test`, becomes a prerelease. Installed programs do not see it.

If the build of a tag fails for a reason outside the code, run it again under Actions. If the code is wrong, correct it and use the next number; a tag is never moved.
