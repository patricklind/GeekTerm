// Diagnose: checks what a terminal shows, or text that is pasted, and tells what
// to look at next. All of it happens on this computer.
import { Events } from "@wailsio/runtime";
import { useEffect, useRef, useState } from "react";
import { api, message, type CLIAnalysisEvent, type CLIAnalysisFinding } from "./api";
import { diagnose, groupFindings, plain, MAX_DIAGNOSTIC_CHARS, type FindingGroup } from "./diagnostics";
import { rankFaults, type RankedFault } from "./playbook";
import { language, locale, t } from "./i18n";
import { showHidden } from "./logic";
import { CopyButton } from "./ui";

/** The text of a terminal, and whether it is what was marked. */
export interface Shown { text: string; marked: boolean }
interface Result { from: string; at: number; lines: number; groups: FindingGroup[]; messages: CLIAnalysisFinding[] }

const LINES = 5; // of the same finding, before they are only counted
// The result is kept while the panel is closed or another tool is shown.
let kept: Result | null = null;
/** Also when the panel is closed: it holds lines from a terminal. */
export const forgetDiagnosis = () => { kept = null; };

const sourceLink = (raw: string): { href: string; host: string } | null => {
  try {
    const url = new URL(raw);
    return url.protocol === "https:" || url.protocol === "http:" ? { href: url.href, host: url.hostname } : null;
  } catch { return null; }
};

/** The rest of the signatures only tell that something happened. */
const isFault = (x: CLIAnalysisFinding) => x.eventClass === "fault_or_warning";

/** A message that one of the signatures knows. */
function Known({ item, dismiss }: { item: CLIAnalysisFinding; dismiss?: () => void }) {
  const source = sourceLink(item.sourceUrl);
  return <li className={isFault(item) ? "warning" : "info"}><strong>{isFault(item) ? t("Warning") : t("Information")}: <span lang="en">{item.faultType}</span></strong>
    <pre tabIndex={0}>{showHidden(item.evidence)}</pre>
    <p lang="en">{item.meaning}</p>
    {item.possibleCauses && <p><b>{t("Possible causes")}:</b> <span lang="en">{item.possibleCauses}</span></p>}
    <p><b>{t("Next safe check")}:</b> <span lang="en">{item.safeNextCheck}</span></p>
    <p className="note">{item.vendor} · {item.platform}{source && <> · <a href={source.href} target="_blank" rel="noreferrer">{item.sourceTitle || source.host}</a></>}</p>
    {dismiss && <button type="button" aria-label={t("Dismiss {finding} ({id})", { finding: item.faultType, id: item.id })} onClick={dismiss}>{t("Dismiss finding")}</button>}</li>;
}

function Group({ group }: { group: FindingGroup }) {
  const more = group.evidence.length - LINES;
  return <li className={group.severity}>
    <strong>{t(group.severity === "alarm" ? "Alarm" : group.severity === "warning" ? "Warning" : "Information")}: {t(group.title)}{group.evidence.length > 1 && ` (${group.evidence.length})`}</strong>
    {group.evidence.length > 0 && <pre tabIndex={0}>{group.evidence.slice(0, LINES).map((l) => t(l)).join("\n")}</pre>}
    {more > 0 && <details><summary>{t("{n} more lines", { n: more })}</summary><pre tabIndex={0}>{group.evidence.slice(LINES).join("\n")}</pre></details>}
    <p>{t(group.next)}</p>
  </li>;
}

