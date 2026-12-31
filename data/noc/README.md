# NOC catalogue provenance

The source files here came from the user-supplied `NOC-Network-Log-Corpus-v1.1.zip`. The archive SHA-256 is `ef08ea4e3d3d6bd9d402e42dbdfffbe9db5d670028c1a34b82fa8404b560eed0`. The separately supplied original 125-row signature CSV was verified at SHA-256 `eddeb77a52425cce7c69b3b2ac0b4d161decf48ae37c8acffed385fedc78b6bc`. The repository's filtered `network_log_signatures.csv` contains only the 109 licensed parser rows (SHA-256 `875544f46b7113c44e3c2dad7dde1a8f64d0f1b07bac0ee0ffa285655e1c7a89`). The v1.1 `network_faults.csv` is byte-identical to `network_faults_v2.csv` here (SHA-256 `dcfdf09317e6dbc33c80eea6fa3d4bf63c3419c00bd48b63cb7d7c94121c53a3`).

The 500 scenario entries are original GeekTerm text. The user confirmed the project has rights to redistribute them publicly. Their per-row source references are retained, and the catalogue is covered by the repository Apache-2.0 license.

The source archive has 125 CLI/syslog signature rows. The repository retains only the 109 `NPL-*` parser-definition rows explicitly marked `Apache-2.0` and pinned to upstream commit `1f7b06f808156812bab07d1c622fa1d0ba91f2d5`; the 16 rows without a license are excluded from the repository. `THIRD_PARTY_NOTICES-napalm-logs.txt` carries the required attribution and license.

The matcher checks both each parser's message tag and a pattern generated from its complete documented template. A common word or tag alone cannot raise a finding. This is deliberately conservative; it can miss truncated or wrapped messages. A signature identifies a possible event type, not a confirmed fault or root cause. Examples are parameterized templates, not customer logs. Beside the signatures, the matcher has four generic patterns of GeekTerm's own, for interfaces that are down, turned off or error-disabled and for error counters that are not zero. They are marked as not verified for any vendor or release.

Regenerate the 500-scenario frontend catalogue with:

```sh
python3 scripts/build_noc_catalogue.py
```

Regenerate the licensed Go CLI signature resource with:

```sh
python3 scripts/build_noc_signatures.py
```

The signature generator requires exactly 109 licensed parser definitions. It preserves message templates, per-entry references, confidence labels, license metadata and the upstream pin. The generic patterns are in `internal/noc/noc.go` and not in the CSV. The Go matcher runs locally and uses no database, network service, model, transcript storage or command execution.
