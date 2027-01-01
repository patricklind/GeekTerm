export type Finding = {
  severity: "alarm" | "warning" | "info";
  title: string;
  evidence: string;
  next: string;
};

// A title ends at the end of its line at the latest, so that one without an end
// takes no other lines with it.
const ANSI = /\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b\r\n]*(?:\x07|\x1b\\)?)/g;
const NUMBER = "([-+]?(?:\\d+(?:\\.\\d*)?|\\.\\d+))";
export const MAX_DIAGNOSTIC_CHARS = 256 * 1024;
const MAX_LINE = 4096; // longer than any line that is recognised

const COUNTED = { severity: "warning" as const, title: "Interface has errors or dropped traffic", next: "Compare the counters over time and inspect the link, optic, peer and interface settings." };
// Lines from a log, as the equipment writes them. They say what happened then.
const WENT_DOWN = { severity: "warning" as const, title: "The log says that an interface went down", next: "Check whether it came up again, and then the peer, cable or optic, and the interface configuration." };
const LOG: (Omit<Finding, "evidence"> & { pattern: RegExp })[] = [
  { severity: "alarm", title: "The log says that an interface was error-disabled", next: "Check the device log and the cause of the err-disable.", pattern: /%(?:PM-(?:[\w-]{1,40}-)?4-ERR_DISABLE|ETHPORT-5-IF_DOWN_ERROR_DISABLED)\s*:\s/ },
  { ...WENT_DOWN, pattern: /%(?:PKT_INFRA-)?LINK-(?:[\w-]{1,40}-)?3-UPDOWN\s*:\s*Interface [^\s,]+, changed state to down\b/i },
  { ...WENT_DOWN, pattern: /%LINEPROTO-(?:[\w-]{1,40}-)?5-UPDOWN\s*:\s*Line protocol on Interface [^,]{1,200}, changed state to down\b/i },
  { ...WENT_DOWN, pattern: /%ETHPORT-5-IF_DOWN_LINK_FAILURE\s*:\s*Interface \S+ is down\b/ },
  { ...WENT_DOWN, pattern: /%%\d\dIFNET\/4\/IF_STATE(?:\([a-z]\))?(?:\[\d+\])?\s*:\s*Interface \S+ has turned into DOWN state\b/ },
  { severity: "warning", title: "The two ends of a link have different native VLANs", next: "Compare the native VLAN of the trunk at both ends.", pattern: /%CDP-4-NATIVE_VLAN_MISMATCH\s*:\s/ },
  { severity: "warning", title: "The two ends of a link have different duplex", next: "Set both ends to negotiate by themselves, or both to the same speed and duplex.", pattern: /%CDP-4-DUPLEX_MISMATCH\s*:\s/ },
  { severity: "warning", title: "A MAC address moves between ports", next: "Look for a loop, or for a device that is connected in two places. Check spanning tree on both ports.", pattern: /%SW_MATM-(?:[\w-]{1,40}-)?4-MACFLAP_NOTIF\s*:\s/ },
  { severity: "warning", title: "The log says that a routing neighbour went down", next: "Check whether it came up again, and then the link to it, its address and the timers at both ends.", pattern: /%OSPF-(?:[\w-]{1,40}-)?5-ADJCHG\s*:\s.{1,300}\bto DOWN\b|%BGP-(?:[\w-]{1,40}-)?5-ADJCHANGE\s*:\s*neighbor \S{1,80}(?: vpn vrf \S{1,80})? Down\b/ },
  { ...WENT_DOWN, pattern: /\bSNMP_TRAP_LINK_DOWN: ifIndex \d+, ifAdminStatus up\(1\)/ },
];

/** Findings of the same kind, the worst first. Many ports can have one fault. */
export interface FindingGroup { severity: Finding["severity"]; title: string; next: string; evidence: string[] }
export function groupFindings(findings: Finding[]): FindingGroup[] {
  const groups = new Map<string, FindingGroup>(), rank = { alarm: 0, warning: 1, info: 2 };
  for (const { severity, title, next, evidence } of findings) {
    const key = `${severity}\0${title}\0${next}`, group = groups.get(key) ?? { severity, title, next, evidence: [] };
    if (evidence) group.evidence.push(evidence);
    groups.set(key, group);
  }
  return [...groups.values()].sort((a, b) => rank[a.severity] - rank[b.severity]);
}

