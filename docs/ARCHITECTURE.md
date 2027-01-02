# Architecture

```
 React + xterm.js (OS web view, bundled files, strict CSP)
        |  service calls (JSON)      |  terminal streams (bytes)
        +----------- Wails v3, in process, no TCP port ----------+
 Go core: app -> sessions, credentials, terminal -> connection -> network / PTY
                  |                                  |
              database (SQLite)                 security (host keys)
```

| Package | Responsibility |
|---|---|
| `cmd/desktop` | Windows, native menus, asset security headers, single instance |
| `internal/app` | Services the interface may call |
| `internal/terminal` | One terminal per stream: flow control, prompts, logging |
| `internal/connection` | SSH, jump hosts, proxies, forwarding, agent, Telnet with and without TLS, raw TCP, serial, local shell |
| `internal/sshconfig` | Reads `~/.ssh/config`, for the import and for the keys at login. It runs nothing |
| `internal/sessions` | Folders, sessions, inheritance, search |
| `internal/keys` | SSH key files: reading OpenSSH and PuTTY formats, certificates, making and saving keys, putting a public key on a server |
| `internal/configs` | Reads, encrypts, keeps, compares and sends the configurations of equipment, through `terminal.Tap` |
| `internal/script` | Runs the user's scripts (Starlark) in connected terminals, through `terminal.Tap`. Each runs in a process of its own (`helper.go`) |
| `internal/noc` | Recognises known log messages and interface states in terminal output, for Network tools > Diagnose. The signatures are in the program; it sends nothing |
| `internal/process` | Starts programs that can be stopped together with what they started: a process group, or a job object on Windows, which can also limit their memory |
| `internal/files` | SFTP and SCP over the open connection of a terminal: listing, changes, one transfer at a time, which can go on in a new terminal to the same server. An SFTP download can also go on after a restart |
| `internal/modem` | Xmodem, Ymodem, Zmodem and Kermit over any line; it knows nothing about terminals or files |
| `internal/tftp` | The TFTP server |
| `internal/update` | Finds new versions, checks their signature and fetches them; Wails exchanges the program |
| `internal/report` | Bug reports: to the receiver in `relay` (JavaScript, for Cloudflare Workers) or to a form in the browser |
| `internal/nettools` | Ping and traceroute with the programs of the system, port check, DNS lookup, subnets, and who an address belongs to (RDAP, and the list of IEEE for MAC addresses). The port check and DNS can use the SSH connection of a terminal, and ping and traceroute can run on its server. MTR and the ping graph (`watch.go`) send ping themselves: with datagram ICMP sockets on macOS and Linux, and the ICMP functions of Windows, none of which need an administrator; MPLS labels are read in `mpls.go`, and names and ASN looked up in `found.go`. The speed test (`iperf.go`) speaks the protocol of iperf3 and takes the SSH connection as its dialer, so no port is opened here |
| `internal/app/features.go`, `frontend/src/features.ts` | The functions that can be turned off. The preferences hold the names of those that are off, so a new function is on by itself. Every service asks `Core.on` before it starts something |
| `frontend/src/steps.ts` | Scripts as steps: writes the code of the steps, and reads code back as steps only when it can show all of it. What is saved and run is always the code |
| `frontend/src/diagnostics.ts` | Deterministic local checks on bounded plain text read from the xterm buffer or pasted by the user; no commands or network requests |
| `internal/charset` | Character sets other than UTF-8, between the connection and the terminal |
| `internal/inventory` | Reads devices from NetBox and LibreNMS, and consoles from GNS3, EVE-NG and Cisco Modeling Labs |
| `internal/transfer` | Import from OpenSSH, PuTTY, CSV, GeekTerm files, and settings with typed values as XML or `.ini` files (`typed.go`); export |
| `internal/credentials` | Profiles, references, providers, redacted secrets |
| `internal/security` | Host key store, and import and export of host keys |
| `internal/database` | Opening, migrations, backup, encryption, audit events |
| `internal/vault` | Locks a key with a password, and keeps the key of the encrypted database |
| `internal/cloud` | The folder that computers are kept alike through: finding cloud programs, encrypted files, putting changes together |
| `internal/direct` | Synchronisation directly between computers: who may take part, the encrypted connection, the code that connects two, finding them on the local network |
| `internal/testssh` | Simulated SSH server, used only by tests |

## Decisions

