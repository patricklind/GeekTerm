export type Finding = {
  severity: "alarm" | "warning" | "info";
  title: string;
  evidence: string;
  next: string;
};

const ANSI = /\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07]*(?:\x07|\x1b\\))/g;
const NUMBER = "([-+]?(?:\\d+(?:\\.\\d*)?|\\.\\d+))";
export const MAX_DIAGNOSTIC_CHARS = 256 * 1024;

/** Local, deterministic checks over terminal text. It never fetches or runs commands. */
export function diagnose(text: string): Finding[] {
  if (text.length > MAX_DIAGNOSTIC_CHARS) return [{ severity: "warning", title: "Terminal output is too large to analyze", evidence: `${text.length.toLocaleString()} characters`, next: "Paste a smaller section of read-only interface and transceiver output." }];
  const lines = text.replace(ANSI, "").replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/g, "").replace(/\r/g, "").split("\n").map((line) => line.trim()).filter(Boolean);
  if (!lines.length) return [{ severity: "info", title: "No terminal output to analyze", evidence: "", next: "Capture or paste read-only interface and transceiver output." }];

  const findings: Finding[] = [];
  const seen = new Set<string>();
  const add = (finding: Finding) => {
    const key = `${finding.title}\0${finding.evidence}`;
    if (!seen.has(key)) { seen.add(key); findings.push(finding); }
  };

  for (const line of lines) {
    const state = line.match(/^([\w./:-]+)\s+is\s+(administratively down|err-disabled|down|up),\s*line protocol is\s+(up|down)\b/i);
    if (state) {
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

    const counter = /\b([\d,]+)\s+(input errors?|CRC|frame errors?|overruns?|ignored|output errors?|discards?|drops?)\b/gi;
    for (const match of line.matchAll(counter)) {
      const count = Number(match[1].replaceAll(",", ""));
      if (count > 0) add({ severity: "warning", title: "Interface has errors or dropped traffic", evidence: line, next: "Compare the counters over time and inspect the link, optic, peer and interface settings." });
    }
    const directionalCounter = /\b(?:rx|tx)\s+(?:errors?|dropped|drops|overruns?|frame)\s*[:=]\s*([\d,]+)|\b(?:errors?|dropped|drops|overruns?|frame)\s*[:=]\s*([\d,]+)/gi;
    for (const match of line.matchAll(directionalCounter)) {
      if (Number((match[1] ?? match[2]).replaceAll(",", "")) > 0) {
        add({ severity: "warning", title: "Interface has errors or dropped traffic", evidence: line, next: "Compare the counters over time and inspect the link, optic, peer and interface settings." });
      }
    }
  }

  // Pair readings and thresholds only within one interface block. If an output
  // has no interface headings, only a single reading can be compared safely.
  const blocks = new Map<string, { lines: string[]; readings: number[] }>();
  let current = "output";
  for (const line of lines) {
    const heading = line.match(/^(?:interface\s+)?([\w./:-]+)\s+is\s+(?:administratively down|err-disabled|down|up)\b/i)
      ?? line.match(/^(?:port|interface)\s*: ?([\w./:-]+)\s*$/i);
    if (heading) current = heading[1];
    const block = blocks.get(current) ?? { lines: [], readings: [] };
    block.lines.push(line);
    const measurement = line.match(new RegExp(`\\b(?:rx|receive)\\s+(?:optical\\s+)?power(?:\\s+(?:measurement|reading))?\\s*[:=]\\s*${NUMBER}\\s*dBm\\b`, "i"));
    if (measurement) block.readings.push(Number(measurement[1]));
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
    const evidence = block.lines.find((line) => /\b(?:rx|receive)\s+(?:optical\s+)?power\b/i.test(line)) ?? `Rx power: ${rx} dBm`;
    if (/\blow\s+alarm\b/i.test(evidence) || (lowAlarm !== null && rx < lowAlarm.value)) {
      add({ severity: "alarm", title: "Received optical power is below the low alarm threshold", evidence: `${name === "output" ? "" : `${name}: `}${evidence}${lowAlarm === null ? "" : `; low alarm threshold ${lowAlarm.text} dBm`}`, next: "Check connector cleanliness, patch leads, attenuation, the far-end transmitter and the optic's compatibility." });
    } else if (lowWarning !== null && rx < lowWarning.value) {
      add({ severity: "warning", title: "Received optical power is below the low warning threshold", evidence: `${name === "output" ? "" : `${name}: `}${evidence}; low warning threshold ${lowWarning.text} dBm`, next: "Check for rising link loss and compare both ends with their reported optic thresholds." });
    } else if (lowAlarm === null && lowWarning === null) {
      add({ severity: "info", title: "Optical Rx power found without a device threshold", evidence: `${name === "output" ? "" : `${name}: `}${evidence}`, next: "Read the low warning and alarm thresholds from this optic before judging the level." });
    }
  }

  if (!findings.length) add({ severity: "info", title: "No supported fault was found in the captured output", evidence: "Only recognized lines are checked; this does not confirm that the network is healthy.", next: "Capture interface status, counters, and transceiver diagnostics from the affected device." });
  return findings;
}

function threshold(lines: string[], level: "alarm" | "warning"): { value: number; text: string } | null {
  const expression = new RegExp(`\\b(?:rx|receive)\\s+(?:optical\\s+)?power\\s+low\\s+${level}(?:\\s+threshold)?\\s*[:=]?\\s*${NUMBER}\\s*dBm\\b`, "i");
  for (const line of lines) {
    const match = line.match(expression);
    if (match) {
      const value = Number(match[1]);
      if (Number.isFinite(value)) return { value, text: match[1] };
    }
  }
  return null;
}
