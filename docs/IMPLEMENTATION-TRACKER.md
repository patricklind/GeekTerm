# Implementation tracker

## Left in phase 1

- [ ] Warn before closing a window with live sessions
- [ ] Restore layout after restart, without replaying commands
- [ ] Try in the application: find, paste confirmation, several windows, drag and drop, changed host key, 32 visible terminals
- [ ] Measure cold start
- [ ] Test remote forwarding end to end
- [ ] Windows local shell (ConPTY) and Windows SSH agent
- [ ] Build and try on Linux, Windows and Intel Macs
- [ ] Translate the remaining core error messages

## Next: phase 2

- [ ] Telnet and raw TCP, off until allowed for a session
- [ ] Serial, with real hardware
- [ ] SOCKS, HTTP and command proxies
- [ ] Keyword highlighting
- [ ] Log file names with substitutions, rotation, pause
- [ ] Button bar and command manager, with confirmation for risky commands
- [ ] vttest run

## Phase 3

- [x] 1Password references through `op`
- [x] System keychain
- [x] SSH agent selection
- [ ] Try 1Password with a real account
- [ ] Bitwarden, KeePassXC and others
