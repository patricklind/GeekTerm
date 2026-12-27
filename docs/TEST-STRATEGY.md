# Test strategy

`make test` runs `go vet`, the Go tests with the race detector, type checking and the frontend unit tests. `make bench` measures search.

| Level | What it covers | Real or simulated |
|---|---|---|
| Unit | Inheritance, validation, search, references, paste rules | – |
| Integration | Login methods, host keys, jump hosts, forwards, timeouts, 200 sessions, flow control | Simulated SSH server (`internal/testssh`) |
| Integration | Key login, commands, exit status | Real OpenSSH `sshd` on the same Mac; skipped where it is missing |
| Integration | Proxies with and without login, refusals, silence, cancelling; a proxy command | Simulated proxies in the tests |
| Integration | Serial line settings, data, unplugging (break is not covered) | A pseudo-terminal on macOS and Linux; no serial hardware |
| Dependencies | Known vulnerabilities (`make scan`) | govulncheck and `npm audit`, in every build and weekly |
| 1Password | Listing, resolving, errors | Simulated `op` script, never a real account |
| Manual | Connect, host key prompt, split, reconnect, large output, dialogs, 100,000 sessions, closing and quitting with live terminals, menus without a window, Telnet to a simulated switch, highlighting, a saved command | The application on macOS arm64, 2026-12-26 |
| Interface | Focus, questions in background tabs, search, selection, paste, find, credential dialog, command line, saved commands, highlighting, Telnet settings | The real page in a browser with a simulated core, about 65 checks run by hand, not part of `make test` |
| Windows | Vet, tests, start, install and uninstall | GitHub Actions (`.github/workflows/build.yml`). Passed on 2026-12-26: tests and start on x64 and ARM64, installer on x64 |

Not tested: network equipment from any vendor, serial hardware, the Windows program beyond starting it, Intel Macs, Linux desktop, screen readers. The Telnet decoder was fuzzed for 15 seconds and the proxy answers for 20; the fuzz target for forward parsing has only run its seed inputs. There are no automated tests of the interface.

A bug fix comes with a test that fails without the fix where that is practical.
