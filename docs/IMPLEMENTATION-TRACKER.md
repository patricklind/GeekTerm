# Implementation tracker

## Left in phase 1

- [x] Warn before closing a window or quitting with live sessions
- [x] Restore layout after restart, without replaying commands
- [ ] Try in the real window: find, paste confirmation, copy, context menus (tried with a simulated core only), drag and drop, changed host key, 32 visible terminals
- [ ] Measure cold start
- [x] Test remote forwarding end to end
- [ ] Try the Windows program by hand: local shell (ConPTY), SSH agent, dialogs
- [ ] Try on a real Intel Mac; build and try on Linux
- [x] Translate the core error messages
- [ ] Refuse keychain passwords that Windows cannot store (over 2,560 bytes) with a clear message

## Next: phase 2

- [x] Telnet and raw TCP, off until allowed for a session
- [x] Telnet over TLS
- [x] Serial
- [x] Flow control on serial lines, corrected with the rest after a review (5 findings)
- [ ] Try serial with real hardware
- [x] SOCKS, HTTP and command proxies
- [x] A list of named proxies
- [x] Keyword highlighting
- [x] Log file names with substitutions, rotation, pause
- [x] Paced paste, anti-idle, a command instead of a shell, editing several sessions
- [x] Button bar and command manager, with confirmation for risky commands
- [ ] vttest run
- [x] Files over SFTP (from phase 5)
- [ ] Try dropping files from Finder and Explorer on the file panel
- [x] SCP, automatic login, opening from the command line
- [ ] Try SCP and automatic login on real switches
- [ ] Try the command line on Windows
- [x] Resuming a transfer after a lost connection
- [ ] Resuming after a restart, replacing a file without a gap
- [x] Import from OpenSSH and CSV; export and import of sessions
- [x] Import from PuTTY and KiTTY, and into folders that are there
- [x] Session templates
- [x] Import, joined folders and templates corrected after a review (12 findings)
- [ ] Try the import from PuTTY on Windows
- [x] Automatic reconnection
- [ ] Lower the memory per tab
- [x] Named layouts, list of open terminals, scratchpad, keys, copy with colours, highlighting of a selection
- [x] Scripts: editor, send, wait, run with paging, passwords from the profile, files, several terminals
- [x] Command palette, and variables in saved commands
- [x] Settings window with search, preview, colour schemes and values for all sessions
- [x] Simpler interface after a review of usability, design and accessibility
- [x] Script engine corrected after a security review (21 findings)
- [x] Script recorder
- [x] Saved configurations: read, encrypted versions, comparison, search
- [x] Colours per session and folder, folders for saved commands
- [x] File transfers and TFTP corrected after a security review (11 findings) and a network review (17 findings)
- [x] Tests against other programs in local containers (`make lab`)
- [x] Own colour schemes, with import and export
- [x] Named proxies
- [x] Import and export of host keys
- [x] Configurations by the clock
- [x] Send a configuration, with a preview, a yes first and a comparison
- [x] Scheduled reading, host keys, proxies and Xmodem corrected after a review (9 findings)
- [x] Sessions that open at the start
- [x] Kermit
- [x] Language that follows the system
- [x] Kermit and sessions at the start corrected after a review (10 findings)
- [x] SSH key per session and folder
- [x] New attempts at a scheduled reading
- [x] Equipment from NetBox, tried against NetBox 4.7.8
- [x] Keys, new attempts and NetBox corrected after two reviews (17 findings)
- [x] Equipment from LibreNMS, tried against LibreNMS 26.12.2
- [x] Profiles for 13 kinds of equipment
- [x] Profiles, keys and LibreNMS corrected after two reviews (10 findings)
- [x] Network tools: ping, traceroute, port check, DNS lookup, subnet calculator
- [x] Port check and DNS lookup through the SSH connection of a terminal
- [x] Ping and traceroute on the server of a terminal
- [x] Character sets other than UTF-8
- [ ] Try the network tools by hand on Windows
- [x] Updates: choice, signed description, exchange and restart
- [x] Make the key that signs updates
- [x] `.pkg` and `.msi` for managed computers, and a release text that says what to download
- [x] Try an update between two real releases on macOS (0.3.0 to 0.4.0)
- [ ] Try an update between two real releases on Windows
- [ ] Try the equipment profiles with real equipment
- [x] Keys per session and folder, and keys that run a script
- [ ] Keys that start another program
- [x] Lock with a password
- [x] Lock, colours and resumed transfers corrected after a security review (15 findings)

## Phase 3

- [x] 1Password references through `op`
- [x] System keychain
- [x] SSH agent selection
- [x] SSH keys: make, convert, add to agent, put on a server
- [x] OpenSSH certificates
- [x] Remember a typed password in memory
- [ ] Try PuTTY keys made by PuTTY itself
- [ ] Try 1Password with a real account
- [x] Bitwarden, KeePassXC and HashiCorp Vault through their own CLIs, with a question to unlock and a lock that closes by itself
- [ ] Try Bitwarden, KeePassXC and Vault with real accounts and databases
- [ ] Other password managers
