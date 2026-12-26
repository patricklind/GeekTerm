# Test strategy

`make test` runs `go vet`, the Go tests with the race detector, type checking and the frontend unit tests. `make bench` measures search.

| Level | What it covers | Real or simulated |
|---|---|---|
| Unit | Inheritance, validation, search, references, paste rules | – |
| Integration | Login methods, host keys, jump hosts, forwards, timeouts, 200 sessions, flow control | Simulated SSH server (`internal/testssh`) |
| Integration | Key login, commands, exit status | Real OpenSSH `sshd` on the same Mac; skipped where it is missing |
| 1Password | Listing, resolving, errors | Simulated `op` script, never a real account |
| Manual | Connect, host key prompt, split, reconnect, large output, dialogs, 100,000 sessions, closing and quitting with live terminals, menus without a window | The application on macOS arm64, 2026-12-26 |
| Interface | Focus, questions in background tabs, search, selection, paste, find, credential dialog | The real page in a browser with a simulated core, 35 checks run by hand, not part of `make test` |
| Windows | Vet, tests, start, install and uninstall | GitHub Actions (`.github/workflows/build.yml`), not run yet |

Not tested: network equipment from any vendor, serial hardware, Windows, Intel Macs, Linux desktop, screen readers. The fuzz target for forward parsing has only run its seed inputs. There are no automated tests of the interface.

A bug fix comes with a test that fails without the fix where that is practical.
