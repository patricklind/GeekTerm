// Small tools beside the terminal: ping, traceroute, ports, DNS, subnets and owners.
import { Events } from "@wailsio/runtime";
import { useEffect, useRef, useState } from "react";
import { api, message, type DnsRecord, type Mac, type NetEvent, type NetPort, type Owner, type PlannedSubnet, type Subnet } from "./api";
import { diagnose, MAX_DIAGNOSTIC_CHARS, type Finding } from "./diagnostics";
import { relatedGuides } from "./playbook";
import { locale, t, terr } from "./i18n";
import { divisions, hostOf, pingTime } from "./logic";
import { CopyButton, Icon, Pages } from "./ui";

const LINES = 1000, CLOSED = 20; // that are shown; and closed ports, before they are only counted
const PING = 0, TRACE = 1, PORTS = 2, DNS = 3, NET = 4, WHO = 5, DIAG = 6;
const TOOLS = ["ping", "trace", "ports"] as const;
const TYPES = ["A", "AAAA", "CNAME", "MX", "NS", "TXT", "SRV", "PTR"];
// What was written is kept while the panel is closed.
const wrote = { at: PING, host: "", family: "", count: "0", size: "", whole: false, ports: "22, 23, 80, 443", kind: "", server: "", net: "", split: "", hostCounts: "", who: "", through: false };

const IP = /^\d{1,3}(\.\d{1,3}){3}$/;
const sourceLink = (raw: string): { href: string; host: string } | null => {
  try {
    const url = new URL(raw);
    return url.protocol === "https:" || url.protocol === "http:" ? { href: url.href, host: url.hostname } : null;
  } catch { return null; }
};
const lengthOf = (x: Subnet) => Number(x.network.split("/")[1]);
const widthOf = (x: Subnet) => (x.mask ? 32 : 128);
const maskOf = (n: number) => [0, 8, 16, 24].map((i) => 256 - 2 ** (8 - Math.min(8, Math.max(0, n - i)))).join(".");

const uses = (): Record<string, string> => ({ private: t("Private"), shared: t("Shared by providers (CGNAT)"), loopback: t("This computer itself"), link: t("Only on the same link"), multicast: "Multicast", special: t("Reserved"), public: t("Public"), mixed: t("Several kinds") });

const macFacts = (m: Mac, inside: boolean): [string, string][] => [
  [t("Made from the MAC address"), inside ? m.colons : ""], [t("Maker"), m.maker], [t("Block"), m.maker && m.block],
  [t("Use"), m.known && (m.number < 0 ? terr(m.known) : t("{use}, group {n}", { use: m.known, n: m.number }))],
  [t("Kind"), m.known === "Broadcast" ? "" : m.group ? "Multicast" : m.local ? t("Chosen by software, as phones and virtual machines do") : ""],
  [t("With dots"), m.dots], [t("With hyphens"), m.hyphens], [t("IPv6 on the link"), inside ? "" : m.link],
];

