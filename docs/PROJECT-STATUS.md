# Project status

Updated 2026-12-26, version 0.1.0.

| Phase | Content | Status |
|---|---|---|
| 0 | Research, feature list, technology check, security design | Done |
| 1 | Desktop application, terminal, SSH, database, session manager | Working on macOS; on Windows it starts, but only the build server has run it; remaining items in the tracker |
| 2 | Telnet, serial, proxies, highlighting, logging, commands, layouts | Telnet, raw TCP, serial (no hardware test yet), proxies, highlighting and commands built; the rest not started |
| 3 | Credential providers | 1Password, keychain and agent built; the rest not started |
| 4 | Vendor profiles, multi-session, NetBox, LibreNMS, network tools | Not started |
| 5 | Scripting, automation, file transfer, configuration management | Not started |
| 6 | Plugins, themes, migration, optional AI | Not started |
| 7 | Remaining features, performance, security testing | Not started |
| 8 | Signed installers, releases | Unsigned packages; a `v*` tag makes a draft release; done for 0.1.0, whose checksums and Mac signature were checked |

## Platforms

| Platform | Status |
|---|---|
| macOS arm64 | Built and tried |
| macOS amd64 | Built into the same application; starts under Rosetta, not tried on an Intel Mac |
| Windows amd64, arm64 | Core tests pass and the window opens on x64 and ARM64; the installer installs and uninstalls on x64 (GitHub Actions, 2026-12-26). Nobody has used it on a Windows computer yet |
| Linux | Core passes `go vet` for Linux; the desktop part has not been built |

## Measurements (MacBook with M2 Pro)

| Measurement | Result |
|---|---|
| Search in 100,000 sessions, broad query | 2.9 ms |
| Index 100,000 sessions at start | 165 ms |
| 200 simulated sessions, 1 MB each, in one process | 239 ms |
| 30 MB of output over SSH, drawn in the application | 2.5 s |
| Resident memory after that, 100,000 sessions loaded | about 200 MB core, 375 MB web view |
