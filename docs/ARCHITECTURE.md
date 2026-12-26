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
| `internal/connection` | SSH, jump hosts, proxies, forwarding, agent, Telnet, raw TCP, serial, local shell |
| `internal/sessions` | Folders, sessions, inheritance, search |
| `internal/credentials` | Profiles, references, providers, redacted secrets |
| `internal/security` | Host key store |
| `internal/database` | Opening, migrations, backup, audit events |
| `internal/testssh` | Simulated SSH server, used only by tests |

## Decisions

- **Wails v3 instead of Electron.** It uses the OS web view, so the binary is about 15 MB, and it has in-process streams, so terminal data needs no local socket.
- **A terminal lives as long as its stream.** Closing a tab, reloading or losing the window always ends the connection. No orphaned sessions can exist.
- **Flow control.** The core sends at most 512 KB that the interface has not drawn. After that it stops reading, and SSH's own flow control slows the device. Memory stays bounded.
- **Inheritance.** Settings pass from folder to session. Forwards and permission for legacy algorithms are never inherited.
- **Search in memory.** Sessions are indexed at start, and the best matches are picked with a bounded selection.
- **`modernc.org/sqlite`.** Pure Go, which keeps cross-compiling simple.

Terminal frames start with a type byte: 0 for data, 1 for JSON. The interface sends `open`, `resize`, `ack` and `reply`. The core sends `state`, `notice` and `question`.