function DiagnosePanel({ snapshot }: { snapshot?: () => string }) {
  const [paste, setPaste] = useState(""), [findings, setFindings] = useState<Finding[] | null>(null), [checked, setChecked] = useState(0);
  const run = (text: string) => { setFindings(diagnose(text)); setChecked(Date.now()); };
  return <section className="diagnose">
    <p className="note">{t("The checks run on this computer. They do not connect to a device or send terminal text anywhere.")}</p>
    <p className="note">{t("Related guides come from the bundled local fault database. Treat them as general reference; confirm device-specific details and change approval.")}</p>
    {snapshot ? <button type="button" className="primary" onClick={() => run(snapshot())}>{t("Analyze active terminal output")}</button> : <p className="note">{t("There is no active terminal. Paste read-only output below to analyze it.")}</p>}
    <label><span>{t("Paste terminal output")}</span><textarea rows={7} maxLength={MAX_DIAGNOSTIC_CHARS} className="mono" value={paste} spellCheck={false} onChange={(e) => setPaste(e.target.value)} /></label>
    <button type="button" disabled={!paste.trim()} onClick={() => run(paste)}>{t("Analyze pasted output")}</button>
    {findings && <>
      <p className="note">{t("Analyzed at {time}", { time: new Date(checked).toLocaleTimeString(locale()) })}</p>
      <ul className="findings" aria-label={t("Findings")}>
        {findings.map((item, i) => <li key={`${item.title}:${i}`} className={item.severity}>
          <strong>{t(item.severity === "alarm" ? "Alarm" : item.severity === "warning" ? "Warning" : "Information")}: {t(item.title)}</strong>
          {item.evidence && <pre>{item.evidence}</pre>}
          <p>{t(item.next)}</p>
          {relatedGuides(item).map((guide) => <details className="fault-guide" key={guide.id}>
            <summary>{t("Related guide")}: {guide.title} ({guide.id})</summary>
            <p><b>{t("Symptoms")}:</b> {guide.symptoms}</p>
            <p><b>{t("Checks")}:</b> {guide.checks}</p>
            <p><b>{t("Possible causes")}:</b> {guide.causes}</p>
            <p><b>{t("Suggested remediation")}:</b> {guide.remediation}</p>
            <p><b>{t("Validation")}:</b> {guide.validation}</p>
            {guide.commands && <p><b>{t("Reference commands")}:</b> <code>{guide.commands}</code><br />{t("Commands are reference text only. Verify syntax and change approval for the exact device; GeekTerm will not run them.")}</p>}
            <p className="note">{guide.severity} · {guide.confidence}</p>
            <p className="guide-sources"><b>{t("Sources")}:</b> {guide.sources.split("; ").map(sourceLink).filter((source): source is { href: string; host: string } => source !== null).map((source, index) => <a href={source.href} target="_blank" rel="noreferrer" key={`${guide.id}:${index}`}>{source.host}</a>)}</p>
          </details>)}
        </li>)}
      </ul>
    </>}
  </section>;
}

