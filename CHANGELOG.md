Warning: truncated output (original token count: 7181)
Total output lines: 219

# Changelog

## 0.11.1

### Fixes
- Validate certificate host names and validity during custom TLS trust checks, and reject unsafe integer and port conversions.
- Tighten Quick Connect host parsing and bound PuTTY Argon2 parameters before key derivation.
- Keep legacy PPK v2 reading support; its file format requires SHA-1.

### Known limitations
- The v0.11.0 GitHub release was published without installer assets. This release provides the complete installer and update downloads.
- Some static CodeQL findings remain for custom TLS verification and format-required PPK v2 SHA-1; they require documented review.

## 0.11.0

- Live CLI pattern recognition now applies backspace to complete UTF-8 characters, preserving corrected terminal text for signature matching.
- Network tools > Diagnose includes a local, searchable catalogue of 500 context-specific network fault scenarios. It ranks text matches with visible reasons, treats severity as advisory, and keeps commands as references that are never run. The catalogue contains original GeekTerm guidance with links to public vendor CLI references; see [its provenance and license](data/noc/README.md).
- Network tools > Diagnose can explicitly enable per-terminal CLI pattern recognition. It inspects only incoming completed lines, checks 109 licensed parser signatures against both their message tag and documented message shape, and recognizes specific generic interface-state and non-zero counter patterns. It redacts the displayed excerpt, offers source-linked read-only checks for sourced parser matches, and marks generic matches as vendor and release unverified. It is off by default, keeps at most one incomplete 4 KiB line for 30 seconds, sends no commands, and clears findings when disabled or the panel closes.
- Interrupted SFTP downloads can resume after a normal quit and restart, on the same verified server identity. Resume metadata stays in the local database; uploads and SCP transfers do not resume after restart.
- Offline network diagnosis recognizes common Cisco-like, Junos physical-link and Linux `ip link` interface states, along with explicit RX/TX error and drop counters. It runs only on captured local text, caps analyzed input at 256 Ki characters, and does not issue commands.
- The Windows update test now builds a genuine PE for each advertised architecture and checks its machine type before signing the test release; the ARM64 update binary is cross-built but is not run by the x64 hosted test.
- Starlark scripts can no longer define recursive functions, and GeekTerm no longer raises the Go process stack ceiling to 2 GB. Scripts still do not have a hard per-run memory cap.
- Script `find()` calls now stop with an error before returning more than 10,000 matches or 100,000 match and capture values.
- Windows Credential Manager rejects credential values over 2,560 bytes with a clear message before calling the operating system. Other operating systems keep their own keychain limits.
- The subnet tool can allocate variable-length IPv4 and IPv6 subnets from requested host counts. IPv4 allocations account for network and broadcast addresses, including `/31` links and `/32` host routes.
- Configuration sending can import a validated PEM X.509 certificate with Cisco IOS / IOS XE `crypto pki import`, after an explicit risk acknowledgement. Fingerprint-based certificate authentication remains manual.

## 0.10.0

- GeekTerm can update itself on Windows also when it is installed for all users, with the installer or with an `.msi` file. It fetches the same kind of installer, checks that GeekTerm has signed it, closes, and Windows asks for an administrator. If you say no, the version that you have opens again. This works from 0.10.0 on, so 0.10.0 itself must be installed by hand on those computers.

## 0.9.0

- The settings are easier to find your way in: clearer groups, a picture for each page, and updates on a page of their own. A setting that you have changed has a small arrow that puts the standard value back. The window opens on the page where you left it.
- The settings suit the computer you use. They name the things of macOS, Windows or Linux, such as Finder or File Explorer, and offer only the fonts that are installed.
- Choose the shell of local terminals under Settings > Terminal: on Windows PowerShell 7, Windows PowerShell, Command Prompt, WSL or Git Bash, and on macOS and Linux those that are installed.
- Open the folders with logs and data in the file manager, straight from the settings.
- On a Mac, Settings and Check for Updates are in the GeekTerm menu, as in other programs.
- The subnet calculator has a button, a list of masks, and a list of the ways a network can be divided. It no longer shows an error while you are still writing.
- Settings > Updates tells when a copy cannot update itself, and why. On Windows that is one that is installed for all users or with an `.msi` file.
- After an update on Windows the old program is removed from the folder, and the list of installed programs shows the right version.
- Now and then a local terminal could not be opened on a Mac. GeekTerm now tries again.

