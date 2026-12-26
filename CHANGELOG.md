# Changelog

## Unreleased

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