export function DiagnosePanel({ term, title, deviceKind, read }: { term: string; title: string; deviceKind: string; read: () => Shown | null }) {
  const [paste, setPaste] = useState(""), [result, setResult] = useState<Result | null>(kept), [busy, setBusy] = useState(false), [err, setErr] = useState("");
  const turn = useRef(0), top = useRef<HTMLDivElement>(null), first = useRef<HTMLButtonElement>(null), asked = useRef(false);
  // To the result, once it is there; not when an old one is shown again.
  useEffect(() => { if (asked.current) { asked.current = false; top.current?.focus(); } }, [result]);
  const check = async (from: string, text: string) => {
    const mine = ++turn.current, found = diagnose(text), seen = new Set(found.map((x) => x.evidence));
    // What is recognised here is not told of once more by the signatures.
    const lines = text.length > MAX_DIAGNOSTIC_CHARS ? [] : plain(text).split("\n").map((l) => l.trim()).filter((l) => l && !seen.has(l)), rest = lines.join("\n");
    setErr("");
    setBusy(true);
    let messages: CLIAnalysisFinding[] = [];
    // Its own evidence hides addresses, which are needed here to know what it is about.
    const own = (m: CLIAnalysisFinding) => ({ ...m, evidence: lines[(m.line ?? 0) - 1] || m.evidence });
    try { messages = rest ? (await api.checkCli(rest)).map(own).sort((a, b) => Number(isFault(b)) - Number(isFault(a))) : []; } catch (e) { if (turn.current === mine) setErr(message(e)); }
    if (turn.current !== mine) return;
    const nothing = "No supported fault was found in the captured output";
    kept = { from, at: Date.now(), lines: text.split("\n").filter((l) => l.trim()).length, groups: groupFindings(messages.length ? found.filter((x) => x.title !== nothing) : found), messages };
    setResult(kept);
    setBusy(false);
    asked.current = true;
  };
  useEffect(() => {
    const off = Events.On("changed", (e) => { if (e.data === "lock") { turn.current++; kept = null; setResult(null); setPaste(""); setBusy(false); } });
    return () => { turn.current++; off(); };
  }, []);
  const terminal = () => {
    const shown = read();
    if (!shown?.text.trim()) return setErr(t("The terminal shows nothing to check yet. Run a command that shows something, such as {a} or {b}.", { a: "show interfaces", b: "show logging" }));
    void check(shown.marked ? t("What is marked in {name}", { name: title }) : title, shown.text);
  };
  const bad = result ? result.groups.filter((g) => g.severity !== "info").length + result.messages.filter(isFault).length : 0;
  return <section className="diagnose">
    <div className="acts"><button type="button" className="primary" data-area="" ref={first} disabled={!title} aria-disabled={busy || undefined} onClick={() => { if (!busy) terminal(); }}>{title ? t("Check what {name} shows", { name: title }) : t("Check the terminal")}</button></div>
    <p className="note">{title ? t("Run a command that shows the fault, such as {a} or {b}, and check it here. Mark some lines in the terminal to check only those. Nothing is sent to the equipment or away from this computer.", { a: "show interfaces", b: "show logging" })
      : t("Open a terminal to check what it shows, or paste text below. Nothing is sent away from this computer.")}</p>
    {err && <p className="error" role="alert">{err}</p>}
    {result && <div className="result" ref={top} tabIndex={-1} role="group" aria-labelledby="diagnosis">
      <h3 id="diagnosis">{bad === 0 ? t("No known fault was found") : bad === 1 ? t("1 thing to look at") : t("{n} things to look at", { n: bad })}</h3>
      <p className="note">{t("{from}, {n} lines, at {time}", { from: result.from, n: result.lines, time: new Date(result.at).toLocaleTimeString(locale(), { timeStyle: "short" }) })} <button type="button" className="link" onClick={() => { kept = null; setResult(null); first.current?.focus(); }}>{t("Clear")}</button></p>
      {result.messages.length > 0 && language() !== "en" && <p className="note">{t("The explanations of log messages are in English.")}</p>}
      <ul className="findings" aria-label={t("Findings")}>{result.groups.map((g) => <Group key={`${g.severity}${g.title}${g.next}`} group={g} />)}{result.messages.map((m) => <Known key={m.id} item={m} />)}</ul>
    </div>}
    <details className="part" open={!title || undefined}><summary>{t("Check other text")}</summary>
      <label><span>{t("Paste terminal output")}</span><textarea rows={7} maxLength={MAX_DIAGNOSTIC_CHARS} className="mono" value={paste} spellCheck={false} onChange={(e) => setPaste(e.target.value)} /></label>
      <button type="button" disabled={!paste.trim() || busy} onClick={() => void check(t("Pasted text"), paste)}>{t("Check the text")}</button>
    </details>
    <Guides about={result ? result.groups.filter((g) => g.severity !== "info").map((g) => g.title).join(" ") : ""} />
    <Watch term={term} title={title} />
    <details className="part"><summary>{t("About the checks")}</summary>
      <p className="note">{t("The checks know the state and counters of interfaces, optical power, and {n} kinds of log messages. They do not know everything: nothing found does not mean that the network is healthy, and what is found is a clue, not a proof.", { n: 109 })}</p>
      {deviceKind && <p className="note">{t("The session is set to {kind}. Check that it is right.", { kind: deviceKind })}</p>}
    </details>
  </section>;
}

