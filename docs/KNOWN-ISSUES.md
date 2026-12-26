# Known issues

- Closing a window or quitting ends live sessions without a warning.
- The layout is not restored after a restart.
- A change of menu language takes effect after a restart.
- Many error messages from the core are in English.
- Local shells and the SSH agent do not work on Windows.
- The macOS build is not notarized.
- macOS pauses drawing in windows that are fully covered; the terminal catches up when it becomes visible.
- SSH has no compression, GSSAPI, FIDO2, smart card or proxy command support.
- Passwords cannot be reliably wiped from memory (see the security document).
- The Go module path is `github.com/geekterm/geekterm`, which differs from the repository address. Building works; `go install` from the address does not.
- `frontend/public/logo.svg` is unused but is copied into the bundle.
