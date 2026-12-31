# SecureCRT 9.7.4 feature parity matrix

This matrix uses VanDyke Software's SecureCRT 9.7 feature catalogue as the reference baseline. It records GeekTerm's current implementation status; it does not claim complete parity. “Implemented” means a corresponding GeekTerm capability is documented or present in the repository. It does not mean that SecureCRT-equivalent behavior has been proven on every platform.

Status meanings: **Implemented; parity unverified** means the capability exists but has not passed the full compatibility checks below. **Partial** means only some behaviors or platforms are present. **Not implemented** means no corresponding feature is available. **Not verified** means the repository does not provide enough evidence to classify behavior.

Reference: [SecureCRT 9.7 features](https://www.vandyke.com/products/securecrt/features.html). The source marks each item W (Windows), M (macOS), or L (Linux); this matrix spells out those platforms. SecureCRT 9.7.4 is the requested comparison target. The feature page is a catalogue, not a complete behavioral specification, so each row also names the compatibility check still needed.

| SecureCRT 9.7 feature area | SecureCRT feature | Platform | GeekTerm status | Acceptance evidence, known limitations and remaining work |
| --- | --- | --- | --- | --- |
| Secure Shell | SSH1 and SSH2 | Windows, macOS, Linux | Partial | SSH2 is implemented and tested; SSH1 is intentionally not implemented because it is obsolete and insecure. |
| Secure Shell | Password, public key and keyboard-interactive authentication | Windows, macOS, Linux | Implemented; parity unverified | Automated SSH integration tests; test with real network equipment remains open. |
| Secure Shell | Kerberos / GSSAPI | Windows, macOS, Linux | Not implemented | Add provider-backed GSSAPI authentication and protocol tests. |
| Secure Shell | GSSAPI-secured key exchange | Windows, macOS, Linux | Not implemented | Test provider negotiation, host identity and failure behavior with a Kerberos test realm on each supported platform. |
| Secure Shell | Public key algorithms and PuTTY keys | Windows, macOS, Linux | Partial | GeekTerm supports RSA (tested at 2048/3072 bits), ECDSA and Ed25519; DSA is intentionally absent. Compare supported sizes and curves, then test files created by PuTTY, including PPK versions and encryption variants. |
| Secure Shell | OpenSSH certificates | Windows, macOS, Linux | Implemented; parity unverified | Test trusted and revoked certificates, principals, validity windows and key/certificate path combinations against OpenSSH and a real CA. |
| Secure Shell | OpenSSH key generation and conversion | Windows, macOS, Linux | Partial | GeekTerm generates OpenSSH keys and imports PuTTY PPK; VanDyke key conversion is intentionally not supported. Test export/import with OpenSSH on each platform. |
| Secure Shell | X.509, PIV and PKCS#11 smart cards | Windows, macOS, Linux | Not implemented | Implement supported OS and token integrations; test hardware. |
| Secure Shell | Public Key Assistant / upload public key | Windows, macOS, Linux | Partial | The assistant installs a local or agent public key through a host-verified SSH session on Unix systems using authorized_keys. Cross-product parity still needs verification. |
| Secure Shell | Ciphers, MACs, key exchange and host-key formats | Windows, macOS, Linux | Partial | Uses established SSH libraries and verifies host keys; SecureCRT's complete algorithm set, including group15/group17, is not matched. |
| Secure Shell | Password/passphrase caching, shared credentials and prompt policy | Windows, macOS, Linux | Partial | Credential references and OS keychains exist; compare username-optional profiles, prompt-on-connect behavior, cache lifetime and sharing across sessions, buttons and commands. |
| Secure Shell | SSH agent registration, add/remove keys and preload | Windows, macOS, Linux | Partial | Agent-backed login and key management exist; Windows runtime behavior and automatic preload at application start need packaged-app acceptance tests. |
| Secure Shell | Host-key view, import, export and fingerprint interoperability | Windows, macOS, Linux | Partial | Known-host operations and fingerprint checks exist; hashed names are matched against saved sessions; compare certificates, authorities and unsupported patterns. Changed or unknown keys must always require explicit user action. |
| Secure Shell | Local, remote and dynamic forwarding; agent forwarding | Windows, macOS, Linux | Partial | SSH tunnels and agent forwarding exist; run a protocol-by-protocol compatibility matrix. |
| Secure Shell | X11 forwarding | Windows, macOS, Linux | Not implemented | No X11 forwarding implementation. |
| Secure Shell | SSH compression | Windows, macOS, Linux | Not implemented | No SSH compression support. |
| Terminal emulation | VT100, VT102, VT220, VT320, ANSI, SCO ANSI, TN3270, TVI910/925, Wyse 50/60, Xterm and Linux console | Windows, macOS, Linux | Partial | Xterm-based terminal engine and several character sets exist; VT320, TN3270, TVI, Wyse and full compatibility remain open. |
| Terminal emulation | Xterm title, mouse, 256-color, true color and keyboard extensions | Windows, macOS, Linux | Partial | Core terminal tests cover output and input; verify title changes, mouse modes, Xterm 216+ and R6 keyboard conformance on all platforms. |
| Terminal emulation | Character attributes, line drawing, double-height and double-width | Windows, macOS, Linux; double-size text is Windows-only in SecureCRT | Partial | Basic ANSI attributes and line drawing exist; double-size characters and cross-platform conformance remain open. |
| Terminal emulation | Unicode, right-to-left text and national replacement sets | Windows, macOS, Linux | Partial | UTF-8 and legacy encodings exist; right-to-left rendering and NRCS/ISO 2022 remain open. |
| Terminal emulation | 80/132 columns, up to 32,000 columns, rewrap and resize notification | Windows, macOS, Linux | Partial | Resizing and 132-column requests are implemented; test high column counts, rewrap behavior, and NAWS/window-change notifications with SSH and Telnet peers. |
| Terminal emulation | Raw protocol mode | Windows, macOS, Linux | Not implemented | Add a mode that minimizes interpretation of remote bytes. |
| Keyboard mapping | Per-session arbitrary key mappings and mapped actions | Windows, macOS, Linux | Partial | Keyboard mappings exist; graphical editor and mapping actions need parity coverage. |
| Keyboard mapping | Graphical keymap editor | Windows-only | Not implemented | No visual keymap editor. |
| Session customization | Personal data folder and environment variables in paths | All; environment paths are Windows-only | Partial | Local data directories exist; SecureCRT-compatible path substitutions and export workflows need comparison. |
| Session customization | Named firewalls and per-session proxy configuration | Windows, macOS, Linux | Partial | Named proxies and jump hosts exist; SOCKS v4/v5 auth, TIS/Wingate and HTTP proxy behavior are incomplete. |
| Session customization | Color schemes, system theme and custom colors | Windows, macOS, Linux | Implemented; parity unverified | UI and terminal color tests; compare all theme and per-session settings. |
| Session customization | Scrollback up to 128,000 lines; copy and print | Windows, macOS, Linux | Partial | Configurable bounded scrollback and copy exist; 128,000-line behavior and printing are not verified. |
| Session customization | Emacs mode | Windows, macOS, Linux | Not verified | No explicit parity test for Alt-as-Meta behavior. |
| Session customization | Command window, history, multi-session send and immediate-send mode | Windows, macOS, Linux | Partial | Command manager and multi-session operations exist; selection, immediate-send and SecureCRT command-window behavior need parity tests. |
| Session customization | Character/line delays and wait-for-prompt sending | Windows, macOS, Linux | Implemented; parity unverified | Pacing and prompt waits exist for paste; test timing, cancellation, prompt timeout and multi-line behavior against the SecureCRT controls. |
| Session customization | Multiple session editing and CSV/TSV import/export | Windows, macOS, Linux | Partial | Bulk editing and several import/export paths exist; CSV/TSV parity and settings export are incomplete. |
| Session management | Tabs, windows, drag/drop, clone, snapshots and tab groups | Windows, macOS, Linux | Partial | Tabs, windows, layouts and restoration exist; tab groups and tested cross-window drag/drop remain open. |
| Session management | Tiled and cascaded sessions | Windows, macOS, Linux | Partial | Split terminal layouts exist; tiled/cascade behavior and cross-platform acceptance remain open. |
| Session management | Classic Connect dialog, Session Manager and Active Sessions Manager | Windows, macOS, Linux | Partial | Hierarchical sessions and live session list exist; classic dialog parity, dockable placements, local-shell/script visibility, active-manager bulk actions and filtering need tests. |
| Session management | Button bar and Command Manager | Windows, macOS, Linux | Partial | Command folders exist; configurable button bars and bidirectional command/button sharing are incomplete. |
| Session management | Status indicators, URL actions and text search | Windows, macOS, Linux | Partial | Activity state and terminal search exist; full indicator, context-menu and URL-action parity is unverified. |
| Session management | Simple automated logons, Quick Connect and Connect bar | Windows, macOS, Linux | Partial | Quick Connect and automated login exist; SecureCRT command-line options and Connect bar parity need tests. |
| Session management | Clipboard selection, ANSI copy and multiline paste confirmation | Windows, macOS, Linux | Partial | Copy/paste and a paste safety question exist; rectangular selection, ANSI-preserving copy and editable preview need acceptance tests. |
| Session management | Customizable menus and toolbar | Windows-only | Not implemented | GeekTerm uses native menus but does not offer SecureCRT's user-customizable menu/toolbar. |
| Session management | Anti-idle | Windows, macOS, Linux | Partial | SSH keepalive exists; protocol-specific or user-defined anti-idle sequences need parity tests. |
| File transfer | Xmodem, Ymodem, Zmodem and Kermit | Windows, macOS, Linux | Implemented; real-device parity unverified | Automated protocol tests exist; real equipment and full transfer confirmation behavior remain open. |
| File transfer | ASCII send/receive and binary transfer | Windows, macOS, Linux | Partial | Transfer protocols exist; SecureCRT's ASCII send/receive and binary fallback need dedicated behavior tests. |
| File transfer | SFTP tab and drag/drop transfer | Windows, macOS, Linux | Partial | Integrated SFTP and SCP exist; direct drag/drop and transfer-from-terminal workflows need real desktop tests. |
| File transfer | Built-in TFTP server | Windows, macOS, Linux | Implemented; real-device parity unverified | Local tests and a manual client test exist; test router workflows and startup policies with real devices. |
| Scripting | Python, scripting APIs, recorder and editor tab | Windows, macOS, Linux | Partial | Local Starlark automation is implemented; SecureCRT Python APIs, recorder and script editor compatibility are not. |
| Scripting | VBScript, JScript, PerlScript and ActiveX scripting | Windows-only for ActiveX; other languages vary by platform | Not implemented | Intentionally not compatible; document supported migration path and API gaps. |
| Logging | Session logging, dynamic names, custom markers, rotation and CLI log option | Windows, macOS, Linux | Partial | Session logging exists; substitutions, rotation, command-line parity and per-line markers need acceptance tests. |
| Printing | Host-based, screen, selection and automatic printing | Windows, macOS, Linux | Not implemented | Terminal printing is not available. |
| Other | Keyword highlighting and regular-expression matches | Windows, macOS, Linux | Partial | Keyword highlighting exists; dynamic/ad hoc highlighting and full regex/attribute combinations need tests. |
| Other | RDP | Windows-only | Not implemented | No RDP renderer or client. |
| Other | IPv6 host support | Windows, macOS, Linux | Implemented; parity unverified | IPv4/IPv6 parsing and connection tests exist; cross-platform real-device coverage remains open. |
| Other | Font scaling, system dark mode and transparency | Windows, macOS, Linux; display details vary | Partial | Themes and font settings exist; automatic scaling and transparent windows are incomplete. |
| Other | Browser protocol links and remote command on connect | Browser support Windows/macOS; command feature all platforms | Partial | Protocol URL handling and automatic login exist; launch-on-connect and browser registration need platform tests. |
| Other | Local shell and pre-connect local command | Windows, macOS, Linux | Partial | Local shells exist; pre-connect commands and supported shell/platform coverage need acceptance tests. |
| Other | Serial device, synchronized hex view, named pipes, TAPI and scratchpad | Serial all platforms; named pipes/TAPI/scratchpad platform-specific | Partial | Serial and scratchpad exist; real serial hardware, synchronized hex/ASCII view, named pipes and TAPI are missing or unverified. |
| Other | FIPS 140-2 mode | Windows-only | Not implemented | No validated cryptographic module or FIPS mode; do not claim compliance based on Go crypto alone. |
| Other | Session locking and file-based configuration | Locking all platforms; file-based customization Windows-only | Partial | GeekTerm has an application lock, not SecureCRT's per-session lock behavior; SecureCRT-compatible controlled toolbar, menu and key customization is not implemented. |
| Application | Windows, macOS and Linux installers; automatic updates; MSI; CLI utilities; SecureFX integration | Platform-specific | Partial | Windows and macOS packaging and signed self-update exist; Linux desktop packaging, full CLI suite and SecureFX interoperability are incomplete. |

## SecureCRT 9.7 additions

The 9.7 feature page also lists workspace snapshots, Active Sessions Manager bulk actions, ad hoc highlighting, credential-manager prompt behavior, SFTP drag/drop, group15/group17 key exchange, Xterm 216+ keyboard modes, and separate trusted certificate/private-key paths for Teleport. Snapshot/layout, highlighting, credential, and SFTP analogues exist in GeekTerm but are not parity-certified. Group15/group17 and the Teleport certificate path are not implemented. The Active Sessions Manager bulk-action behavior remains unverified.

## Acceptance policy

- A row can move to **Parity verified** only after named automated acceptance tests cover its behavior and supported platforms, plus required manual hardware or UI checks are recorded in [TEST-STRATEGY.md](TEST-STRATEGY.md).
- **Implemented** is not a parity claim. Missing platform coverage remains visible in [KNOWN-ISSUES.md](KNOWN-ISSUES.md).
- The matrix is a maintained engineering baseline, not a promise to reproduce proprietary implementation details. SecureCRT-specific APIs or formats are implemented only where independently designed and legally appropriate.

## Compatibility and evidence requirements

- The requested platform matrix is macOS arm64 and amd64, Windows amd64 and arm64, and Linux amd64 and arm64. This is the target scope, not a support claim. A platform entry means a packaged desktop build was run, not merely cross-compiled; current evidence and gaps are listed in [PROJECT-STATUS.md](PROJECT-STATUS.md).
- Protocol compatibility tests must name the peer implementation and version, authentication or protocol mode, expected bytes or visible result, and refusal/error behavior. A mock proves only the behavior it models.
- UI and operating-system features require keyboard and visible-output checks in the packaged app, plus the relevant native dialog, clipboard, screen reader or installer check. Automated web-view tests alone do not prove native integration.
- Each feature group must retain its platform-specific differences and explicit gaps. A feature implemented on one platform must not raise the status for the others.
- GeekTerm's intended improvements are independent of parity: local-first operation without a required account, server, subscription, telemetry or network access; user-controlled optional direct integrations; explicit host-key decisions; and Starlark scripts without ambient file, process or network access. These are design goals and do not imply that every parity item is implemented.
