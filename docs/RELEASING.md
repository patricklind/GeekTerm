# Making a release

## Once: the key for updates

Installed programs only accept versions signed with this key. If it is lost, they can never update themselves again, and everybody must install by hand.

1. Make the key. The private half goes in the file you name, outside the project. The public half goes in `internal/update/key.go`.

   ```bash
   go run ./packaging/release key ~/geekterm-update-key.txt
   ```

2. On GitHub, under Settings > Environments, make the environment `release`. Let only tags like `v*` use it, and choose yourself as required reviewer. Without this everybody who may push to the project can read the key. Then save the private half there as `UPDATE_KEY`:

   ```bash
   gh secret set UPDATE_KEY --env release < ~/geekterm-update-key.txt
   ```

3. Keep a copy in a password manager, since GitHub never shows a secret again. Then delete the file.
4. Commit `internal/update/key.go`.

Until the key is made, releases are built without `update.json`, and GeekTerm does not look for updates.

## Each time

1. Set the version in `internal/app/services.go`, `frontend/package.json` and `package-lock.json`, and give it a heading in `CHANGELOG.md`.
2. When that is on `main` and the tests have passed, push the tag, such as `v0.3.0`.
3. GitHub builds and tests everything and makes a draft with:
   - the Windows installer and the Mac disk image, which people install from
   - `.pkg` and `.msi`, for computers that an IT department manages
   - `-macos.zip` and `-windows-….exe`, which installed programs fetch
   - `update.json`, which is signed, `SHA256SUMS` and the lists of components
   The text begins with what to download, from `packaging/release/notes.md`, and goes on with the section in `CHANGELOG.md`. The release stops if a file that the text names is missing.
4. Read the draft and publish it as the latest release. From then on installed programs find it.
5. Change the version in the download links of `README.md`.

A tag with a suffix, such as `v0.3.0-test`, becomes a prerelease. Installed programs do not see it.
