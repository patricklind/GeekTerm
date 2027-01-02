# To do

Everything that is missing before GeekTerm can be called finished, most important first. What works is in [docs/FEATURES.md](docs/FEATURES.md), and limits of what is built are in [docs/KNOWN-ISSUES.md](docs/KNOWN-ISSUES.md).

Of 116 functions, 61 are done, 35 partly and 20 not started.

Marks: 👤 needs you, equipment or an account; 💻 can be built without that.

## 1. Release readiness

- [ ] 👤 Keep a copy of the key that signs updates in a password manager, and delete the file ([guide](docs/RELEASING.md)). If it is lost, installed programs can never update themselves again
- [ ] 👤 Decide what to do with the draft release of 0.1.0. Check its current status before taking action
- [ ] 👤 Apple Developer account: sign and notarize the Mac program, so macOS does not warn
- [ ] 👤 Certificate for Windows: sign the program, the installer and the `.msi` packages
- [ ] 👤 Use GeekTerm on a real Windows 11 computer: local shell, SSH agent, dialogs, command line, TFTP and its firewall question, high-DPI and several screens
- [ ] 👤 Use GeekTerm for daily work with real switches, routers and firewalls
- [ ] 💻 Test an upgrade with the installers. On Windows an update of the program itself, and of what is installed for all users with the installer and the `.msi`, is tried for each change, to a version made for the test. An upgrade between two real releases, and of a copy installed for one user, is not tried there. The update from 0.3.0 to 0.4.0 was tried on macOS. The core of 0.4.0 has opened data written by the core of 0.3.0 on macOS, with sessions, a folder and its settings kept
- [ ] 💻 Automated packaged-app interface coverage on all platforms; Windows CI types into a local terminal, checks the rendered output, and works the command palette and the find field with the keyboard. macOS and Linux have nothing like it

## 2. Built, but not tried with the real thing

- [ ] 👤 Equipment profiles, saved and sent configurations, automatic login and scripts with real equipment: Cisco, Juniper, Fortinet, Arista, Nokia, Huawei, HPE, Aruba, Palo Alto and MikroTik
- [ ] 👤 Serial port with a real cable, also RTS/CTS and XON/XOFF
- [ ] 👤 1Password with a real account, also logging in with a key of its SSH agent through `~/.ssh/config`
- [ ] 👤 The livelier interface on macOS 13 and on Windows; so far seen in Chromium, and briefly in the program on macOS 27
- [ ] 👤 Bitwarden, KeePassXC and HashiCorp Vault with real accounts and databases
- [ ] 👤 The keychain of the system in the running program
- [ ] 👤 The synchronisation between two real computers through iCloud Drive, OneDrive and Google Drive; so far only with a folder that imitates iCloud Drive, on one Mac
- [ ] 👤 The synchronisation directly between two real computers, one of them with Windows and its firewall, and over a real Tailscale; so far only between containers on two networks
- [ ] 👤 The first steps, encryption and moving the data on Windows
- [ ] 👤 Consoles from a real EVE-NG server and a real Cisco Modeling Labs server; so far only imitated ones
- [ ] 👤 PuTTY keys made by PuTTY itself
- [ ] 👤 Xmodem, Ymodem, Zmodem, Kermit, TFTP and SCP with equipment
- [ ] 👤 An Intel Mac
- [ ] 👤 The new Windows parts by hand: private permissions of a new key file, a proxy command that is stopped with its programs, and the SSH configuration of the system. So far only tested on GitHub's computers
- [ ] 👤 Screen readers: VoiceOver and Narrator
- [ ] 👤 Put back a backup in the packaged program, on macOS and Windows
- [ ] 👤 Open an exported table in Excel and Numbers, change it, and import it again
- [ ] 💻 In the real window: find on Windows (tried on macOS in a local terminal), copy, column selection, paste question, context menus, files dropped from Finder and Explorer, changed host key
- [ ] 💻 Run vttest, and correct what it finds

## 3. Missing functions that matter most to network engineers

