# Project status

Release baseline: [v0.13.1](https://github.com/patricklind/GeekTerm/releases/tag/v0.13.1). This page and the documents beside it follow the source on `main`, which can be newer. Test and benchmark dates below identify the runs that produced the evidence.

| Phase | Content | Status |
|---|---|---|
| 0 | Research, feature list, technology check, security design | SecureCRT 9.7 feature catalogue mapped to platform scope and acceptance gaps in [FEATURE-PARITY-MATRIX.md](FEATURE-PARITY-MATRIX.md); feature-by-feature parity verification remains open |
| 1 | Desktop application, terminal, SSH, database, session manager | Working on macOS; on Windows it starts, but only the build server has run it; remaining items in the tracker |
| 2 | Telnet, serial, proxies, highlighting, logging, commands, layouts | Telnet with and without TLS, raw TCP, serial (no hardware test yet), proxies, highlighting, commands, keys, scratchpad, restored and named layouts, sessions that open at the start, a lock, own colours, terminal settings per session and folder, reconnection, import and export, automatic login, opening from the command line built; the rest not started |
| 3 | Credential providers | 1Password, Bitwarden, KeePassXC, HashiCorp Vault, keychain, agent, SSH key tools and certificates built. The Public Key Assistant can install a local public key or one from an agent, and saves the choice on the session. The password managers are tested with simulated CLIs only |
| 4 | Vendor profiles, multi-session, NetBox, LibreNMS, network tools | Sessions from NetBox and LibreNMS built, tried against NetBox 4.7.8 and LibreNMS 26.12.2 in containers; consoles from GNS3 tried against 2.2.54 and 3.0.5, from EVE-NG and Cisco Modeling Labs with imitated servers only; equipment profiles built, tried with simulated equipment only; ping, traceroute, port check, DNS lookup, subnet calculator and variable-length subnet planning built; MTR, ping graph and iperf3, also through SSH, built and tried against iperf3 and a small routed network in containers, not by hand on Windows |
| 5 | Scripting, automation, file transfer, configuration management | SFTP downloads can resume after a restart on the same verified server. SCP is available; Xmodem, Ymodem, Zmodem, Kermit and a TFTP server built, not tested with equipment; scripts built, tested with simulated equipment; saved configurations with comparison, search and reading by the clock built, tested with simulated equipment; sending configurations built, tested with simulated equipment and FRRouting |
| – | First steps, choice of folder, encryption of the data, synchronisation through your own cloud or directly between computers | Built, tried on macOS with a folder that imitates iCloud Drive |
| 6 | Plugins, themes, migration, optional AI | Not started |
| 7 | Remaining features, performance, security testing | Performance measurements are listed below. Automated security checks run in CI. Open work is tracked in [TODO.md](../TODO.md). |
| 8 | Signed installers, releases | Unsigned packages; a new version on `main` is tagged and released by GitHub Actions when all tests pass ([guide](CI-CD.md)). v0.13.1 has 12 published assets. The update from 0.3.0 to 0.4.0 was tried on macOS |

## Platforms

| Platform | Status |
|---|---|
| macOS arm64 | Built and tried |
| macOS amd64 | Built into the same application; starts under Rosetta, not tried on an Intel Mac |
| Windows amd64, arm64 | Core tests pass and the window opens on x64 and ARM64; the installer installs and uninstalls on x64, the `.msi` on both, an update of a copy installed for all users is tested on x64 with both, and typing in a local terminal is tested on x64 (GitHub Actions). Nobody has used it on a Windows computer yet |
| Linux | The Go tests of the core pass on Linux, and the code of the window passes `go vet` there (GitHub Actions). No Linux program is made, and the window has not been tried |

## Measurements (MacBook with M2 Pro)

| Measurement | Result |
|---|---|
| Search in 100,000 sessions, broad query | 2.9 ms |
| Index 100,000 sessions at start | 165 ms |
| 200 simulated sessions, 1 MB each, in one process | 239 ms |
| 30 MB of output over SSH, drawn in the application | 2.5 s |
| The application with 10, 25, 50 and 100 connected SSH tabs, memory of all its processes | about 300, 500, 810 and 1,470 MB; 145 MB of core and web view with one tab |
| From start until 100 restored tabs are connected | under 10 s |
| The core alone, 10 to 100 SSH sessions to a simulated server, 3 runs: all connected | 7–38 ms |
| – memory per session, including the simulated server | 270–320 kB |
| – command to answer while the others are open, median / 95 % | 57–80 µs / 91–203 µs |
| – all sessions sending at once | 355–1,724 MB/s; varies with what else the computer does |
| Resident memory after that, 100,000 sessions loaded | about 200 MB core, 375 MB web view |

The core numbers come from `make bench`. The numbers for the application were read with `footprint` on 2026-12-27, with a test server on the same computer and empty terminals.