## 0.8.1

- An upload that lost its connection and is given up leaves no half file on the server. It is removed when you clear the transfer or quit GeekTerm, and if there is no connection then, the next time you open the file panel in the same session. GeekTerm first compares the file with yours, and leaves it if it is not the part that was sent.

## 0.8.0

- Several files at a time with SCP, for equipment without SFTP. Write the names of the files to fetch, one on each line, or choose several to send to a folder such as `flash:`. They go one after the other, each has its own line in the list, and one that fails does not stop the others.
- Transfers that wait for each other now run in the order they were started, also with SFTP. Until now the order was left to chance.

## 0.7.0

- Consoles from GNS3, EVE-NG and Cisco Modeling Labs as sessions, under File > Get Equipment from Servers and Labs. GeekTerm shows the nodes of your labs, saves those you tick in a folder for each lab, and finds the new port when you fetch again. It changes nothing in the lab. GNS3 was tried with real servers of version 2.2 and 3.0; EVE-NG and Cisco Modeling Labs only with imitated ones, so please report what does not work.
- The consoles of GNS3 and EVE-NG use Telnet, which has no encryption. GeekTerm asks before it saves them. The same goes for a lab server that has no https.

## 0.6.0

- See who an IP address, an AS number or a MAC address belongs to, under Terminal > Network Tools > Owner. Public addresses are looked up at the internet registry that has them, when you press the button. Private and other special addresses are explained without asking anybody.
- For MAC addresses GeekTerm shows the maker, from the public list of IEEE. The list is fetched when you ask for it, and the lookup then stays on this computer. Addresses that routers share, such as VRRP and HSRP, and random ones are recognised without it.
- The icon of GeekTerm shows when something happened while you worked in another program: a connection that ended or waits for you, or a script, transfer or scheduled reading that is done. On a Mac the icon gets a number, on Windows and Linux the button on the taskbar flashes. What happened is not written there. It can be turned off under Settings > Terminal.
- Messages in GeekTerm wait for you, instead of disappearing while you are in another program.
- Quick Connect understands a pasted command such as `ssh -p 2222 admin@switch`. Before, it became a part of the user name.

## 0.5.0

