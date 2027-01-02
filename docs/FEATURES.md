# Features

What GeekTerm can do today and what is planned.

**Done** = implemented and checked by a test or in the running application. **Partly** = the note says what is missing. **No** = not started.

Status: 61 done, 35 partly, 20 not started, of 116.

| Area | Function | Status | Note | Phase |
|---|---|---|---|---|
| Protocols | SSH2 | Done | Tested against OpenSSH, not against network devices | 1 |
|  | Local shell, with a choice of which | Partly | macOS checked; Windows (PowerShell, Command Prompt and Git Bash tried by tests, WSL not), typed into in the window of a test build by GitHub Actions (x64), not used by hand; on Linux the tests start shells, but there is no desktop program | 1–2 |
|  | Run a command instead of a shell on connect | Done | SSH; tried against a simulated server only | 2 |
|  | Telnet, including window size (NAWS) | Done | Off until allowed for each session; tested against simulated servers, not against network devices | 2 |
|  | Telnet over TLS | Done | Certificates are checked, and unknown ones accepted like host keys; tested against telnetd behind stunnel, not with equipment. No certificate of your own | 7 |
|  | Serial ports | Partly | Speed, data bits, parity, stop bits, break and flow control (RTS/CTS or XON/XOFF). Tested with a simulated line, not with hardware; RTS/CTS only that it is turned on | 2 |
|  | Named pipes to virtual machines | No |  | 7 |
|  | Raw TCP | Done | Off until allowed for each session | 2 |
|  | SSH1 | No | Broken protocol; decided against for now | 7 |
|  | TN3270 | No |  | 7 |
|  | RDP | No |  | 7 |
|  | TAPI modem | No |  | 7 |
|  | IPv6 addresses | Done |  | 1 |
| SSH login | Password, public key, keyboard-interactive | Done |  | 1 |
|  | RSA, ECDSA, Ed25519 keys | Done | Checked with OpenSSH, from a file and from an agent: RSA 2048 and 3072, P-256, P-384, P-521 and Ed25519 | 1 |
|  | DSA keys | No | Broken algorithm; decided against for now | 7 |
|  | PuTTY PPK keys | Partly | Versions 2 and 3, written from the published format. No file made by PuTTY itself has been tried. Argon2d is not supported | 3 |
|  | A key of its own for a session or folder | Done | A file, or one key in the system's agent or 1Password's. No other key is offered then. Public Key Assistant saves its choice on the active saved session after a successful install or when the key is already present | 3 |
|  | OpenSSH certificates | Done | Beside the key, at a path of its own, or with the key in an agent | 3 |
|  | X.509, PIV/CAC smart cards, PKCS #11, PKCS #12 | No |  | 7 |
|  | GSSAPI/Kerberos login and key exchange | No |  | 7 |
|  | Agent login | Partly | The agent of the system, of 1Password or the one in `~/.ssh/config`. Windows agent written, never run | 1–3 |
|  | Keys as in `~/.ssh/config` | Partly | `IdentityAgent`, `IdentityFile`, `IdentitiesOnly` and `PubkeyAuthentication` by host. `Match` with `host`, `originalhost`, `user`, `localuser` and `all`, and the configuration of the system, are followed; conditions that run a command are not | 3 |
|  | Agent forwarding | Partly | Checked with OpenSSH on macOS; the Windows agent has not been tried | 1 |
|  | Preload keys in the agent | Partly | Added from File > SSH Keys, for a limited time if you like; not by itself at start | 3 |
|  | Generate and convert keys | Done | Ed25519, ECDSA and RSA. Saved in OpenSSH's format | 3 |
|  | Public Key Assistant (upload a key to a server) | Done | Local keys and public keys from the system or 1Password SSH agent; uses an already connected SSH session and a Unix shell with `~/.ssh/authorized_keys` | 3 |
|  | Remember a typed password while the application runs | Done | In memory, if you tick it, and only after a login that worked | 3 |
| SSH | Modern ciphers and key exchange | Partly | What Go's SSH library offers; group15 and group17 are not among them | 1, 7 |
|  | Legacy algorithms per session | Done | Off by default | 1 |
|  | Host key verification | Done |  | 1 |
|  | View, remove, import and export host keys | Done | `known_hosts` files. Names that are scrambled are recognised when there is a saved session for the server. Patterns and authorities are not imported | 1 |
|  | Compression | No |  | 7 |
|  | Local and dynamic (SOCKS) forwarding | Done |  | 1 |
|  | Remote forwarding | Done | Tested against the simulated server and tried against OpenSSH | 1 |
|  | X11 forwarding | No |  | 7 |
|  | Jump hosts (dependent sessions) | Done | Up to 8, with loop detection | 1 |
|  | Named firewall/proxy configurations | Done | SOCKS4, SOCKS5, HTTP and HTTPS, for sessions and folders, or an address of their own. A proxy command is per session | 2 |
|  | FIPS mode | No |  | 7 |
| Terminal | Xterm, VT100/102/220, Linux | Partly | Provided by xterm.js; no vttest run yet | 2 |
|  | VT320, ANSI, SCO ANSI, TVI 910/925, Wyse 50/60 | No |  | 2, 7 |
|  | 256 and 24-bit colour, attributes, mouse | Partly | Provided by xterm.js | 1 |
|  | Double width and height characters | No |  | 7 |
|  | Unicode and CJK | Partly | Æ, ø and å checked | 1 |
|  | Right-to-left text | No |  | 7 |
|  | Other character sets, national replacement sets | Partly | 23 sets, for a session or a folder: Latin, DOS, Windows, Cyrillic, Greek, Chinese, Japanese and Korean. Not ISO 2022, and no national replacement sets | 2 |
|  | 80/132 column switching, fixed column count | Done | For a session or a folder. Equipment may switch only after it has asked to (`CSI ? 40 h`) | 2 |
|  | Scrollback | Done | Up to 1,000,000 lines; global, folder or session setting | 1 |
|  | Colour schemes | Done | Nine and your own, for the whole application, a folder or a session. Import from iTerm2, Windows Terminal, kitty, Ghostty and X resources, tried with files written for the tests | 2 |
|  | Cursor, line height, spacing, bell, bold and contrast | Partly | Global preferences can be overridden by folder or session, with a field-level reset to inheritance; packaged per-session behavior has not been checked by hand | 2 |
|  | Alt as Meta (Emacs mode) | Partly | A setting for Option on macOS, also for a folder or a session, not tried by hand; Alt on Windows and Linux is Meta already, not tried there | 2 |
|  | Find in terminal | Partly | Includes regular expressions, and shows which match is marked out of how many (counts to 1,000) | 1 |
|  | Column selection | Partly | Provided by xterm.js, not tried | 1 |
|  | Copy on select | Partly | Enabled by default; can be overridden by folder or session. Settled terminal selections replace the system clipboard. Not yet verified in the packaged app | 1 |
|  | Paste with middle or right click | Done | Global settings can be overridden by folder or session; tried in the interface test only | 2 |
|  | Copy with colours | Partly | From the right-click menu, as HTML and text; checked in a browser, not yet in the packaged application. A block selection is copied without colours | 2 |
|  | Multi-line paste confirmation | Partly | Can be turned off, also for a folder or a session, but GeekTerm always asks when a line may restart or delete something. Logic tested; dialog tried with a simulated core, not in the real window | 1 |
|  | Line and character send delay, wait for prompt | Done | For pastes; the command line has its own pace | 2 |
|  | Anti-idle text | Done | Not while a line is half written or a password is asked for | 2 |
|  | Open links | Done | Always shows the real address first. Opens with a click, or with Cmd or Ctrl and a click; also a choice for a folder or a session | 1 |
|  | Keyword highlighting: words, regular expressions, colours | Done | Plain text or a pattern; a text marked for the moment can be kept. One list for the whole application; no per-session lists | 2 |
|  | Ad hoc highlighting of a selected text | Done | From the right-click menu, in all terminals of the window until it closes | 2 |
| Keyboard | Key mapping per session: text, script, menu, program | Partly | Text, script and menu, for the application, a folder or a session. A key cannot start another program | 2 |
|  | Graphical keymap editor | Partly | A list where the keys are pressed; no picture of a keyboard | 2 |
|  | Alternate Xterm keyboards (216+, R6), keymap files | No |  | 7 |
| Logging | Session log to file, start on connect | Done | Also from the menu | 2 |
|  | Name substitution, daily rotation, pause and resume | Done |  | 2 |
|  | Custom text on connect, disconnect and each line | Done |  | 2 |
| Sessions | Nested folders, drag and drop, search | Done | Tried with 100,000 sessions. Whole words come first, and results show their folder | 1 |
|  | Quick Connect | Done |  | 1 |
|  | Connect bar with autocomplete | Done | Quick Connect offers saved sessions while typing, and understands a pasted `ssh` command with a port and user name | 1 |
|  | Open several sessions or a folder in tabs | Done | At most 100 from a folder | 2 |
|  | Inherited folder settings | Done |  | 1 |
|  | Edit several sessions at once | Done | What weakens security is changed for one session at a time | 2 |
|  | Automatic sessions at start, reopen last sessions | Done | Tabs, panes and windows of the last run, connected or waiting for Enter, and a list of sessions that always open and connect | 2 |
|  | Snapshots: named groups with layout | Done | Opened connected, or waiting for Enter. Nothing that was typed is kept | 2 |
|  | List of open sessions with filter and multi-select | Done | Connect, disconnect or close the chosen ones; the terminals of one window | 2 |
|  | Session lock | Done | A password for the whole application, at once, after a time without use, and at start. Not per session | 2 |
|  | Automated logon (expect and send) | Done | Steps for each session; tried with simulated equipment only | 2 |
|  | Import and export, CSV import, conflict choices | Done | Known sessions are skipped or added again. They go in a new folder or join folders that are there | 6 |
|  | Session templates | Done | Saved from a session, chosen for a new one | 6 |
|  | Import from other terminal programs | Partly | OpenSSH, PuTTY and KiTTY, and programs that export XML or keep a folder of `.ini` files. All files but those of OpenSSH were written by the tests; the Windows registry has not been tried by hand | 6 |
| Credentials | Reusable credential profiles | Done |  | 1 |
|  | Operating system keychain | Partly | Not checked with the real keychain in the running application | 3 |
|  | 1Password | Partly | Tested with a simulated CLI only | 3 |
|  | Bitwarden, KeePassXC and HashiCorp Vault | Partly | Tested with simulated CLIs only. Vault references are typed; there is no list to pick from. Other password managers are not built | 3 |
|  | Configuration passphrase | No | Passwords are kept outside the database instead | 3 |
| Interface | Tabs with status | Done |  | 1 |
|  | Split panes | Done |  | 1 |
|  | Drag tabs, terminals and sessions to snap in place | Done | Beside, along a side, change places, own tab; preview, undo, and the same from menus and keys | 2 |
|  | Several windows | Done | Tabs and terminals move between them and stay connected. The drag out of a window was simulated, not made with a mouse | 2 |
|  | Tab groups, tile and cascade | Partly | Terminals in a tab are arranged as a grid, side by side or on top of each other. No groups, no cascade | 2 |
|  | Command window: history, send to active, all or visible | Done | This terminal, the tab or all; asks before sending to several | 2 |
|  | Button bar | Done | Text commands only | 2 |
|  | Command Manager | Done | Create, edit, order, folders, and variables that are asked for | 2 |
|  | Scratchpad | Done | One text for the whole application, stored unprotected | 2 |
|  | Dark and light mode follow the system | Done |  | 1 |
|  | Customise toolbar and menus, window transparency | No |  | 7 |
|  | Interface in 14 languages | Partly | Danish, English, Swedish, Norwegian (Bokmål), Finnish, Icelandic, Faroese, German, French, Spanish, Italian, Dutch, Polish and Portuguese (Brazil). Follows the language of the system, or a choice. All but Danish and English are translated by a machine and not read by native speakers | 1 |
|  | Turn functions off and on | Done | Settings > Functions, 11 functions, per computer. The core refuses to start what is off. Tried on macOS | 1 |
|  | Mark equipment as production | Partly | For a session or a folder: red frame, bar and shield, and a warning when the prompt shows another name. Tried with FRRouting and Linux; the prompts of other equipment are from documentation and tests | 1 |
| Automation | Scripts without code | Done | Steps to fill in, kept as Starlark. Tested with a simulated switch, not with equipment. See [SCRIPTING.md](SCRIPTING.md) | 5 |
|  | Python scripting | Partly | Starlark, a dialect of Python without modules: send, wait, run with paging, passwords from the profile, files, several terminals at once. Each script runs in a process of its own and is stopped when it uses more than 512 MB of memory. Tested against a simulated switch, a local shell and OpenSSH in Docker, not against network devices. See [SCRIPTING.md](SCRIPTING.md) | 5 |
|  | VBScript, JScript, PerlScript, COM | No |  | 7 |
|  | Script recorder and editor | Done | Editor with a check before saving, and a recorder; tested with a simulated switch. Single keys are recorded only as answers to yes or no | 5 |
|  | Command line: open a session or address | Done | SSH addresses and saved sessions; tried on macOS | 2 |
|  | Saved configurations of equipment: versions, comparison, search | Partly | 13 kinds of equipment, encrypted. Tested with simulated answers, not with real devices. By the clock while GeekTerm is open and not locked | 5 |
|  | Send a configuration: preview, a yes first, stop at a refusal, comparison afterwards | Partly | 12 kinds of equipment, one device at a time. Cisco IOS / IOS XE PEM certificate import is supported; tried with simulated answers and FRRouting, not with equipment from the makers | 5 |
|  | Command line tools for transfer, shell and keys | No |  | 5 |
| Transfer | SFTP tab, drag and drop | Partly | A panel next to the terminal; drop files on it to send them. Interrupted downloads can resume after a restart, also after a forced stop, for the same verified server identity. Uploads resume after a lost connection while GeekTerm runs. No dragging files out | 5 |
|  | X/Y/Zmodem, Kermit, ASCII and binary send | Partly | All built; tested with `sz`/`rz`, C-Kermit and G-Kermit over SSH and Telnet, not with equipment or a serial line | 5 |
|  | TFTP server | Done | Off until it is started; tested with four client programs, not with equipment | 5 |
|  | SCP; FTP, FTPS, WebDAV, S3 | Partly | SCP for files whose names are known, tested with OpenSSH; the others not started | 5, 7 |
| Printing | Print screen, selection, automatic and host-based | No |  | 7 |
| Deployment | Installer for each platform | Partly | macOS disk image and `.pkg` (Apple silicon and Intel); Windows installer and `.msi` (Intel/AMD and ARM), installed and removed by GitHub Actions; nothing for Linux | 8 |
|  | MSI for Group Policy | Partly | The `.msi` packages install for everybody on the computer; installing them through Group Policy has not been tried | 8 |
|  | Choose the configuration folder | Done | At the first start and later; also through an environment variable. Tried on macOS | 8 |
|  | Update check | Done | Opt-in. Also fetches and installs, with signed versions only. A real update was tried on macOS, and is tried on Windows for each change. Also when it is installed for all users on Windows | 8 |
|  | Report a bug | Partly | Through the browser. The receiver that makes an account unnecessary is built and tested against a simulated GitHub, but not put up | 8 |

