# Changelog

## 0.11.1

### Fixes
- Validate certificate host names and validity during custom TLS trust checks, and reject unsafe integer and port conversions.
- Tighten Quick Connect host parsing and bound PuTTY Argon2 parameters before key derivation.
- Keep legacy PPK v2 reading support; its file format requires SHA-1.

### Known limitations
- The v0.11.0 GitHub release was published without installer assets. This release provides the complete installer and update downloads.
- Some static CodeQL findings remain for custom TLS verification and format-required PPK v2 SHA-1; they require documented review.

## 0.11.0

- Live CLI pattern recognition now applies backspace to complete UTF-8 characters, preserving corrected terminal text for signature matching.
- Network tools > Diagnose includes a local, searchable catalogue of 500 context-specific network fault scenarios. It ranks text matches with visible reasons, treats severity as advisory, and keeps commands as references that are never run. The catalogue contains original GeekTerm guidance with links to public vendor CLI references; see [its provenance and license](data/noc/README.md).
- Network tools > Diagnose can explicitly enable per-terminal CLI pattern recognition. It inspects only incoming completed lines, checks 109 licensed parser signatures against both their message tag and documented message shape, and recognizes specific generic interface-state and non-zero counter patterns. It redacts the displayed excerpt, offers source-linked read-only checks for sourced parser matches, and marks generic matches as vendor and release unverified. It is off by default, keeps at most one incomplete 4 KiB line for 30 seconds, sends no commands, and clears findings when disabled or the panel closes.
- Interrupted SFTP downloads can resume after a normal quit and restart, on the same verified server identity. Resume metadata stays in the local database; uploads and SCP transfers do not resume after restart.
- Offline network diagnosis recognizes common Cisco-like, Junos physical-link and Linux ip link interface states, along with explicit RX/TX error and drop counters. It runs only on captured local text, caps analyzed input at 256 Ki characters, and does not issue commands.
- The Windows update test now builds a genuine PE for each advertised architecture and checks its machine type before signing the test release; the ARM64 update binary is cross-built but is not run by the x64 hosted test.
- Starlark scripts can no longer define recursive functions, and GeekTerm no longer raises the Go process stack ceiling to 2 GB. Scripts still do not have a hard per-run memory cap.
- Script find() calls now stop with an error before returning more than 10,000 matches or 100,000 match and capture values.
- Windows Credential Manager rejects credential values over 2,560 bytes with a clear message before calling the operating system. Other operating systems keep their own keychain limits.
- The subnet tool can allocate variable-length IPv4 and IPv6 subnets from requested host counts. IPv4 allocations account for network and broadcast addresses, including /31 links and /32 host routes.
- Configuration sending can import a validated PEM X.509 certificate with Cisco IOS / IOS XE crypto pki import, after an explicit risk acknowledgement. Fingerprint-based certificate authentication remains manual.