- First steps when GeekTerm is new: where the data is, encryption, several computers, language and colours, and a way to your first session. All of it can be skipped, and Help > First Steps shows it again.
- Choose the folder for your data, under File > Data on This Computer. Everything is copied and compared before the new place is used, and the old files stay until you delete them. Folders of a cloud program and network drives are refused, as they damage a database.
- Encrypt your data with a password. GeekTerm opens as before; the password is for a new computer, a copy or a lost keychain. Keep it safe: without it and the keychain nobody can open the data.
- The same sessions on several computers, through your own iCloud Drive, OneDrive, Google Drive or another shared folder. What is put there is encrypted with a password that you choose. Passwords in the keychain, host keys and permissions for weak encryption stay on each computer. File > Synchronise with Other Computers ([guide](docs/YOUR-DATA.md)).
- Report a bug from GeekTerm: Help > Report a Bug. You see what is sent, and are warned about addresses and passwords. It opens GitHub with the report filled in. Sending without an account is built, and comes when its receiver runs.
- Import sessions from another terminal program that exports its settings as XML, or that keeps each session in an `.ini` file. Folders, addresses, ports, user names, descriptions, serial lines, key files and jump hosts come along. Passwords do not. File > Import Sessions now asks where the sessions are.
- Move a terminal or a whole tab to another window, or to one of its own, without losing the connection. Drag it out of the window, right-click its tab, or use Terminal > Move and Arrange > Window of Its Own. What is on the screen, the history and a running program come along.
- The title of a window says what it shows, also in the menu for choosing a window.
- Quick Connect offers your saved sessions while you type, and those used last before you do. Choose one with the arrow keys.
- A fixed number of columns for a session or a folder, such as 80 or 132. If the pane is narrower, it scrolls sideways and follows the cursor. Equipment that asks to may switch between 80 and 132 by itself.
- A file that is replaced over SFTP keeps its old content until all of the new one has arrive…2181 tokens truncated…exported.
- Files through the terminal itself: Zmodem, Ymodem, Xmodem-1K and Xmodem in both directions, and a file as text or as it is. For equipment on a serial line, and servers that SFTP cannot reach. When `sz` or `rz` is started on a server, GeekTerm notices it and asks.
- A TFTP server for firmware and configurations, under Terminal. It is off until you start it, shares one folder, answers only the networks you write, and stops by itself after an hour without use.
- Login works when the SSH agent holds many keys. Servers hang up after a few, before the password; GeekTerm now tries again without them and says so.
- Colours for one session or a folder, so that it is easy to see which equipment you are on.
- Folders for saved commands. Commands in the same folder share one button.
- Saved configurations of network equipment, in a panel next to the terminal: read them from one terminal or all, keep a version each time something has changed, see what differs between two, and search the newest of every device. They are encrypted, with the key in the system's keychain. See [docs/CONFIGURATIONS.md](docs/CONFIGURATIONS.md).
- Record a script: do the work once in the terminal, and get a script that does the same. Passwords that the equipment does not show are not recorded.
- A new settings window: eight pages, a search, a preview of colours and sizes before you save, and a way back to the standard values. New settings for colours in the terminal (nine schemes), size of everything, line height, spacing, cursor, bold, contrast, bell, mouse, scrolling, links, questions before pasting and closing, reconnecting, how long passwords are kept, the log folder, and values that every session starts from.
- Easier to use: a new session can be saved and connected in one step, a credential profile can be made from there, and a page with settings of its own has a dot. A closed terminal has buttons to connect or edit the session. An empty window offers recent sessions, or to import. Files, scratchpad and scripts share one panel whose width can be changed.
- Messages about a connection that fails say what to look at, for example that the port may be wrong or the name is not in DNS.
- Changes in a dialog are not thrown away without a question, and neither are credential profiles and host keys.
- Tabs have a menu, and a button lists all open terminals. Several messages can be seen at once, and errors stay until they are closed.
- For keyboard and screen reader: lines between panels can be moved with the arrow keys, Cmd+F6 or Ctrl+F6 goes to the next area, several sessions can be chosen with Shift and the arrows, and connections that open and close are read aloud. States are told apart by shape as well as colour.
- Scripts, in a panel next to the terminal: send commands, wait for answers, turn pages, pick out what matters and save it, in one terminal or all of them. They look like Python, cannot reach files, programs or the network, and never see a password. Typing in the terminal stops them. See [docs/SCRIPTING.md](docs/SCRIPTING.md).
- Layouts, under View: save the tabs and panes of a window under a name, and open them again together, connected or waiting for Enter. Nothing that was typed is kept or repeated.
- A list of the open terminals, under View, with a filter and a choice of several to connect, disconnect or close at once.
- Keys, under Terminal: make a key send a text or choose something in the menu.
- A scratchpad next to the terminal. The selected text or the current line can be pasted in the terminal, with the usual question about several lines. It is stored unprotected, so it is not for passwords.
- A command palette: find anything in the menus, saved commands, open terminals and sessions by typing. Cmd+Shift+P, or Ctrl+Shift+A on Windows and Linux.
- Saved commands with variables: `{{vlan}}` asks for a value each time, and `{{session}}` and `{{host}}` are filled in for each terminal.
- A key with several lines of text stops at a question for a password, so the next line is not sent as the password.
- Copy with colours, and highlight a selected text, from the right-click menu.
- Disconnect without closing the terminal.
- SSH keys, under File > SSH Keys: make a key, save a copy with another passphrase, convert a PuTTY key (.ppk), add a key to the SSH agent, and put the public key on the server a terminal is connected to. Files are never replaced.
- PuTTY keys can be used directly in a credential profile.
- Login with OpenSSH certificates, beside the key or at a path of their own, also when the key is in an agent. An expired one is reported and not used.
- A typed password or passphrase can be remembered until GeekTerm quits. It is kept in memory only, and forgotten if the server refuses it.
- Passwords, user names and one-time codes from Bitwarden, KeePassXC and HashiCorp Vault, through their own command line programs. If Bitwarden or a KeePassXC database is locked, GeekTerm asks once for all terminals, and locks again after 15 minutes without use, from the File menu, or when it quits.
- Automatic login: wait for a text and answer it with a user name, a password, a one-time code or your own text. Works over SSH, Telnet, raw TCP and serial lines. Passwords come from a credential profile when they are asked for, and are never written in the step.
- SCP for equipment without SFTP: one file by its name, in both directions.
- Open sessions and addresses from the command line, also in a running GeekTerm. See `GeekTerm --help`.
- Files over SFTP in a panel next to the terminal: look around, download, upload, new folder, rename, permissions and delete, with progress and cancel. Files and folders can be dropped on the panel. It uses the connection that is already open, so there is no second login.
- Logs: your own file names with fields such as `{name}` and `{date}`, a new file every day, text before each line and at the start and end, and start, stop and pause from the menu. Logs are also finished properly when the application quits.
- Slow pastes for equipment that loses characters: a pause after each line or character, or wait for the prompt. Esc or Ctrl+C stops one.
- Anti-idle: text sent when nothing has been typed for a while.
- A command instead of a shell on an SSH server.
- Change several sessions at once, and connect to all sessions in a folder.
- Paste with the right or middle mouse button, and Option as Meta on macOS, if you turn it on.
- Import from OpenSSH, from a table (CSV) and from GeekTerm's own files, with a preview that lists what does not come along. Imported sessions get a folder of their own, and never bring along permissions such as old algorithms, unencrypted connections, port forwards or programs to run.
- Export of all sessions or a folder, without passwords, references or proxy commands.
- Tabs, panes and windows come back at the next start, waiting for Enter, or connected if you choose that. Nothing that was typed is kept or repeated.
- A connection that is lost because of the network is made again by itself, with longer and longer pauses. A refused login is never repeated.
- Sessions with the same name that start at the same moment each get their own log.
- Connections through a proxy: SOCKS5, SOCKS4, HTTP and HTTPS, set on a folder or a session, with a login from a credential profile or asked for when the proxy wants one.
- A proxy command for a single session. It runs without a shell and is never inherited.
- Serial console with speed, data bits, parity, stop bits and break.
- The packages carry the licences of the libraries they contain.
- Known vulnerabilities are looked for in every build and once a week, and a release has a list of its components (SBOM, CycloneDX).