## Beyond the list

The same sessions on several computers directly over the local network or a VPN, without cloud or server: built, tried in the application with four simulated computers on two networks, not with physical computers, Windows or a real Tailscale. See [YOUR-DATA.md](YOUR-DATA.md).

Encryption of the data, and the same sessions on several computers through iCloud Drive, OneDrive, Google Drive or a shared folder, encrypted: built, tried on macOS with a folder that imitates iCloud Drive, not with the real cloud programs. See [YOUR-DATA.md](YOUR-DATA.md).

Reconnection when the network was lost: done. It waits longer between attempts, never tries again after a refused login, and can be set for everything, a folder or a session.

A command palette for menus, saved commands, open terminals and sessions, favorites and recent sessions in the session list, and a backup of the database: built. A number on the icon in the Dock (macOS) or a flashing button on the taskbar (Windows and Linux) when something happened: built, but nobody has seen the number or the flash.

Sessions from the equipment in NetBox and LibreNMS, which are only read: done, tried against NetBox 4.7.8 and LibreNMS 26.12.2.

Consoles of labs as sessions: done for GNS3, tried against 2.2.54 and 3.0.5 with a console opened on each. EVE-NG and Cisco Modeling Labs are built from their published interfaces and tried with imitated servers only.

Profiles for 13 kinds of equipment, with commands, colours and output without pauses: done, written from the vendors' documentation and tried with simulated equipment only.

