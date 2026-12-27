# Changelog

## Unreleased

- Layouts, under View: save the tabs and panes of a window under a name, and open them again together, connected or waiting for Enter. Nothing that was typed is kept or repeated.
- A list of the open terminals, under View, with a filter and a choice of several to connect, disconnect or close at once.
- Keys, under Terminal: make a key send a text or choose something in the menu.
- A scratchpad next to the terminal. The selected text or the current line can be pasted in the terminal, with the usual question about several lines. It is stored unprotected, so it is not for passwords.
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
