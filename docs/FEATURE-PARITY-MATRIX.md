# Feature parity with SecureCRT 9.7.4

Based on VanDyke's public pages (features, key features, what's new, history), read in December 2026. Those pages do not describe the changes in 9.5 and 9.6. SecureCRT itself has not been run for comparison, so "Done" means that GeekTerm has the function, not that the two behave identically.

**Done** = implemented and checked by a test or in the running application. **Partly** = the note says what is missing. **No** = not started.

| Area | Function | Status | Note | Phase |
|---|---|---|---|---|
| Protocols | SSH2 | Done | Tested against OpenSSH, not against network devices | 1 |
| | Local shell | Partly | macOS checked; Linux untested; Windows missing | 1–2 |
| | Telnet, serial, raw TCP | No | | 2 |
| | SSH1 | No | Broken protocol; decision pending | 7 |
| | TN3270, RDP, TAPI, Telnet/SSL | No | | 7 |
| SSH login | Password, public key, keyboard-interactive | Done | | 1 |
| | RSA, ECDSA, Ed25519 keys | Partly | Ed25519 checked with OpenSSH | 1 |
| | SSH agent and agent forwarding | Partly | No Windows agent; forwarding has no own test | 1–3 |
| | OpenSSH certificates, PPK, X.509, smart cards, FIDO2 | No | | 3, 7 |
| | GSSAPI/Kerberos | No | | 7 |
| SSH | Host key verification | Done | | 1 |
| | Local and dynamic forwarding | Done | | 1 |
| | Remote forwarding | Partly | Only its parsing is tested | 1 |
| | Jump hosts | Done | Up to 8, with loop detection | 1 |
| | SOCKS/HTTP proxy, proxy command | No | | 2 |
| | X11 forwarding, compression, FIPS mode | No | | 7 |
| | Public Key Assistant | No | | 3 |
| Terminal | Xterm, VT100/VT220, 256 and true colour | Partly | Provided by xterm.js; no vttest run yet | 2 |
| | SCO ANSI, Wyse, TVI emulation, keymaps | No | | 2, 7 |
| | Scrollback | Done | Up to 1,000,000 lines per setting | 1 |
| | Find in terminal | Partly | Built, not yet tried in the running application | 1 |
| | Multi-line paste confirmation | Partly | Logic tested; dialog not yet tried | 1 |
| | Keyword highlighting | No | | 2 |
| | Send delay, anti-idle text | No | SSH keepalive exists | 2 |
| Logging | Session log to file | Partly | No substitutions, rotation or pause | 2 |
| Sessions | Nested folders, search, Quick Connect | Done | Tree and search tried with 100,000 sessions | 1 |
| | Inherited folder settings | Done | | 1 |
| | Edit several sessions at once | No | | 2 |
| | Import/export, SecureCRT import | No | | 6 |
| | Automatic sessions, session lock | No | | 2 |
| Credentials | Keychain | Partly | Not checked with the real keychain in the running application | 3 |
| | 1Password | Partly | Tested with a simulated CLI only | 3 |
| | Bitwarden, KeePassXC and others | No | | 3 |
| Interface | Tabs, split panes, several windows | Partly | Several windows not yet tried | 1 |
| | Layout restore, snapshots, tab groups | No | | 2 |
| | Button bar, Command Manager, command window | No | | 2 |
| Automation | Scripting, recorder | No | | 5 |
| Transfer | SFTP, X/Y/Zmodem, Kermit, TFTP | No | | 5 |

## Beyond SecureCRT (planned)

NetBox and LibreNMS inventory (read-only), vendor profiles, configuration comparison and optional AI that is off by default. None of it is started.