Network tools: ping, traceroute, port check, DNS lookup and subnet calculator: done. The subnet tool also plans variable-length IPv4 and IPv6 subnets from requested host counts. The port check and DNS lookup can also go through the SSH connection of a terminal. Ping and traceroute can also run on the server of that terminal, with its own programs. Who an IP address, an AS number or a MAC address belongs to can be looked up.

The window has connections and measurements at the top, sessions at the left and the tools with their names at the right edge: built. In a narrow or low window the names give way to pictures with a tooltip. The start page is a field that finds saved sessions or connects to an address, with favorites, recent sessions and layouts below.

MTR, ping graph and iperf3: done. They have buttons beside Local terminal and open in a tab of their own, which can fill the window while it measures. MTR asks every step on the way to a device each second, or more seldom, and shows loss, average and slowest answer for each, a graph of the chosen one, and in words where the loss begins. The ping graph does the same for the device alone, for up to a day. Both work from this computer, without administrator rights, until they are stopped or the tab is closed, or for a chosen number of packets, whose size can be chosen. MTR also shows the MPLS labels that routers tell of (macOS and Linux), and when chosen the ASN of each public step from Team Cymru; the most steps can be set, and standard deviation, largest variation and the number of lost packets be shown. It sends ICMP only; UDP and TCP are not built. The iperf3 test measures upload, download or both against an iperf3 server, with TCP (1 to 16 connections) or UDP at a chosen speed. Through the SSH connection of a terminal it uses TCP, against a server that the SSH server can reach, or one that GeekTerm starts there for the test.