- [x] Variable-length IPv4 and IPv6 subnet plans from requested host counts
- [ ] 💻 Expand NOC Diagnose with case-linked built-in checks, a sanitized editable incident report, and more verified real-device output fixtures
- [x] 🔒 Review and document the supplied catalogue provenance and license scope; user confirmed the scenarios are original GeekTerm text
- [ ] 👤 Fetch the real list of makers of MAC addresses once from GeekTerm. It was only tried with small lists made for the tests
- [ ] 👤 Send configurations to Palo Alto PAN-OS. It needs a firewall to try on: the public documentation does not say how to throw a change away without touching what other administrators are doing
- [x] 💻 Send a validated PEM X.509 certificate with Cisco IOS / IOS XE `crypto pki import`; test against real equipment remains
- [ ] 💻 Import sessions from more terminal programs than OpenSSH, PuTTY and those with XML or `.ini` files
- [ ] 👤 Import of an XML export and a folder of `.ini` files that a terminal program has written itself, through the file dialogs
- [ ] 👤 Import from PuTTY on a Windows computer, with sessions that PuTTY itself has saved
- [ ] 💻 FIDO2 security keys for SSH
- [ ] 💻 Smart cards: PIV, PKCS #11, PKCS #12 and X.509
- [ ] 💻 Kerberos login (GSSAPI)
- [ ] 💻 A profile for Cisco ACI
- [ ] 💻 SSH compression, and key exchange group15 and group17
- [ ] 👤 Telnet over TLS with real equipment
- [ ] 💻 Use the proxy settings of the operating system, and proxies with Kerberos or NTLM

## 4. Terminal and keyboard

- [ ] 👤 Check per-session terminal preference overrides, inheritance reset and SSH key selection in the packaged app with keyboard navigation and a screen reader
- [ ] 💻 VT320, ANSI, SCO ANSI, TVI and Wyse
- [ ] 💻 National replacement sets, and ISO 2022
- [ ] 💻 Characters of double width and height, and text from right to left
- [ ] 💻 Keys that start another program
- [ ] 💻 A picture of the keyboard for choosing keys, keymap files, and other Xterm keyboards
- [ ] 💻 Copy a column with its colours

## 5. Windows, tabs and appearance

- [x] 💻 Mark equipment as production, with a frame and a warning when the prompt shows another name
- [ ] 👤 Try the mark for production with real equipment, with a screen reader, and on Windows
- [ ] 💻 Tab groups
- [ ] 👤 Drag a terminal out of the window with a real mouse, on macOS, Windows and several screens. The drag itself was only simulated
- [ ] 👤 Drag and snap on a real Windows computer, on macOS 13 and with a screen reader
- [ ] 💻 Panels that can be docked anywhere, and a toolbar and menus you can change
- [ ] 👤 See the number on the icon in the Dock with your own eyes, and the flashing button on the taskbar on Windows and Linux
- [ ] 👤 Messages with text in the notification centre. macOS refuses them from a program without a signature from Apple, and Windows needs another library
- [ ] 💻 Use less memory: a tab uses about 13 MB, and 100 tabs about 1.5 GB
- [ ] 💻 Measure a cold start

## 6. Files

- [ ] 💻 Drag files out of the file panel
- [ ] 💻 Compare local and remote files
- [x] 💻 Resume an interrupted SFTP download after a restart, also after a forced stop; SCP, uploads and transfers through the terminal still start over
- [ ] 💻 FTP, FTPS, WebDAV and S3

## 7. Automation and passwords

- [ ] 💻 Command line tools for transfer, shell and keys
- [ ] 💻 Pick from a list in HashiCorp Vault
- [ ] 💻 More password managers, and a documented way to add one
- [ ] 💻 Windows Hello and Touch ID for the lock
- [ ] 💻 Add keys to the agent when GeekTerm starts
- [ ] 💻 Extensions, with limits on what they may do
- [ ] 💻 AI help that is off by default, asks before anything is sent, and never runs a command by itself

## 8. Installation and operation

- [ ] 💻 Linux: build and start the desktop program, try it, and make packages. The core is tested there for each change, and the code of the window is only checked with `go vet`
- [ ] 👤 Try the `.msi` packages through Group Policy
- [ ] 💻 Use a new version that is ready when GeekTerm quits
- [ ] 💻 Take `frontend/node_modules` out of the repository
- [ ] 💻 Make the Go module path the same as the address of the repository
- [ ] 👤 Put up the receiver of bug reports, so that nobody needs an account to report ([guide](docs/BUG-REPORTS.md))

## 9. Rarely needed

- [ ] 💻 X11 forwarding
- [ ] 💻 RDP, TN3270, TAPI modems and named pipes to virtual machines
- [ ] 💻 Printing
- [ ] 💻 FIPS mode
- [ ] 💻 Transparent windows

## Decided against for now

- SSH1 and DSA keys, because they are broken. They can only come back as a choice for each session.
- VBScript, JScript, PerlScript and COM. Scripts are written in Starlark, which looks like Python and cannot open files, start programs or use the network. They can only save text in GeekTerm's own folder.
- A password for the configuration file. Passwords are not in it.
