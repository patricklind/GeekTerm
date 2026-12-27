# Known issues

- The layout is not restored after a restart.
- The Windows program has only been started by the build server. The local shell, the SSH agent and the dialogs have not been tried there. Its packages are not signed, so Windows will warn about them.
- The macOS build is not notarized.
- macOS pauses drawing in windows that are fully covered; the terminal catches up when it becomes visible.
- Windows Credential Manager holds at most 2,560 bytes per entry; a longer password fails there.
- A folder's user name is shown as inherited even when the login profile's user name is the one used.
- Telnet and raw TCP are not encrypted, and Telnet has no automatic login.
- Commands are held back when a terminal asks for a password. The check reads the text on the screen, so an unusual prompt can be missed.
- The question before a risky command covers common commands only.
- Screen readers are not told how many rows the session list has.
- SSH has no compression, GSSAPI, FIDO2 or smart card support.
- Serial lines have no flow control, neither RTS/CTS nor XON/XOFF, because the library has none. They have not been tried with real hardware.
- Proxies cannot use Kerberos or NTLM login, and GeekTerm does not read the proxy settings of the operating system.
- When the user name of a session is stored as a reference, GeekTerm connects twice: once to check the host key and once to log in. A proxy command therefore runs twice.
- On Windows a proxy command is stopped when the session ends, but programs that it started itself may keep running.
- Passwords cannot be reliably wiped from memory (see the security document).
- The Go module path is `github.com/geekterm/geekterm`, which differs from the repository address. Building works; `go install` from the address does not.
- `frontend/public/logo.svg` is unused but is copied into the bundle.