Local device diagnosis: Network tools > Diagnose analyzes, when the user presses its button, what the active terminal shows (the marked text, or the newest 1,000 lines), or a bounded excerpt pasted by the user, for supported interface states, non-zero RX/TX error and drop counters, and Rx optical power below a threshold reported by the optic. It also searches the bundled, read-only catalogue of 500 context-specific scenarios. An explicit Watch the terminal control can also recognize completed lines as they come. It is off by default and ends when the panel is closed. Both check 109 licensed parser signatures against both the parser tag and complete documented message shape, plus specific generic interface-state and non-zero counter patterns. A common word or tag alone cannot create a parser finding. Generic matches are marked vendor and release unverified. Excerpts are redacted; matching is local, transient, and sends no commands or network requests. At most one incomplete line of 4 KiB is kept for 30 seconds. Findings are clues, not root-cause confirmation. A vendor or platform mention does not validate commands for that device, and scenario severity is advisory. Catalogue commands are reference text only. Source links open only after the user selects them. The analyzer stores no transcript; existing session logging remains governed by the session's current setting. Truncated messages, and messages that the equipment itself has wrapped, may not match, and real equipment coverage remains to be validated. Catalogue provenance and license scope are documented in [data/noc/README.md](../data/noc/README.md).

## Also planned

Optional AI that is off by default. It is not started.
