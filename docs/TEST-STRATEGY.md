# Test strategy

`make test` runs `go vet`, the Go tests with the race detector, type checking and the frontend unit tests. `make bench` measures search, and 10, 25, 50 and 100 SSH sessions at once.

| Level | What it covers | Real or simulated |
|---|---|---|
| Unit | Inheritance, validation, search, references, paste rules | – |
| Integration | Login methods, host keys, jump hosts, forwards, timeouts, 200 sessions, flow control | Simulated SSH server (`internal/testssh`) |
| Integration | Key login, commands, exit status | Real OpenSSH `sshd` on the same Mac; skipped where it is missing |
| Integration | SSH keys: made here and read by OpenSSH's `ssh-keygen`, and the other way; certificates, expired and separate; an agent; putting a key on a server; remembered passwords | The real `ssh-keygen`; an agent and a server from the tests |
| Unit | PuTTY keys, versions 2 and 3, damaged and hostile files | Files written by the tests after PuTTY's documentation; none from PuTTY itself |
| Integration | Proxies with and without login, refusals, silence, cancelling; a proxy command | Simulated proxies in the tests |
| Integration | SFTP: listing, changes, transfers both ways, hostile names, cancelling, a silent server, a lost connection | Simulated server, and OpenSSH's own `sftp-server` where it exists |
| Integration | SCP: both ways, hostile names and paths, a full disk, a silent server, cancelling | A simulated switch, and the real `scp` where it exists |
| Integration | Automatic login: order, prompts in pieces, banners, asking, typing, a late password, a refused one | Simulated equipment over raw TCP |
| Integration | Serial line settings, data, unplugging (break is not covered) | A pseudo-terminal on macOS and Linux; no serial hardware |
| Integration | Import from OpenSSH, CSV and JSON, hostile files, export and back, layouts per window, which failures may be repeated | Files made by the tests; the OpenSSH import was compared with `ssh -G` in a review |
| Dependencies | Known vulnerabilities (`make scan`) | govulncheck and `npm audit`, in every build and weekly |
| 1Password | Listing, resolving, errors | Simulated `op` script, never a real account |
| Bitwarden, KeePassXC, Vault | Unlocking, wrong password, several terminals at once, locking by itself, another program that locks, no secrets in arguments, hostile references | Simulated scripts that follow the documentation of the CLIs. Skipped on Windows, where only the building and the path rules are checked |
| Manual | Connect, host key prompt, split, reconnect, large output, dialogs, 100,000 sessions, closing and quitting with live terminals, menus without a window, Telnet to a simulated switch, highlighting, a saved command | The application on macOS arm64, 2026-12-26 |
| Interface | Focus, questions in background tabs, search, selection, paste, find, credential dialog, command line, saved commands, highlighting, Telnet settings, restored tabs, reconnection and Esc, the import preview | The real page in a browser with a simulated core, about 65 checks run by hand, not part of `make test` |
| Manual | File panel: one download compared byte for byte, one upload, the system dialogs, quitting with live sessions | The application on macOS arm64 with a simulated server, 2026-12-27 |
| Manual | Opening from the command line at start and in a running program, two login steps, an SCP download of 40 MB compared byte for byte | The application on macOS arm64 with a simulated server, 2026-12-27 |
| Manual | SSH keys: a key put on a server and in an agent, then a login with it. Saving a new key was followed only to the system's dialog, and remembered passwords were tried only in the tests | The application on macOS arm64 with a simulated server and `ssh-agent`, 2026-12-27 |
| Manual | A layout saved and opened connected, the list of open terminals used to connect two, a scratchpad line pasted without being run | The application on macOS arm64 with local terminals, 2026-12-27 |
| Interface | Keys that send text and choose from the menu, copying with colours, highlighting a selection, closing several terminals at once | The real page in a browser with a simulated core only; not tried in the packaged application |
| Windows | Vet, tests, start, install and uninstall | GitHub Actions (`.github/workflows/build.yml`). Passed on 2026-12-26: tests and start on x64 and ARM64, installer on x64 |

Not tested: network equipment from any vendor, serial hardware, the Windows program beyond starting it, Intel Macs, Linux desktop, screen readers. The Telnet decoder was fuzzed for 15 seconds, the proxy answers and the OpenSSH import for 20; the fuzz target for forward parsing has only run its seed inputs. There are no automated tests of the interface.

A bug fix comes with a test that fails without the fix where that is practical.