- **Wails v3 instead of Electron.** It uses the OS web view, so the binary is about 15 MB, and it has in-process streams, so terminal data needs no local socket.
- **A terminal never moves in the document.** Layouts are fractions (`logic.ts`), and all terminals are in one list in the order they were made. A drag (`snap.tsx`, pointer events) only changes the layout, so connection, text and scroll position stay.
- **A terminal lives as long as its stream.** Closing a tab, reloading or losing the window always ends the connection. No orphaned sessions can exist.
- **A terminal changes windows behind a relay.** Between the terminal and its window is a relay (`relay.go`), which the terminal takes for its window. To move, the old window writes down its screen (`screen.ts`) and gets a ticket: random, used once, kept in memory only and worthless after 30 seconds. The new window joins with the ticket and gets the screen, then what came meanwhile, then the live output. Until it has joined, the old window owns the terminal: if it closes, the connection ends, and if nobody comes, the terminal goes on there.
- **Flow control.** The core sends at most 512 KB that the interface has not drawn. After that it stops reading, and SSH's own flow control slows the device. Memory stays bounded.
- **A file transfer owns the terminal.** While it runs, what comes from the other end goes to the transfer and not to the screen, and typing is dropped. Only when a file is sent as it is, the answers are still shown. Only one of a transfer, a script and a reading can use a terminal at a time (`terminal.Tap`).
- **A script is another process.** GeekTerm starts itself with `--script-helper`, before anything else in `main`, and that process only runs the script. It gets the source and the names of the session, and asks for `send`, `wait`, `run`, `save` and passwords in JSON over its input and output. The rules for a terminal are still kept in the core. The Go runtime cannot refuse an allocation, so this is what makes a memory limit possible.
- **Inheritance.** Settings pass from the values for all sessions to folders and then to the session. Forwards, a proxy command, and permission for legacy algorithms or for no encryption are never inherited. How a terminal looks and behaves can also be chosen for a folder or a session; what is not chosen there comes from the settings of the program.
- **The layout belongs to the interface.** The core stores one JSON text per window and never reads it. It holds which sessions were open where, not what was in them.
- **Reconnection is decided in two places.** The core tells whether trying again is safe: the failure came before any login, or a connection that worked was lost. Only then may the interface try again, and only for a terminal that has been connected. It is not safe while an automatic login may have had its password refused.
- **Search in memory.** Sessions are indexed at start, and the best matches are picked with a bounded selection.
- **The core starts empty.** Services must be registered before the application runs, but the data may need a password or a drive first. So they are registered on a core without data, a small first window (`place.go`, `welcome.tsx`) finds out what is missing, and `Core.Load` fills it.
- **The database is never in the cloud.** Each computer writes a file of its own with what it knows, and reads those of the others, so no two computers write the same file. A record is a session, a folder or a setting with the time of its last change; deleted ones leave a mark. The newest wins, and all computers come to the same result in any order (`internal/cloud/merge.go`). A computer that joins or comes back cannot tell when its own data was changed, so what others have changed goes first, and nothing is deleted because it is missing there. Terminal settings that an older version leaves out are kept.
- **Directly between computers it is the same files.** `internal/app/sync.go` reads and writes a folder in both cases. Without a cloud program the folder is private to the computer, `synchronised` beside the database, and `internal/direct` copies the encrypted files between the computers. So there is one way to put changes together, and a computer can carry the file of another to a third. Each file is signed by the computer that wrote it, with a number that only goes up (`internal/cloud/direct.go`).
- **A new synchronisation goes on from the last.** When all computers have turned it off, the next one gets a new ID and key, and also the ID of the first it goes on from (`Line` in `internal/cloud/folder.go`). What each computer knew then still counts, so a change or deletion made in between is seen as that. The one that starts it may have been off for longest, so what it changed counts as hardly newer than what it knew (`Again` in `internal/app/sync.go`). If it starts with a backup it knows nothing, and says so (`Back`): the others then do not count what they know to be deleted, so that it comes back everywhere, and keep what they have changed since.
- **The last file stays.** When a direct synchronisation is turned off, the encrypted last file of this computer stays in its data folder, without the key. If it is connected to the same ones again, those that were away then learn that its former name has left.
- **The name of a computer is its key.** Its id is made from its public key, so nobody can take the place of another. Who takes part is not one list that two computers could change at once: each computer says in its own signed file whom it has let in and whom it has shut out, and everybody follows that from those they have met themselves.
- **`modernc.org/sqlite`.** Pure Go, which keeps cross-compiling simple.

Terminal frames start with a type byte: 0 for data, 1 for JSON, 2 for pasted text, 3 for reports from the mouse and 4 for the screen of a terminal that changes windows. In JSON the interface sends `open`, `resize`, `ack`, `reply`, `break` and `log`. The core sends `state`, `notice`, `question`, `withdrawn`, `log`, `modem` and `look`. Messages that begin with `move-` are for the relay between two windows (`relay.go`).