export function NetPanel({ detail, term, title, snapshot, onClose }: { detail: string; term: string; title: string; snapshot?: () => string; onClose: () => void }) {
  const [v, setV] = useState({ ...wrote, host: wrote.host || hostOf(detail) });
  const set = (x: Partial<typeof wrote>) => setV((old) => ({ ...old, ...x }));
  Object.assign(wrote, v);
  const [lines, setLines] = useState<string[]>([]), [ports, setPorts] = useState<NetPort[]>([]), [records, setRecords] = useState<DnsRecord[] | null>(null), [net, setNet] = useState<Subnet | null>(null), [asked, setAsked] = useState(false); // asked: not only written, so a mistake is told as one
  const [plan, setPlan] = useState<PlannedSubnet[] | null>(null), [planError, setPlanError] = useState("");
  const [live, setLive] = useState(""), [err, setErr] = useState(""), [owner, setOwner] = useState<Owner | null>(null), [makers, setMakers] = useState(""), [fetching, setFetching] = useState(false), [of, setOf] = useState(0), [from, setFrom] = useState(""); // of: whose results are shown
  const [answer, setAnswer] = useState<{ ms: string; at: number } | null>(null), [, tick] = useState(0);
  const id = useRef(""), gone = useRef(false), pre = useRef<HTMLPreElement>(null), low = useRef(true), planRun = useRef(0);
  const over = () => { id.current = ""; setLive(""); };
  useEffect(() => {
    gone.current = false;
    const off = Events.On("net", (e) => {
      const x = e.data as NetEvent;
      if (x.id !== id.current) return;
      if (x.line) { setLines((l) => [...l, x.line].slice(-LINES)); const ms = pingTime(x.line); if (ms) setAnswer({ ms, at: Date.now() }); }
      if (x.port) setPorts((l) => [...l, x.port!].sort((a, b) => a.port - b.port));
      if (x.error) setErr(terr(x.error));
      if (x.end) over();
    });
    return () => { off(); gone.current = true; if (id.current) void api.stopNet(id.current); };
  }, []);
  useEffect(() => { if (low.current && pre.current) pre.current.scrollTop = pre.current.scrollHeight; }, [lines]);
  useEffect(() => { if (!live) return; const h = setInterval(() => tick((n) => n + 1), 1000); return () => clearInterval(h); }, [live]);
  // The answer comes while it is written. The button is for whoever looks for one.
  const calculate = async (on: () => boolean) => {
    try {
      let x = await api.subnet(v.net, 0);
      const n = Number(v.split), bits = lengthOf(x);
      if (divisions(bits, widthOf(x)).some((d) => d.bits === n)) x = await api.subnet(v.net, n);
      if (on()) { setNet(x); setErr(""); }
    } catch (e) { if (on()) { setNet(null); setErr(message(e)); } }
  };
  const planSubnets = async () => {
    const run = ++planRun.current;
    setPlanError("");
    try { const result = await api.planSubnets(v.net, v.hostCounts); if (planRun.current === run) setPlan(result); }
    catch (e) { if (planRun.current === run) { setPlan(null); setPlanError(message(e)); } }
  };
  const invalidatePlan = () => { planRun.current++; setPlan(null); setPlanError(""); };
  useEffect(() => {
    if (v.at !== NET) return;
    let on = true;
    if (!v.net.trim()) { setNet(null); setErr(""); return; }
    void calculate(() => on);
    return () => { on = false; };
  }, [v.at, v.net, v.split]);

  useEffect(() => { if (v.at === WHO) void api.makers().then(setMakers, () => {}); }, [v.at]);

  const can = v.at !== NET && v.at !== WHO, far = can && v.through, through = far ? term : "";
  const clear = () => { setErr(""); setAnswer(null); setLines([]); setPorts([]); setRecords(null); setOwner(null); low.current = true; };
  const go = async () => {
    if (v.at === NET) { setAsked(true); return void calculate(() => true); }
    if (live) return void api.stopNet(live);
    if (far && !term) return; // never from this computer instead
    clear();
    if (v.at === PING) setAnswer({ ms: "", at: Date.now() }); // so that silence from the start is seen too
    setFrom(far ? title : "");
    setOf(v.at);
    const mine = crypto.randomUUID();
    id.current = mine;
    setLive(mine);
    try {
      if (v.at === WHO) {
        const found = await api.owner(v.who);
        if (id.current === mine) { setOwner(found); over(); }
      } else if (v.at === DNS) {
        const found = await api.lookup(v.host, v.kind, v.server, through);
        if (id.current === mine) { setRecords(found); over(); }
      } else {
        await api.startNet(mine, { tool: TOOLS[v.at], host: v.host, family: v.family, count: Number(v.count), size: Number(v.size) || 0, whole: v.whole && !far, ports: v.ports, through });
        if (gone.current) void api.stopNet(mine); // the panel was closed meanwhile
      }
    } catch (e) { if (id.current === mine) { setErr(message(e)); over(); } }
  };
  const fetchMakers = async () => {
    setFetching(true); setErr("");
    try {
      setMakers(await api.fetchMakers());
      if (owner?.mac) { const again = await api.owner(owner.mac.colons); setOwner((o) => (o?.mac && again.mac?.colons === o.mac.colons ? { ...o, mac: again.mac } : o)); }
    } catch (e) { setErr(message(e)); }
    setFetching(false);
  };
  const here = v.at === of && v.at !== NET;
  const closed = ports.filter((p) => p.state === "closed"), few = closed.length <= CLOSED;
  const states = { open: t("Open port"), closed: t("Closed"), silent: t("No answer"), blocked: t("Blocked"), unreachable: t("Cannot be reached"), failed: t("No connection") };
  const facts: [string, string][] = net ? [[t("Network"), net.network], [t("Mask"), net.mask], [t("Wildcard mask"), net.wildcard], [t("First address"), net.first], [t("Last address"), net.last], ["Broadcast", net.broadcast], [t("Usable addresses"), net.hosts], [t("Kind of address"), uses()[net.use]]] : [];
  const about: [string, string][] = !owner ? [] : ([
    [owner.kind === "mac" ? t("MAC address") : owner.kind === "as" ? t("AS number") : t("Address"), owner.text],
    [t("Holder"), owner.holder], [t("Name of the network"), owner.name], [t("Range"), owner.range], [t("Country"), owner.country],
    [t("Report abuse to"), owner.abuse.join(", ")], [t("Last changed"), owner.changed], [t("Registry"), owner.registry],
    [t("Kind of address"), owner.use && (uses()[owner.use] ?? "")],
    ...(owner.mac ? macFacts(owner.mac, owner.kind !== "mac") : []),
  ] as [string, string][]).filter(([, x]) => x);
  const unknown = !!owner?.mac && !owner.mac.maker && !owner.mac.group && !owner.mac.local;
  const text = v.at === NET ? [...facts.filter(([, x]) => x).map((x) => x.join("\t")), ...(net?.parts ?? [])].join("\n")
    : !here ? "" : [...(from ? [t("From {name}", { name: from })] : []), ...lines, ...about.map((x) => x.join("\t")), ...ports.map((p) => `${p.port}\t${states[p.state]}\t${p.name}`), ...(records ?? []).map((r) => `${r.type}\t${r.error ? terr(r.error) : r.value}`)].join("\n");
  const quiet = answer ? Math.floor((Date.now() - answer.at) / 1000) : 0, silent = quiet >= 3;
  const terminal = hostOf(detail), choices = net ? divisions(lengthOf(net), widthOf(net)) : [];
  return (
    <aside className="files network" aria-label={t("Network tools")}>
      <header><strong>{t("Network tools")}</strong><button data-area="" aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button></header>
      <Pages tabs={[[PING, "Ping"], [TRACE, t("Route")], [PORTS, t("Ports")], [DNS, "DNS"], [NET, t("Subnet")], [WHO, t("Owner")], [DIAG, t("Diagnose")]]} at={v.at} set={(at) => { setErr(""); set({ at }); }} />
      <form className={v.at === DIAG ? "diagnose-form" : undefined} onSubmit={(e) => { e.preventDefault(); void go(); }}>
        {v.at === DIAG ? <DiagnosePanel snapshot={snapshot} /> : v.at === NET ? <>
          <label><span>{t("Address or network")}</span><input className="mono" value={v.net} placeholder={t("such as {example}", { example: "10.1.2.0/24" })} spellCheck={false} autoCapitalize="off" onChange={(e) => { setAsked(false); invalidatePlan(); set({ net: e.target.value }); }} /></label>
          {IP.test(terminal) && !v.net.startsWith(terminal) && <button type="button" className="link" onClick={() => { invalidatePlan(); set({ net: terminal + "/24" }); }}>{t("Use {host} from the terminal", { host: terminal })}</button>}
          {net && <>
            <label><span>{net.mask ? t("Mask") : t("Prefix length")}</span><select className="mono" value={lengthOf(net)} onChange={(e) => { invalidatePlan(); set({ net: `${net.address}/${e.target.value}` }); }}>{Array.from({ length: widthOf(net) + 1 }, (_, n) => <option key={n} value={n}>/{n}{net.mask && ` ${maskOf(n)}`}</option>)}</select></label>
            {choices.length > 0 && <label><span>{t("Divide into")}</span><select value={choices.some((d) => String(d.bits) === v.split) ? v.split : ""} onChange={(e) => set({ split: e.target.value })}><option value="">{t("Not divided")}</option>{choices.map((d) => <option key={d.bits} value={d.bits}>{net.mask && d.bits < 32 ? t("{n} × /{bits}, {hosts} addresses in each", { n: d.parts.toLocaleString(locale()), bits: d.bits, hosts: d.hosts.toLocaleString(locale()) }) : `${d.parts.toLocaleString(locale())} × /${d.bits}`}</option>)}</select></label>}
          </>}
          <label><span>{t("Host counts (comma-separated)")}</span><input className="mono" value={v.hostCounts} placeholder="100, 50, 2" spellCheck={false} inputMode="numeric" onChange={(e) => { invalidatePlan(); set({ hostCounts: e.target.value }); }} /></label>
          <button type="button" className="primary" disabled={!net || !v.hostCounts.trim()} onClick={() => void planSubnets()}>{t("Plan subnets")}</button>
        </> : v.at === WHO ? <label><span>{t("Address")}</span><input className="mono" value={v.who} placeholder={t("IP, AS or MAC")} spellCheck={false} autoCapitalize="off" disabled={!!live} onChange={(e) => set({ who: e.target.value })} /></label> : <>
          <label><span>{v.at === DNS ? t("Name or address") : t("Host")}</span><input className="mono" value={v.host} spellCheck={false} autoCapitalize="off" disabled={!!live} onChange={(e) => set({ host: e.target.value })} /></label>
          {terminal && terminal !== v.host && !live && <button type="button" className="link" onClick={() => set({ host: terminal })}>{t("Use {host} from the terminal", { host: terminal })}</button>}
          {v.at === DNS ? <>
            <label><span>{t("Type")}</span><select value={v.kind} onChange={(e) => set({ kind: e.target.value })}><option value="">{t("The usual ones")}</option>{TYPES.map((x) => <option key={x}>{x}</option>)}</select></label>
            <label><span>{t("DNS server")}</span><input className="mono" value={v.server} placeholder={far ? "10.1.2.3" : t("That of this computer")} required={far} spellCheck={false} onChange={(e) => set({ server: e.target.value })} /></label>
          </> : !far && <label><span>{t("Address family")}</span><select value={v.family} disabled={!!live} onChange={(e) => set({ family: e.target.value })}><option value="">{t("Automatic")}</option><option value="4">IPv4</option><option value="6">IPv6</option></select></label>}
          {v.at === PORTS && <label><span>{t("Ports")}</span><input className="mono" value={v.ports} disabled={!!live} onChange={(e) => set({ ports: e.target.value })} /></label>}
          {can && (term || v.through) && <label className="check"><input type="checkbox" checked={v.through} disabled={!!live} onChange={(e) => set({ through: e.target.checked })} />{live && from ? t("Through the SSH connection to {name}", { name: from }) : term ? t("Through the SSH connection to {name}", { name: title }) : t("Through an SSH connection")}</label>}
          {far && !term && !live && <p className="note" role="status">{t("This terminal has no SSH connection. Choose another, or untick it to use this computer.")}</p>}
          {v.at === PING && <>
            <label><span>{t("How many")}</span><select value={v.count} disabled={!!live} onChange={(e) => set({ count: e.target.value })}><option value="0">{t("Until I stop it")}</option>{[5, 20, 100].map((x) => <option key={x}>{x}</option>)}</select></label>
            <label><span>{t("Bytes in each")}</span><input type="number" min={0} max={65000} value={v.size} placeholder={t("Automatic")} disabled={!!live} onChange={(e) => set({ size: e.target.value })} /></label>
            {!far && <label className="check"><input type="checkbox" checked={v.whole} disabled={!!live} onChange={(e) => set({ whole: e.target.checked })} />{t("Do not divide the packets (finds the MTU)")}</label>}
          </>}
        </>}
        {v.at !== DIAG && <div className="acts">{v.at === NET ? <button type="submit" className="primary">{t("Calculate")}</button> : (live && of !== DNS && of !== WHO ? <button type="submit">{t("Stop")}</button> : <button type="submit" className="primary" disabled={!!live || !(v.at === WHO ? v.who : v.host).trim() || (far && !term)}>{v.at === DNS || v.at === WHO ? t("Look up") : t("Start")}</button>)}<CopyButton text={text} disabled={!text} onError={(e) => setErr(message(e))} /></div>}
      </form>
      {err && (v.at === NET && !asked ? <p className="note" role="status">{err}</p> : <p className="error" role="alert">{err}</p>)}
      {planError && v.at === NET && <p className="error" role="alert">{terr(planError)}</p>}
      <p className="hear" role="status">{!here ? "" : live ? (v.at === PING && answer ? (silent ? t("No answer") : answer.ms ? t("Answers") : "") : "") : lines.length || records || owner ? t("Finished") : ""}</p>
      <div className="found" aria-busy={!!live}>
        {here && from && (lines.length > 0 || records) && <p className="note">{t("From {name}", { name: from })}</p>}
        {here && v.at === PING && live && answer && (answer.ms || silent) && <p className={`answer${silent ? " bad" : ""}`}><i className={`dot ${silent ? "closed" : "connected"}`} /><b>{silent ? t("No answer") : t("Answers")}</b> {!silent ? `${answer.ms} ms` : answer.ms && t("last {n} s ago", { n: quiet })}</p>}
        {here && (v.at === PING || v.at === TRACE) && lines.length > 0 && <pre ref={pre} tabIndex={0} aria-label={t("Result")} onScroll={(e) => { const x = e.currentTarget; low.current = x.scrollHeight - x.scrollTop - x.clientHeight < 30; }}>{lines.join("\n")}</pre>}
        {here && v.at === PORTS && lines.length > 0 && <><p className="note mono">{lines[0]}</p><table><tbody>{ports.filter((p) => few || p.state !== "closed").map((p) => <tr key={p.port}><td className="mono">{p.port}</td><td>{p.name}</td><td className={p.state}>{states[p.state]}</td><td>{p.state === "open" ? `${p.ms} ms` : ""}</td></tr>)}</tbody></table>{!few && <p className="note">{t("{n} ports are closed.", { n: closed.length })}</p>}</>}
        {here && v.at === DNS && records && <table><tbody>{records.map((r, i) => <tr key={i}><td>{r.type}</td>{r.error ? <td className="blocked">{terr(r.error)}</td> : <td className="mono">{r.value}</td>}</tr>)}</tbody></table>}
        {v.at === NET && !net && !err && <p className="note">{t("Write an address with a length or a mask, such as {a} or {b}. Then you see the network, the addresses in it and how it can be divided.", { a: "10.1.2.0/24", b: "10.1.2.0 255.255.255.0" })}</p>}
        {v.at === NET && net && <><table><tbody>{facts.filter(([, x]) => x).map(([k, x]) => <tr key={k}><th scope="row">{k}</th><td className="mono">{x}</td></tr>)}</tbody></table>
          {net.parts.length > 0 && <><p className="note">{net.parts.length < Number(net.total) ? t("The first {n} of {total} parts:", { n: net.parts.length, total: net.total }) : t("{n} parts:", { n: net.total })}</p><pre tabIndex={0} aria-label={t("Divide into")}>{net.parts.join("\n")}</pre></>}
          {plan && <><h3>{t("Variable-length subnet plan")}</h3><table><thead><tr><th>{t("Request number")}</th><th>{t("Requested hosts")}</th><th>{t("Allocated network")}</th></tr></thead><tbody>{plan.map((x) => <tr key={x.request}><td>{x.request}</td><td>{x.count}</td><td className="mono">{x.prefix}</td></tr>)}</tbody></table><CopyButton text={plan.map((x) => x.prefix).join("\n")} /></>}
        </>}
        {here && v.at === WHO && owner && <>
          <table><tbody>{about.map(([k, x]) => <tr key={k}><th scope="row">{k}</th><td className="mono">{x}</td></tr>)}</tbody></table>
          {owner.use && <p className="note">{t("Nobody else was asked, as it is not a public one.")}</p>}
          {unknown && (makers ? <p className="note">{t("The maker is not in the list from {day}.", { day: makers })}</p> : <p className="note">{t("GeekTerm has no list of makers yet. It can be fetched from IEEE, about 5 MB, and is kept on this computer.")}</p>)}
          {unknown && <div className="acts"><button disabled={fetching} onClick={() => void fetchMakers()}>{fetching ? t("Loading…") : makers ? t("Fetch the list again") : t("Fetch the list of makers")}</button></div>}
        </>}
        {live && here && !lines.length && !records && <p className="note" role="status">{t("Loading…")}</p>}
        {v.at !== NET && v.at !== DIAG && !live && !(here && (lines.length || records || owner)) && !err && <p className="note">{v.at === WHO ? t("Shows who has a public address or AS number. It is sent to the internet registry that has it. Private addresses and MAC addresses are looked up on this computer only.") : far && (v.at === PING || v.at === TRACE) ? t("The program is run on the server, with the rights of your login there. Use it on networks you may examine.") : far ? t("The server connects, and finds the names. DNS is asked over TCP. Use it on networks you may examine.") : t("The tools work from this computer, not through the jump hosts or proxies of a session. Use them on networks you may examine.")}</p>}
      </div>
    </aside>
  );
}