/** The bundled catalogue of faults: by what was found, or by what is written. */
function Guides({ about }: { about: string }) {
  const [open, setOpen] = useState(false), [query, setQuery] = useState(""), [context, setContext] = useState(""), [all, setAll] = useState(false);
  const [matches, setMatches] = useState<RankedFault[]>([]), [searching, setSearching] = useState(false);
  const wanted = open ? query.trim() || about : "";
  useEffect(() => {
    let on = true;
    setMatches([]);
    if (!wanted) { setSearching(false); return; }
    setSearching(true);
    void rankFaults(wanted, context, all ? 500 : 5).then((x) => { if (on) setMatches(x); }, () => {}).finally(() => { if (on) setSearching(false); });
    return () => { on = false; };
  }, [wanted, context, all]);
  return <details className="part" onToggle={(e) => { if (e.target === e.currentTarget) setOpen(e.currentTarget.open); }}><summary>{t("Look up a fault")}</summary>
    <p className="note">{t("A catalogue of 500 faults, with checks and likely causes. It is in English, so search with English words.")}{about && !query.trim() && ` ${t("What was found above is looked up, until you write something.")}`}</p>
    <label><span>{t("Symptom")}</span><input value={query} maxLength={4096} autoComplete="off" placeholder={t("such as {example}", { example: "high CRC errors" })} onChange={(e) => { setQuery(e.target.value); setAll(false); }} /></label>
    <label><span>{t("Equipment or protocol, if it matters")}</span><input value={context} maxLength={1024} autoComplete="off" placeholder={t("such as {example}", { example: "Cisco OSPF" })} onChange={(e) => { setContext(e.target.value); setAll(false); }} /></label>
    {wanted && (searching ? <p className="note" role="status">{t("Searching the local catalogue…")}</p> : !matches.length ? <p className="note" role="status">{t("Nothing in the catalogue fits. Check who is affected, what changed recently, and the cable or link.")}</p> : <>
      <p className="note" role="status">{all ? t("Showing {n} catalogue matches.", { n: matches.length }) : t("The {n} that fit best:", { n: matches.length })}</p>
      <ol className="guides" lang="en">{matches.map(({ guide }) => <li key={guide.id}><details className="fault-guide"><summary>{guide.title}</summary>
        <p><b>{t("Symptoms")}:</b> {guide.symptoms}</p><p><b>{t("Checks")}:</b> {guide.checks}</p>
        <p><b>{t("Possible causes")}:</b> {guide.causes}</p><p><b>{t("Suggested remediation")}:</b> {guide.remediation}</p>
        {guide.triage_path && <p><b>{t("Triage path")}:</b> {guide.triage_path}</p>}
        {guide.evidence_to_capture && <p><b>{t("Evidence to capture")}:</b> {guide.evidence_to_capture}</p>}
        {guide.change_risk_rollback && <p><b>{t("Change risk and rollback")}:</b> {guide.change_risk_rollback}</p>}
        <p><b>{t("Validation")}:</b> {guide.validation}</p>
        {guide.commands && <p><b>{t("Reference commands")}:</b> <code>{guide.commands}</code> <CopyButton text={guide.commands} /><br /><small>{t("Commands are reference text only. Verify syntax and change approval for the exact device; GeekTerm will not run them.")}</small></p>}
        <p className="note">{guide.id} · {guide.category} · {t("Suggested severity")}: {guide.severity} · {guide.vendors || t("Not specified")} · {guide.confidence || t("Confidence not stated")} · {guide.last_reviewed || t("Review date not stated")}</p>
        <p className="guide-sources"><b>{t("Sources")}:</b> {guide.sources.split(";").map((x) => sourceLink(x.trim())).filter((x) => x !== null).map((x, i) => <a href={x.href} target="_blank" rel="noreferrer" key={i}>{x.host}</a>)}</p>
      </details></li>)}</ol>
      {!all && matches.length === 5 && <button type="button" onClick={() => setAll(true)}>{t("Show all matches")}</button>}</>)}
  </details>;
}

/** Watches what comes to the terminal, for as long as this is shown. */
function Watch({ term, title }: { term: string; title: string }) {
  const [state, setState] = useState<"off" | "on" | "paused">("off"), [found, setFound] = useState<CLIAnalysisFinding[]>([]), [err, setErr] = useState("");
  useEffect(() => {
    setState("off"); setFound([]); setErr("");
    if (!term) return;
    const off = Events.On("cli-analysis", (e) => {
      const x = e.data as CLIAnalysisEvent;
      if (x.term === term) setFound((all) => [x.finding, ...all.filter((y) => y.id !== x.finding.id)].slice(0, 12));
    });
    const locked = Events.On("changed", (e) => { if (e.data === "lock") { setState("off"); setFound([]); } });
    return () => { off(); locked(); void api.cliAnalysis(term, "disable").catch(() => {}); };
  }, [term]);
  const set = async (action: "enable" | "pause" | "resume" | "disable") => {
    setErr("");
    try {
      await api.cliAnalysis(term, action);
      setState(action === "pause" ? "paused" : action === "disable" ? "off" : "on");
      if (action === "disable") setFound([]);
    } catch (e) { setErr(message(e)); }
  };
  return <details className="part"><summary>{t("Watch the terminal")}{state === "on" ? ` · ${t("On")}` : state === "paused" ? ` · ${t("Paused")}` : ""}{found.length > 0 && ` · ${t("{n} found", { n: found.length })}`}</summary>
    {!term ? <p className="note">{t("Connect a terminal first.")}</p> : <>
      <p className="note">{t("New lines in {name} are checked as they come, until you close this panel or choose another tool. No commands are sent, and the text is not kept.", { name: title })}</p>
      <div className="acts">{state === "off" ? <button type="button" onClick={() => void set("enable")}>{t("Start watching")}</button> : <>
        <button type="button" onClick={() => void set(state === "on" ? "pause" : "resume")}>{state === "on" ? t("Pause") : t("Resume")}</button><button type="button" onClick={() => void set("disable")}>{t("Stop")}</button></>}</div></>}
    {err && <p className="error" role="alert">{err}</p>}
    <p className="note" role="status">{state !== "on" ? "" : found.length ? t("Newest: {finding}", { finding: found[0].faultType }) : t("Nothing yet.")}</p>
    {found.length > 0 && <ul className="findings" aria-label={t("Findings")}>{found.map((x) => <Known key={x.id} item={x} dismiss={() => setFound((all) => all.filter((y) => y.id !== x.id))} />)}</ul>}
  </details>;
}