/** Text without what colours it and moves the cursor, and without long rows of spaces, which take time to search. */
export const plain = (text: string) => text.replace(ANSI, "").replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/g, "").replace(/\r/g, "").replace(/[^\S\n]{40,}/g, " ".repeat(40));

/** Local, deterministic checks over terminal text. It never fetches or runs commands. */
export function diagnose(text: string): Finding[] {
  if (text.length > MAX_DIAGNOSTIC_CHARS) return [{ severity: "warning", title: "Terminal output is too large to analyze", evidence: `${text.length.toLocaleString()} characters`, next: "Paste a smaller section of read-only interface and transceiver output." }];
  const all = plain(text).split("\n").map((line) => line.trim()).filter(Boolean);
  if (!all.length) return [{ severity: "info", title: "No terminal output to analyze", evidence: "", next: "Capture or paste read-only interface and transceiver output." }];

  const lines = all.filter((line) => line.length <= MAX_LINE), long = all.find((line) => line.length > MAX_LINE);
  const findings: Finding[] = [];
  const seen = new Set<string>();
  const add = (finding: Finding) => {
    const key = `${finding.title}\0${finding.evidence}`;
    if (!seen.has(key)) { seen.add(key); findings.push(finding); }
  };

  let name = "", columns: { way: string; names: string[] } | null = null;
  // A line of counters does not say which interface it is about. It is asked once
  // for each counter in the line, so the answer is kept.
  let asked = { name: "", line: "", of: "" };
  const of = (line: string) => {
    if (asked.name !== name || asked.line !== line) asked = { name, line, of: name && !line.includes(name) ? `${name}: ${line}` : line };
    return asked.of;
  };
  for (const line of lines) {
    if (/^[\w.@()/:~*<[-]{1,80}[#>]/.test(line)) name = ""; // a prompt: the next command has begun
    // Any heading ends the one before, also one with a state that is not known here.
    // The name is looked at afterwards, or a long row of digits takes for ever.
    const heading = line.match(/^([\w./:-]+)\s+is\s+[a-z]/i);
    if (heading && /\d|^(?:lo|mgmt\w*)$/i.test(heading[1])) name = heading[1];
    const state = line.match(/^([\w./:-]+)\s+is\s+(administratively down|err-disabled|down|up),\s*line protocol is\s+(up|down)\b/i);
    if (state) {
      name = state[1];
      const [, , status, protocol] = state;
      if (/administratively down/i.test(status)) add({ severity: "info", title: "Interface is administratively down", evidence: line, next: "Confirm whether this interface is intentionally shut down." });
      else if (/err-disabled/i.test(status)) add({ severity: "alarm", title: "Interface is error-disabled", evidence: line, next: "Check the device log and the cause of the err-disable." });
      else if (status.toLowerCase() === "down" || protocol.toLowerCase() === "down") add({ severity: "warning", title: "Interface is down", evidence: line, next: "Check the peer, cable or optic, and the interface configuration." });
    }

    // Junos separates the physical interface heading from its enabled/link
    // state, while Linux reports state in `ip link` output. Keep these checks
    // explicit so unrelated prose containing the word "down" is not flagged.
    const junos = line.match(/^Physical interface:\s*([\w./:-]+),\s*(Enabled|Disabled),\s*Physical link is\s+(Up|Down)\b/i);
    if (junos) {
      name = junos[1];
      const [, , enabled, link] = junos;
      if (enabled.toLowerCase() === "disabled") add({ severity: "info", title: "Interface is administratively down", evidence: line, next: "Confirm whether this interface is intentionally shut down." });
      else if (link.toLowerCase() === "down") add({ severity: "warning", title: "Interface is down", evidence: line, next: "Check the peer, cable or optic, and the interface configuration." });
    }

    const linux = line.match(/^\d+:\s*([\w.-]+)(?:@[\w.-]+)?:\s*<[^>]*>.*\bstate\s+(DOWN|LOWERLAYERDOWN|UP|UNKNOWN)\b/i);
    if (linux && /^(?:down|lowerlayerdown)$/i.test(linux[2])) {
      add({ severity: "warning", title: "Interface is down", evidence: line, next: "Check the peer, cable or optic, and the interface configuration." });
    }

    const table = line.match(/^([\w./:-]+)\s+(notconnect|disabled|err-disabled|inactive|down)\b/i);
    if (table) {
      const [, , status] = table;
      add({ severity: /err-disabled/i.test(status) ? "alarm" : "warning", title: /err-disabled/i.test(status) ? "Interface is error-disabled" : "Interface is down", evidence: line, next: "Check the peer, cable or optic, and the interface configuration." });
    }

    // The same with a description, which can hold any words. What follows the
    // state, the VLAN and the duplex, tells them apart.
    const described = table ? null : line.match(/^[a-z][\w./:-]{0,60}\d\s+\S.{0,200}?\s(notconnect|disabled|err-disabled|inactive|down)\s+(?:\d{1,5}|trunk|routed|unassigned|--)\s+(?:a-)?(?:auto|full|half)\b/i);
    if (described) {
      const bad = /err-disabled/i.test(described[1]);
      add({ severity: bad ? "alarm" : "warning", title: bad ? "Interface is error-disabled" : "Interface is down", evidence: line, next: "Check the peer, cable or optic, and the interface configuration." });
    }

    const log = LOG.find((l) => l.pattern.test(line));
    if (log) add({ severity: log.severity, title: log.title, evidence: line, next: log.next });

    // Linux: "RX errors 5  dropped 3  overruns 0  frame 2", "rx_crc_errors: 5", and
    // `ip -s link`, which has the names on one line and the numbers on the next.
    const link = line.match(/^\d+:\s*([\w.-]+)(?:@[\w.-]+)?:\s*</);
    if (link) name = link[1];
    const total = line.match(/^[RT]X errors (\d+)\s+dropped (\d+)\s+overruns (\d+)\s+(?:frame|carrier) (\d+)\b/);
    const driver = line.match(/^(?:[a-z]{1,20}\.)?[rt]x_\w{0,80}(?:errors?|dropped|drops?|discards?)(?:_\w{1,80})?\s*:\s*(\d+)$/i);
    if ((total ?? driver)?.slice(1).some((n) => Number(n) > 0)) add({ ...COUNTED, evidence: of(line) });
    const values = columns && line.split(/\s+/);
    if (columns && values && values.length >= columns.names.length && values.every((v) => /^\d+$/.test(v))) {
      const bad = columns.names.map((n, i) => ({ n, v: values[i] })).filter((c) => /^(?:errors|dropped|missed|overrun|carrier)$/.test(c.n) && Number(c.v) > 0);
      if (bad.length) add({ ...COUNTED, evidence: `${name ? `${name}: ` : ""}${columns.way} ${bad.map((c) => `${c.n} ${c.v}`).join(", ")}` });
    }
    const header = line.match(/^([RT]X):\s+(bytes\s+packets\s+errors\s+[a-z][a-z\s]*)$/);
    columns = header ? { way: header[1], names: header[2].trim().split(/\s+/) } : null;

    // From the start of a number only, or a long row of them takes for ever.
    const counter = /(?<![\d,])(?:(?<!\w)|\d*(?=,))([\d,]+)\s+(input errors?|CRC|frame errors?|overruns?|ignored|output errors?|discards?|drops?)\b/gi;
    for (const match of line.matchAll(counter)) {
      const count = Number(match[1].replaceAll(",", ""));
      if (count > 0) add({ severity: "warning", title: "Interface has errors or dropped traffic", evidence: of(line), next: "Compare the counters over time and inspect the link, optic, peer and interface settings." });
    }
    const directionalCounter = /\b(?:rx|tx)\s+(?:errors?|dropped|drops|overruns?|frame)\s*[:=]\s*([\d,]+)|\b(?:errors?|dropped|drops|overruns?|frame)\s*[:=]\s*([\d,]+)/gi;
    for (const match of line.matchAll(directionalCounter)) {
      if (Number((match[1] ?? match[2]).replaceAll(",", "")) > 0) {
        add({ severity: "warning", title: "Interface has errors or dropped traffic", evidence: of(line), next: "Compare the counters over time and inspect the link, optic, peer and interface settings." });
      }
    }
  }

  // Pair readings and thresholds only within one interface block. If an output
  // has no interface headings, only a single reading can be compared safely.
  const blocks = new Map<string, { lines: string[]; readings: number[]; measured: string }>();
  let current = "output";
  for (const line of lines) {
    const heading = line.match(/^(?:interface\s+)?([\w./:-]+)\s+is\s+(?:administratively down|err-disabled|down|up)\b/i)
      ?? line.match(/^(?:port|interface)\s*: ?([\w./:-]+)\s*$/i);
    if (heading) current = heading[1];
    const block = blocks.get(current) ?? { lines: [], readings: [], measured: "" };
    block.lines.push(line);
    const measurement = line.match(new RegExp(`\\b(?:rx|receive)\\s+(?:optical\\s+)?power(?:\\s+(?:measurement|reading))?\\s*[:=]\\s*${NUMBER}\\s*dBm\\b`, "i"));
    if (measurement) {
      block.readings.push(Number(measurement[1]));
      block.measured = line;
    }
    blocks.set(current, block);
  }

  for (const [name, block] of blocks) {
    if (block.readings.length > 1) {
      add({ severity: "info", title: "Optical readings need separate interface output", evidence: `More than one Rx power reading was found${name === "output" ? " without a clear interface heading" : ` for ${name}`}.`, next: "Analyze one interface's transceiver detail at a time." });
      continue;
    }
    if (block.readings.length !== 1) continue;
    const rx = block.readings[0];
    const lowAlarm = threshold(block.lines, "alarm");
    const lowWarning = threshold(block.lines, "warning");
    const evidence = block.measured; // and not the line of a threshold that stands before it
    if (/\blow\s+alarm\b/i.test(evidence) || (lowAlarm !== null && rx < lowAlarm.value)) {
      add({ severity: "alarm", title: "Received optical power is below the low alarm threshold", evidence: `${name === "output" ? "" : `${name}: `}${evidence}${lowAlarm === null ? "" : `; low alarm threshold ${lowAlarm.text} dBm`}`, next: "Check connector cleanliness, patch leads, attenuation, the far-end transmitter and the optic's compatibility." });
    } else if (lowWarning !== null && rx < lowWarning.value) {
      add({ severity: "warning", title: "Received optical power is below the low warning threshold", evidence: `${name === "output" ? "" : `${name}: `}${evidence}; low warning threshold ${lowWarning.text} dBm`, next: "Check for rising link loss and compare both ends with their reported optic thresholds." });
    } else if (lowAlarm === null && lowWarning === null) {
      add({ severity: "info", title: "Optical Rx power found without a device threshold", evidence: `${name === "output" ? "" : `${name}: `}${evidence}`, next: "Read the low warning and alarm thresholds from this optic before judging the level." });
    }
  }

  if (!findings.length) add({ severity: "info", title: "No supported fault was found in the captured output", evidence: "Only recognized lines are checked; this does not confirm that the network is healthy.", next: "Capture interface status, counters, and transceiver diagnostics from the affected device." });
  if (long) add({ severity: "info", title: "Lines of more than 4096 characters were left out", evidence: `${long.slice(0, 80)}…`, next: "Paste the part of the line that says something about the interface." });
  return findings;
}

function threshold(lines: string[], level: "alarm" | "warning"): { value: number; text: string } | null {
  const expression = new RegExp(`\\b(?:rx|receive)\\s+(?:optical\\s+)?power\\s+low\\s+${level}(?:\\s+threshold)?\\s*(?:[:=]\\s*)?${NUMBER}\\s*dBm\\b`, "i");
  for (const line of lines) {
    const match = line.match(expression);
    if (match) {
      const value = Number(match[1]);
      if (Number.isFinite(value)) return { value, text: match[1] };
    }
  }
  return null;
}
