# Security architecture

## Rules

| Rule | How it is enforced |
|---|---|
| A changed host key is never accepted silently | The user must type the host address. Covered by tests |
| No secret is fetched before the host key is accepted | Secrets are resolved inside the authentication callbacks. Covered by tests |
| Legacy algorithms need permission per session | Off by default, never inherited |
| Unencrypted protocols need permission per session | Telnet and raw TCP are refused until allowed, never inherited, and marked “Not encrypted”. Stored credentials are not used with them. Covered by tests |
| Commands to several terminals are confirmed | The exact text and the terminals are shown. If one of them asks for a password, nothing is sent to any of them, and the text is not kept in the history. In a command of several lines, the rest is dropped when a password is asked for |
| Passwords are stored outside the database | Profiles hold references: `op://…` or `keychain://<id>` |
| Secrets do not reach the interface or the logs | `Secret` prints as redacted; a test checks the frames sent to the interface |
| Private keys stay in the agent | Only signing requests are sent to it |
| Remote output is never run as application code | It goes to the terminal emulator only; control characters are removed from server text shown elsewhere |
| A proxy login goes only to its own proxy | The two are inherited together, never one alone. The login is fetched when the proxy asks for it. Covered by tests |
| A proxy command belongs to one session | It is never inherited from a folder and runs without a shell. The audit log records the name of the program, not its arguments |
| An imported file cannot give permissions | Old algorithms, unencrypted connections, forwards, proxy commands and agent forwarding are left out and listed. Your login profiles are used only if you tick it. Sessions whose jump host is missing are left out instead of connecting directly. Covered by tests |
| An export holds no secrets | Login profiles are named, not included, and proxy commands stay behind. Host and user names, notes and your own fields are in it. Covered by tests |
| A refused login is not repeated | Automatic reconnection needs a lost network, and stops at any failure after the host key, and always when a proxy command fails. Covered by tests |
| Restored tabs repeat nothing | Only the choice of sessions and their place is saved. Turn it off under “At start” and it is deleted |
| Links and multi-line pastes are confirmed | Only `http` and `https` links open |
| Nothing listens on the network | Except forwards that the user configures |
| No assets from the network | Content security policy with `default-src 'none'` |

Passwords the user types for a prompt do pass from the interface to the core. Stored and provider secrets never travel the other way.

## Data at rest

The database has file mode 0600 and holds host names, user names, references and audit events. It is not encrypted; use disk encryption. Session logs contain whatever the device printed. If a device echoes a password, it ends up in the log.

## Limits

- Go strings cannot be wiped, and the SSH library takes passwords as strings. Copies may stay in memory until the garbage collector reuses it.
- Software running as the same user can read process memory and may be able to use an unlocked `op` CLI or agent.
- The login to a proxy is only encrypted with an `https://` proxy. With the others the terminal says that it is not.
- A proxy command runs with your permissions, and other programs can see its arguments. Do not write passwords in it.
- Agent forwarding lets the remote administrator use your agent while you are connected. It is off by default.
- The interface runs in the operating system's web view. Its files are bundled and it may load nothing else, but its security depends on the updates of the operating system (WebView2 on Windows).
- File mode 0600 has no effect on Windows. There the database is protected by the permissions of your user folder.
- Keychain items on macOS can be read by other software you run, for example through `/usr/bin/security`.
- Default key files are read into memory when they are used for login. Use an agent if keys must stay outside GeekTerm.
- `~/.ssh/known_hosts` is trusted for reading, and never written.
- No external security review has been made.
