# Implementation tracker

## Left in phase 1

- [x] Warn before closing a window or quitting with live sessions
- [ ] Restore layout after restart, without replaying commands
- [ ] Try in the real window: find, paste confirmation, copy, context menus (tried with a simulated core only), drag and drop, changed host key, 32 visible terminals
- [ ] Measure cold start
- [x] Test remote forwarding end to end
- [ ] Run the Windows build: local shell (ConPTY), SSH agent, installer
- [ ] Try on a real Intel Mac; build and try on Linux
- [x] Translate the core error messages
- [ ] Refuse keychain passwords that Windows cannot store (over 2,560 bytes) with a clear message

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
