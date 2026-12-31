GeekTerm is a terminal and session manager for network engineers: SSH, Telnet, serial and files, with passwords from your password manager.

| Computer | Download |
|---|---|
| Mac with macOS 13 or later, Apple silicon or Intel | [`GeekTerm-@VERSION@.dmg`](https://github.com/patricklind/GeekTerm/releases/download/v@VERSION@/GeekTerm-@VERSION@.dmg) |
| Windows 10 (1809) or later, Intel/AMD or ARM | [`GeekTerm-@VERSION@-setup.exe`](https://github.com/patricklind/GeekTerm/releases/download/v@VERSION@/GeekTerm-@VERSION@-setup.exe) |
| Macs managed by an IT department | [`GeekTerm-@VERSION@.pkg`](https://github.com/patricklind/GeekTerm/releases/download/v@VERSION@/GeekTerm-@VERSION@.pkg) |
| PCs managed by an IT department, Intel/AMD | [`GeekTerm-@VERSION@-x64.msi`](https://github.com/patricklind/GeekTerm/releases/download/v@VERSION@/GeekTerm-@VERSION@-x64.msi) |
| PCs managed by an IT department, ARM | [`GeekTerm-@VERSION@-arm64.msi`](https://github.com/patricklind/GeekTerm/releases/download/v@VERSION@/GeekTerm-@VERSION@-arm64.msi) |

## Good to know

- The programs are not notarized by Apple or signed for Windows, so both systems show a warning the first time.
- The `.pkg` and `.msi` files install for everybody on the computer and need an administrator, for example with `msiexec /i GeekTerm-@VERSION@-x64.msi /qn`. On Windows, all-users Setup and MSI installations of v0.10.0 or later can update through the matching installer with administrator approval. Earlier all-users installations need a manual upgrade first. On macOS, the built-in updater requires write access to the application bundle and its parent folder.
- The `.msi` files do not bring Microsoft's WebView2, which Windows 11 has already.
- Remove a copy that was installed with `-setup.exe` before you use the `.msi`, or the PC will have both.
- `GeekTerm-@VERSION@-macos.zip`, the two `-windows-` files and `update.json` are used by the app when it updates itself. `SHA256SUMS` lets you check your download, and the `.cdx.json` files list the components.

## New in @VERSION@