## 0.1.0

First working version: SSH2, local shell, session manager, credential profiles (1Password, keychain, agent, key file), host key verification, jump hosts, port forwarding, tabs, split panes, session logs, Danish and English.

Also:

- Telnet (terminal type, window size, break) and raw TCP, directly or through jump hosts. Both are off until allowed for each session.
- Highlighting of words, addresses and interfaces with your own regular expressions.
- A command line with history that sends to one terminal, a tab or all, and saved commands as buttons.

Security review:

- A revoked host key wins over a trusted one, and patterns are never written to the list of known hosts.
- A user name stored by reference is fetched only after the host key is accepted.
- RSA signatures with SHA-1 are never used.
- Database backups are readable by the owner only, and cannot replace the live database.
- Replaced and deleted keychain passwords are removed from the keychain.
- Questions from a terminal in the background wait until you open it.
- Hidden characters in pasted text are shown before you confirm.

- Cancelling and time limits also work when a jump host has stopped answering.
- A device that stops reading no longer blocks its own output.
- Highlighting rules run apart from the window, so a slow one is stopped instead of freezing it.
- Nothing is sent to several terminals while one of them asks for a password.

Found and fixed while trying the application:

- Closing a window or quitting with live terminals asks first.
- A menu choice while another application was in front opened a new window instead of acting on the one that was there.
- Closing a terminal ends its shell and closes its forwarded connections.
- Login has a time limit, and an unresponsive server is noticed.

- An exit status that arrived after the end of output was reported as "connection lost".
- The disconnect message was written over earlier output.
- The first field of a dialog did not get keyboard focus.
- 1Password's "no accounts configured" error now says which setting to turn on.
- The application in the disk image carries a signature that passes a strict check.
- The bundle is signed outside the project folder, because Finder metadata made `codesign` refuse it.
