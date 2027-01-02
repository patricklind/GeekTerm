# GeekTerm

![GeekTerm terminal prompt with an SSH connection to a core switch and a branching network diagram](assets/readme-banner.svg)

An open source, fully local terminal and session manager for network engineers.

**Status: early.** SSH, local shells, session management and credential references work on macOS. On Windows the program is tested, installed and started automatically, but nobody has used it there yet. It has been tried with simulated equipment only, not with real switches and routers. See [the feature list](docs/FEATURES.md) before you decide to rely on it. What is missing is in [TODO.md](TODO.md).

![Two terminals below each other in one tab, with the session list on the left](docs/pictures/terminals.png)

## Download

**[Download the newest version](https://github.com/patricklind/GeekTerm/releases/latest)** and choose the file for your computer in the table there:

| Computer | File that ends with |
|---|---|
| Mac with macOS 13 or later, Apple silicon or Intel | `.dmg` |
| Windows 10 (1809) or later, Intel/AMD or ARM | `-setup.exe` |
| Computers managed by an IT department | `.pkg` for Mac, `-x64.msi` for Intel/AMD, `-arm64.msi` for ARM |

They are not notarized by Apple or signed for Windows yet, so both systems show a warning the first time. All versions are on the [releases page](https://github.com/patricklind/GeekTerm/releases); the installers are under **Assets** at the bottom of each.

## What works

- SSH2 with password, key (OpenSSH and PuTTY files), OpenSSH certificate, keyboard-interactive and agent login, jump hosts, and local, remote and dynamic (SOCKS5) forwarding
- Public Key Assistant for installing a local or agent public key through an existing, host-verified SSH session
- Telnet over TLS; Telnet and raw TCP without encryption are off until you allow them for a session
- SOCKS and HTTP proxies, also saved with a name, or a proxy command
- Serial console (not tried with real hardware yet)
- Local shell (macOS; on Windows only tested automatically, not used by hand)
- Folders with inherited settings, tested with 100,000 sessions. Font, cursor, history, copy and paste, and reconnection can also be set for a folder or a session
- Tabs and terminals that you drag and snap in place, or move to another window without losing the connection, find in terminal, session logs with your own names and time stamps, slow pastes, anti-idle
- Import from OpenSSH, PuTTY, CSV and terminal programs that keep sessions as XML or in a folder of `.ini` files, export and import of sessions, and session templates
- Tabs that come back after a restart, and reconnection when the network was lost
- SFTP beside the terminal and SCP for equipment without SFTP. Interrupted SFTP downloads can also resume after a restart on the same verified server.
- Files through the terminal itself with Zmodem, Ymodem, Xmodem and Kermit, and a TFTP server that you turn on when equipment needs it
- Ping, traceroute, port check and DNS lookup beside the terminal, from this computer or from the server you are logged in to. MTR, also with MPLS labels and ASN, and a ping graph that show where and when a connection loses packets, and a speed test with iperf3, directly or through SSH. These can fill the whole window. Also a subnet calculator, a lookup of who an address belongs to, and a local diagnosis of output from equipment
- Automatic login for equipment that asks in the terminal
- Opening sessions from the command line
- Scripts that look like Python and run in one or all terminals, written or recorded ([guide](docs/SCRIPTING.md))
- Saved configurations of network equipment, encrypted, with comparison and search, also read by the clock, which tries again when something does not answer ([guide](docs/CONFIGURATIONS.md))
- Changes sent to equipment: you see every line first, and what became different afterwards ([guide](docs/CONFIGURATIONS.md#sending-a-change))
- Named layouts that open many terminals together, a list of the open ones, your own keys, also per session or folder, and a scratchpad
- Highlighting of words in the output, a command line, and saved commands for one or many terminals
- Sessions made from the equipment in NetBox or LibreNMS, which is only read
- Consoles of GNS3, EVE-NG and Cisco Modeling Labs as sessions
- Profiles for 13 kinds of network equipment: ready commands, colours, and output without pauses
- Credentials by reference: 1Password, Bitwarden, KeePassXC and HashiCorp Vault (through their own command line programs), the system keychain, SSH agents, key files, and a key of its own for a session or folder
- In 14 languages: Danish, English, Swedish, Norwegian (Bokmål), Finnish, Icelandic, Faroese, German, French, Spanish, Italian, Dutch, Polish and Portuguese (Brazil). All but Danish and English are translated by a machine ([what that means](docs/KNOWN-ISSUES.md#languages))
- Dark and light, and your own colours, also per session or folder
- Updates itself, if you turn it on, with signed versions only
- The same sessions on several computers, encrypted: directly over the local network or a VPN such as Tailscale, or through your own iCloud Drive, OneDrive or Google Drive, and encryption of the data on the computer ([guide](docs/YOUR-DATA.md)); not tried with the real cloud programs, a real VPN or two physical computers yet
- A lock that hides everything until your password is typed

It is a desktop application with its own window and menus. There is no server, no account, no telemetry and no open port, except the forwards, the TFTP server and the synchronisation directly between computers that you turn on yourself. GeekTerm looks for new versions of itself on GitHub only if you choose it, and sends a [bug report](docs/BUG-REPORTS.md) only when you write one. The interface is drawn by the operating system's web view, from files inside the application.

## Pictures

The equipment, names and addresses in the pictures are made up.

| Files beside the terminal | What changed in a configuration |
|---|---|
| ![The file panel with a download that is running](docs/pictures/files.png) | ![Two versions of a configuration compared, with added and removed lines](docs/pictures/configurations.png) |

| Network tools, here in the light theme |
|---|
| ![A check of four ports beside the terminal](docs/pictures/network-tools.png) |

## Command line

```bash
/Applications/GeekTerm.app/Contents/MacOS/GeekTerm core-sw1 Aarhus/sw2 admin@10.0.0.1:2222
```

On Windows it is `GeekTerm.exe` in the folder where it is installed. A saved session wins over a host with the same name; `--session` looks for sessions only. Everything opens in the GeekTerm that is running. Passwords are refused, since other programs can read a command line. If you forget the password for the lock, quit GeekTerm and start it with `--forget-lock`.

## Build

You need Go 1.27.5 or later, Node 26 and, on macOS, the Xcode command line tools.

```bash
make deps
make app      # build/GeekTerm.app for Apple silicon and Intel
make dmg      # disk image
make pkg      # disk image, and a package for managed Macs
make windows  # build/windows/<arch>/GeekTerm.exe, from any system
make test
make lab      # tests against real servers in local Docker containers
make scan     # known vulnerabilities
make sbom     # lists of components (CycloneDX)
```

The macOS build is ad-hoc signed, not notarized, so macOS warns when it is opened on another Mac. To build the Windows installer with Inno Setup, run `make windows` and `go run github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0 generate webview2bootstrapper -dir build/windows` first. Then substitute the source version for X.Y.Z in `iscc /DAppVersion=X.Y.Z packaging\windows\geekterm.iss`. The `.msi` packages for managed PCs are made with WiX 5 from `packaging/windows/geekterm.wxs`. None of them are signed either.

## Release

Follow the [versioning rules](VERSION.md) and [release guide](docs/RELEASING.md). GitHub Actions prepares the next version, and publishes it from the successful build of `main` when a person has merged it. [How GitHub tests, merges and publishes](docs/CI-CD.md) explains the whole way.

## 1Password

Install the `op` CLI, then turn on **Settings > Developer > Integrate with 1Password CLI** in the 1Password app. In GeekTerm, open **File > Credential profiles** and pick the item. GeekTerm stores only the reference (`op://vault/item/field`) and asks 1Password each time you connect.

## Bitwarden, KeePassXC and HashiCorp Vault

GeekTerm uses the programs these come with, and stores only a reference to the entry.

| | Needs | Reference |
|---|---|---|
| Bitwarden | The `bw` CLI, and `bw login` once in a terminal | `bw://item-id/password` (or `username`, `totp`, `field/name`) |
| KeePassXC | KeePassXC with `keepassxc-cli` | `keepassxc:///path/file.kdbx?entry=/Group/Entry&field=Password` |
| HashiCorp Vault | The `vault` CLI, and `vault login` in a terminal | `vault://server:8200/mount/path#field` |

Bitwarden and KeePassXC entries can be found and picked under **File > Credential profiles**. When one of them is locked, GeekTerm asks for its master password in a dialog of its own. It stays open for 15 minutes (a setting) after the last use; **File > Forget Typed Passwords** closes it at once. These have been tested with simulated programs, not yet with real accounts.

## Documentation

[Your data](docs/YOUR-DATA.md) · [Architecture](docs/ARCHITECTURE.md) · [Security](docs/SECURITY-ARCHITECTURE.md) · [Status](docs/PROJECT-STATUS.md) · [Tracker](docs/IMPLEMENTATION-TRACKER.md) · [Tests](docs/TEST-STRATEGY.md) · [Known issues](docs/KNOWN-ISSUES.md) · [Contributing](CONTRIBUTING.md) · [Reporting vulnerabilities](SECURITY.md)

Apache License 2.0.
# GeekTerm
