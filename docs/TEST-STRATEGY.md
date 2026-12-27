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
| Integration | Scripts: paging, prompts that change, passwords, a text refused at a password, typing, stopping, a lost connection, mistakes with line numbers | A simulated switch over raw TCP; no network device |
| Integration | Serial line settings, data, unplugging (break is not covered) | A pseudo-terminal on macOS and Linux; no serial hardware |
| Integration | Import from OpenSSH, CSV and JSON, hostile files, export and back, layouts per window, which failures may be repeated | Files made by the tests; the OpenSSH import was compared with `ssh -G` in a review |
| Dependencies | Known vulnerabilities (`make scan`) | govulncheck and `npm audit`, in every build and weekly |
| 1Password | Listing, resolving, errors | Simulated `op` script, never a real account |
| Bitwarden, KeePassXC, Vault | Unlocking, wrong password, several terminals at once, locking by itself, another program that locks, no secrets in arguments, hostile references | Simulated scripts that follow the documentation of the CLIs. Skipped on Windows, where only the building and the path rules are checked |
| Real window | The lock and own colours: chosen, locked, typing refused, opened, locked at the next start, a wrong password, `--forget-lock` | The application on macOS arm64, driven from inside, 2026-12-27. Not on Windows |
| Manual | Connect, host key prompt, split, reconnect, large output, dialogs, 100,000 sessions, closing and quitting with live terminals, menus without a window, Telnet to a simulated switch, highlighting, a saved command | The application on macOS arm64, 2026-12-26 |
| Interface | Focus, questions in background tabs, search, selection, paste, find, credential dialog, command line, saved commands, highlighting, Telnet settings, restored tabs, reconnection and Esc, the import preview | The real page in a browser with a simulated core, about 65 checks run by hand, not part of `make test` |
| Manual | File panel: one download compared byte for byte, one upload, the system dialogs, quitting with live sessions | The application on macOS arm64 with a simulated server, 2026-12-27 |
| Manual | Opening from the command line at start and in a running program, two login steps, an SCP download of 40 MB compared byte for byte | The application on macOS arm64 with a simulated server, 2026-12-27 |
| Manual | SSH keys: a key put on a server and in an agent, then a login with it. Saving a new key was followed only to the system's dialog, and remembered passwords were tried only in the tests | The application on macOS arm64 with a simulated server and `ssh-agent`, 2026-12-27 |
| Manual | A layout saved and opened connected, the list of open terminals used to connect two, a scratchpad line pasted without being run | The application on macOS arm64 with local terminals, 2026-12-27 |
| Interface | Keys that send text and choose from the menu, copying with colours, highlighting a selection, closing several terminals at once | The real page in a browser with a simulated core only; not tried in the packaged application |
| Interface | Command palette: actions, saved commands, sessions, keyboard; variables in a saved command | The real page in a browser with a simulated core, 2026-12-27; not tried in the packaged application |
| Interface | Scripts: saving, a mistake, one and all terminals, questions, stopping, output, unsaved text; a mapped key at a password; disconnecting a terminal that waits to connect again | The real page in a browser with a simulated core, 2026-12-27 |
| Integration | Scripts on other kinds of equipment: prompts in brackets, a new name, a log after the prompt, twelve page questions, output that is too long, one password for one question, hostile codes | Simulated equipment over raw TCP; no real devices |
| Interface | Settings (search, preview, cancel, only what changed is saved), saving and connecting, throwing away changes, closed terminals, one side panel, next area, dividers by keyboard, the smallest window | The real page in a browser with a simulated core, 2026-12-27. No screen reader has been tried |
| Manual | Settings, a colour scheme, the command palette and a script | The application on macOS arm64 with a local terminal, 2026-12-27 |
| Integration | Saved configurations: recognising equipment, refused, cut off and empty answers, versions, encryption, a lost key, comparison of 3000 random texts, a whole reading with paging | Simulated answers and a simulated switch over raw TCP; no real devices |
| Integration | Scheduled reading: times over days, missed and late ones, lock, stop, a run that was interrupted, unknown and changed keys, missing logins | A clock and servers in the tests; unattended connections also against OpenSSH and Dropbear in `make lab` |
| Integration | SSH key per session: which keys the server gets to see, a missing key, a key beside a profile, inheritance, import | Go tests with a simulated server and an agent; in `make lab` against OpenSSH, with nine keys in the agent. 1Password's own agent has not been tried |
| Integration | New attempts at a scheduled reading: equipment that wakes up, a refused login, stop, lock, and the next time taking over | Simulated switches |
| Integration | NetBox: several pages, filter, both kinds of token, unknown and changed certificates, redirects, answers that never end or are too large; what is new, changed, gone and left out | A simulated server, and `LAB_NETBOX=… LAB_NETBOX_TOKEN=… go test -run LabNetBox ./internal/inventory`, passed on 2026-12-27 against NetBox 4.7.8 in a container with 601 devices |
| Manual | Equipment from NetBox, by a script that works the interface inside the real app on macOS, against NetBox 4.7.8 in a container: 240 devices saved, and all of them known the next time | A small program added the token, so the keychain was not used; not on Windows |
| Integration | Import of host keys: new, changed, revoked, scrambled and damaged lines; named proxies: in use, missing, exported and imported | Go tests, and fuzzing of the import (87,000 inputs) |
| Manual | Named proxy and a schedule that starts by itself, by a script that works the interface inside the real app on macOS, against a simulated switch: read by hand and by the clock, and a missing proxy fails | Not on Windows |
| Integration | Xmodem to a receiver that leaves without its last answer | Simulated receiver, and `rz` in `make lab`, where it happens in most runs under load |
| Integration | Recording a script: completion, several lines at once, passwords, questions, keys, text that is not shown | A simulated switch |
| Manual | Saved configurations and a recording, by a script that works the interface inside the real app on macOS, against a simulated switch: first, same, changed, differences, search, and nothing readable in the database | Not on Windows or Linux; no real equipment |
| Manual | A script written, run and saved to a file | The application on macOS arm64 with a local terminal, 2026-12-27 |
| Integration | Xmodem, Ymodem and Zmodem: every one both ways, noise, lost data, a slow line behind a large buffer, a boot loader that starts at once, a file that is not wanted, an end that stops reading, a sender that floods, cancelling, a silent end, hostile names, a request to run a command, a transfer over Telnet and in a real terminal of the core | The two ends are both GeekTerm's own; no serial hardware, no equipment |
| Integration | Kermit: both ways, long and short packets, all three checks, seven bits with mark and even parity, lost, damaged and repeated packets, an old receiver, prefixes that collide, a file cut short, a sender that never ends a packet, and that a shell never gets a line end after a piece of the file | Simulated ends, and fuzzing of the receiver (1.8 million inputs) |
| Integration | Sessions at the start: order, once for each run, several windows, a deleted session, a damaged list; the language from the system's list | Go tests |
| Manual | A session that opens and connects at the start, and Danish from the system, by a script that works the interface inside the real app on macOS, started twice | The other system languages by tests only; not on Windows |
| Integration | TFTP server: both directions, block sizes, text mode, lost and repeated packets, networks, hostile names, links, long pauses, equipment that starts over, the address that answers, too many transfers | Simulated clients, and the `tftp` program in macOS |
| Interface | Files through the terminal, the TFTP window, colours per session, command folders | The real page in a browser with a simulated core, 2026-12-27 |
| Manual | The TFTP server on port 69 as an ordinary user: 3 MB fetched with macOS' `tftp` and compared, saving refused; the question when Zmodem starts | The application on macOS arm64, 2026-12-27. A Zmodem transfer from start to end was not tried there |
| Windows | Vet, tests, start, install and uninstall | GitHub Actions (`.github/workflows/build.yml`). Passed on 2026-12-26: tests and start on x64 and ARM64, installer on x64 |
| Containers | `make lab`: C-Kermit and G-Kermit both ways, stopping and a receiver that is killed; `sz` and `rz` with all four methods both ways, several files, stopping, a receiver that is killed; login, SFTP and SCP with OpenSSH and Dropbear; SFTP both ways that goes on after the server's process was killed; a server behind a jump host; an sshd with old algorithms only; telnetd; TFTP with `curl`, `atftp` and `tftp-hpa` on two networks | Real programs of others on Debian, in local containers from `test/lab`; run by hand, not in CI, 2026-12-27 |
| Integration | Transfers that go on: twice in a row, in another terminal, a file that was changed at either end, names taken in between, two files that differ only at the start, cancelling, clearing and quitting | Simulated server |
| Unit | The lock: wrong passwords and waiting, a start, a damaged setting, a time without use, a clock set back, typing while locked | The core and the terminal engine |
| Unit | Colour files of five kinds, incomplete and hostile ones, and random input | Files written by the tests; none from the programs themselves |

Not tested: network equipment from any vendor, serial hardware, the Windows program beyond starting it, Intel Macs, Linux desktop, screen readers. The Telnet decoder was fuzzed for 15 seconds, the proxy answers and the OpenSSH import for 20; the fuzz target for forward parsing has only run its seed inputs. There are no automated tests of the interface.

A bug fix comes with a test that fails without the fix where that is practical.
