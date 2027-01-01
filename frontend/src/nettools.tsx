// Small tools beside the terminal: ping, traceroute, the same over time, speed, ports, DNS, subnets and owners.
import { Events } from "@wailsio/runtime";
import { useEffect, useRef, useState } from "react";
import { api, message, type DnsRecord, type Item, type Mac, type NetEvent, type NetPort, type NetSpeed, type Owner, type PlannedSubnet, type Subnet } from "./api";
import { DiagnosePanel, type Shown } from "./diagnose";
import { has } from "./features";
import { locale, t, terr } from "./i18n";
import { divisions, hostOf, pingTime, systemOf } from "./logic";
import { lacksSize, pingWords, portWords, routeWords, typedHost, typedName, typedOwner, withPort, type Ran } from "./networds";
import { HopFacts, HopPlot, SpeedResult, Way } from "./plot";
import { CopyButton, Icon, Pages } from "./ui";
import { add, bits, learn, millis, nothing, plotText, plotWords, shown, speedWords, wayText, wayWords } from "./watch";

const LINES = 1000, CLOSED = 20; // that are shown; and closed ports, before they are only counted
const PING = 0, TRACE = 1, PORTS = 2, DNS = 3, NET = 4, WHO = 5, DIAG = 6, PLOT = 7, MTR = 8, SPEED = 9;
/** Those with a button of their own beside the one for a local terminal: what is measured over time. */
export const MEASURES = [{ at: PLOT, icon: "graph", name: () => t("Ping graph"), about: () => t("How steady is the connection?") }, { at: MTR, icon: "hops", name: () => "MTR", about: () => t("Where on the way is it slow?") }, { at: SPEED, icon: "gauge", name: () => "iperf3", about: () => t("How fast is the connection?") }];
const TOOLS = { [PING]: "ping", [TRACE]: "trace", [PORTS]: "ports", [PLOT]: "plot", [MTR]: "mtr", [SPEED]: "speed" } as const;
const IPERF = "5201";
const TYPES = ["A", "AAAA", "CNAME", "MX", "NS", "TXT", "SRV", "PTR"];
/** What the page with measurements is opened for. n: another one each time. */
export interface Asked { at?: number; n: number }
/** As the large page with what is measured over time, not the panel beside the terminal. */
export interface Wide { ask: Asked; full: boolean; fill: (full: boolean) => void; tell: (at: number, name: string, live: boolean) => void }
// What was written is kept while the panel is closed.
const wrote = { at: PING, host: "", family: "", count: "0", size: "", whole: false, ports: "22, 23, 80, 443", kind: "", server: "", net: "", split: "", hostCounts: "", who: "", through: false, every: "1", names: true, as: false, steps: "30", times: "0", more: false, span: "0", begin: true, port: IPERF, way: "both" as "up" | "down" | "both", seconds: "10", streams: "1", udp: false, mbits: "100" };
const wroteWide = { ...wrote, at: PLOT };

const IP = /^\d{1,3}(\.\d{1,3}){3}$/;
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

/** term: a connected terminal. ssh: the same, if tools can go through it. */
export function NetPanel({ detail, term, ssh, title, deviceKind, read, onClose, wide, known = [] }: { /** Saved devices to offer before an address is written. */ known?: Item[]; detail: string; term: string; ssh: string; title: string; deviceKind: string; read: () => Shown | null; onClose: () => void; wide?: Wide }) {
  const mine = wide ? wroteWide : wrote;
  const [state, setV] = useState(() => ({ ...mine, host: mine.host || hostOf(detail) }));
  // Diagnose can be turned off while it is shown.
  const v = state.at === DIAG && !has("diagnose") ? { ...state, at: PING } : state;
  const set = (x: Partial<typeof wrote>) => setV((old) => ({ ...old, ...x }));
  Object.assign(mine, v);
  const [lines, setLines] = useState<string[]>([]), [ports, setPorts] = useState<NetPort[]>([]), [records, setRecords] = useState<DnsRecord[] | null>(null), [net, setNet] = useState<Subnet | null>(null), [asked, setAsked] = useState(false); // asked: not only written, so a mistake is told as one
  const [plan, setPlan] = useState<PlannedSubnet[] | null>(null), [planError, setPlanError] = useState("");
  const [live, setLive] = useState(""), [err, setErr] = useState(""), [owner, setOwner] = useState<Owner | null>(null), [makers, setMakers] = useState(""), [fetching, setFetching] = useState(false), [of, setOf] = useState(0), [from, setFrom] = useState(""); // of: whose results are shown
  const [answer, setAnswer] = useState<{ ms: string; at: number } | null>(null), [, tick] = useState(0);
  const [ran, setRan] = useState<Ran>({ host: "", count: 0, early: false }), began = useRef(0);
  const [unfolded, setUnfolded] = useState(false), unfold = () => setUnfolded(true); // a field that is wrong must be seen, or nothing tells why it does not start
  const way = useRef(nothing()), [picked, pick] = useState(0), [speeds, setSpeeds] = useState<NetSpeed[]>([]), ended = useRef(0); // picked: the step whose graph is shown, 0 for the host
  const id = useRef(""), gone = useRef(false), pre = useRef<HTMLPreElement>(null), low = useRef(true), planRun = useRef(0);
  const over = () => { id.current = ""; ended.current = Date.now(); setLive(""); };
  useEffect(() => {
    gone.current = false;
    const off = Events.On("net", (e) => {
      const x = e.data as NetEvent;
      if (x.id !== id.current) return;
      if (x.line) { setLines((l) => [...l, x.line].slice(-LINES)); const ms = pingTime(x.line); if (ms) setAnswer({ ms, at: Date.now() }); }
      if (x.port) setPorts((l) => [...l, x.port!].sort((a, b) => a.port - b.port));
      if (x.echo) add(way.current, x.echo); // drawn once a second
      if (x.name) learn(way.current, x.name);
      if (x.speed) setSpeeds((l) => [...l, x.speed!]);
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

  useEffect(() => {
    if (!wide) return;
    if (wide.ask.at !== undefined) { setErr(""); set({ at: wide.ask.at }); }
    // The keyboard follows, but not away from something in the page.
    requestAnimationFrame(() => { const box = document.getElementById("measure"); if (box && !box.contains(document.activeElement)) { const to = box.querySelector<HTMLElement>("[data-area]"); to?.focus(); if (to instanceof HTMLInputElement) to.select(); } });
  }, [wide?.ask.n]);
  const names = (): Record<number, string> => ({ [PING]: "Ping", [TRACE]: t("Route"), [PORTS]: t("Ports"), [DNS]: "DNS", [WHO]: t("Owner"), [PLOT]: t("Ping graph"), [MTR]: "MTR", [SPEED]: "iperf3" });
  const shownAs = live && ran.host ? `${names()[of]}: ${ran.host}` : names()[v.at];
  useEffect(() => wide?.tell(v.at, shownAs, !!live), [v.at, shownAs, live]);

  useEffect(() => { if (v.at === WHO) void api.makers().then(setMakers, () => {}); }, [v.at]);

  const watching = v.at === PLOT || v.at === MTR, can = v.at !== NET && v.at !== WHO && !watching, far = can && v.through, begin = v.at === SPEED && far && v.begin, through = far ? ssh : "";
  const clear = () => { setErr(""); setAnswer(null); setLines([]); setPorts([]); setRecords(null); setOwner(null); way.current = nothing(); pick(0); setSpeeds([]); low.current = true; };
  const go = async () => {
    if (v.at === NET) { setAsked(true); return void calculate(() => true); }
    if (live) { setRan((x) => ({ ...x, count: of === SPEED ? x.count : 0, early: Date.now() - began.current < 3000 })); return void api.stopNet(live); }
    if (far && !ssh) return; // never from this computer instead
    clear();
    if (v.at === PING) setAnswer({ ms: "", at: Date.now() }); // so that silence from the start is seen too
    setFrom(far ? title : "");
    setOf(v.at);
    // What was pasted is written as it is used, so that it can be seen.
    const typed = typedHost(v.host), host = v.at === DNS ? typedName(v.host) : typed.host, who = typedOwner(v.who), ports = v.at === PORTS ? withPort(v.ports, typed.port) : v.ports, port = v.at === SPEED && typed.port ? typed.port : v.port;
    set(v.at === WHO ? { who } : begin ? {} : { host, ports, port });
    began.current = Date.now();
    setRan({ host: begin ? title : host, count: v.at === SPEED ? Number(v.seconds) : Number(v.count), early: false });
    const mine = crypto.randomUUID();
    id.current = mine;
    setLive(mine);
    try {
      if (v.at === WHO) {
        const found = await api.owner(who);
        if (id.current === mine) { setOwner(found); over(); }
      } else if (v.at === DNS) {
        const found = await api.lookup(host, v.kind, v.server, through);
        if (id.current === mine) { setRecords(found); over(); }
      } else {
        await api.startNet(mine, { tool: TOOLS[v.at as keyof typeof TOOLS], host: begin ? "" : host, family: v.family, count: Number(v.count), size: Number(v.size) || 0, whole: v.whole && !far, ports, through, every: Number(v.every), names: v.names, as: v.as, hops: Number(v.steps) || 0, times: Number(v.times), port: Number(port), way: v.way, seconds: Number(v.seconds), streams: Number(v.streams), udp: v.udp && !far, mbits: Number(v.mbits) || 0, begin });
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
    [t("Name"), owner.asked], [owner.kind === "mac" ? t("MAC address") : owner.kind === "as" ? t("AS number") : t("Address"), owner.text],
    [t("Holder"), owner.holder], [t("Name of the network"), owner.name], [t("Range"), owner.range], [t("Country"), owner.country],
    [t("Report abuse to"), owner.abuse.join(", ")], [t("Last changed"), owner.changed], [t("Registry"), owner.registry],
    [t("Kind of address"), owner.use && (uses()[owner.use] ?? "")],
    ...(owner.mac ? macFacts(owner.mac, owner.kind !== "mac") : []),
  ] as [string, string][]).filter(([, x]) => x);
  const steps = here ? shown(way.current) : [], hop = steps.find((h) => h.hop === picked) ?? steps.at(-1), now = live ? Date.now() : ended.current;
  // Told when it changes: three in a row without an answer, as one is lost now and then.
  const end = steps.at(-1)?.points.slice(-3) ?? [], reached = !end.length ? "" : end.length === 3 && end.every((p) => p.ms === null) ? t("No answer") : t("Answers");
  const unknown = !!owner?.mac && !owner.mac.maker && !owner.mac.group && !owner.mac.local;
  const text = v.at === NET ? [...facts.filter(([, x]) => x).map((x) => x.join("\t")), ...(net?.parts ?? [])].join("\n")
    : !here ? "" : v.at === MTR ? (steps.length ? wayText(way.current) : "") : v.at === PLOT ? (hop ? plotText(hop) : "") : [...(from ? [v.at === SPEED ? t("Through the SSH connection to {name}", { name: from }) : t("From {name}", { name: from })] : []), ...lines, ...speeds.filter((x) => x.done).map((x) => [x.back ? t("To here (download)") : t("From here (upload)"), bits(x.bits), ...speedWords(x)].join("\t")), ...about.map((x) => x.join("\t")), ...ports.map((p) => `${p.port}\t${states[p.state]}\t${p.name}`), ...(records ?? []).map((r) => `${r.type}\t${r.error ? terr(r.error) : r.value}`)].join("\n");
  const quiet = answer ? Math.floor((Date.now() - answer.at) / 1000) : 0, silent = quiet >= 3;
  // Something else runs, and has the fields and the button until it is stopped.
  const busy = !!live && v.at !== NET && v.at !== DIAG;
  const other = busy && of !== v.at ? names()[of] : "";
  const means = !here ? [] : v.at === PLOT ? plotWords(hop, ran.host) : v.at === MTR ? wayWords(way.current, ran.host) : live || err ? [] : v.at === PING ? pingWords(lines, ran) : v.at === TRACE && lines.length ? routeWords() : v.at === PORTS ? portWords(ports.map((p) => p.state)) : [];
  const throughBox = (ssh || v.through) && <label className="check"><input type="checkbox" checked={v.through} disabled={!!live} onChange={(e) => set({ through: e.target.checked })} />{live && from ? t("Through the SSH connection to {name}", { name: from }) : ssh ? t("Through the SSH connection to {name}", { name: title }) : t("Through an SSH connection")}</label>;
  const speedHelp = begin ? t("GeekTerm starts iperf3 on the server, measures how fast data goes through the SSH connection, and stops it again. iperf3 must be installed there. The test fills the line while it runs.")
    : far ? t("Measures through the SSH connection to an iperf3 server that the SSH server can reach. The test fills the line while it runs.")
    : t("Measures how fast data goes to and from an iperf3 server. Start one on the other device with iperf3 -s. Nothing has to be installed on this computer. The test fills the line while it runs.") + (ssh ? " " + t("With the SSH connection chosen above, GeekTerm can start it for you.") : "");
  const terminal = hostOf(detail), choices = net ? divisions(lengthOf(net), widthOf(net)) : [];
  const familyBox = <label><span>{t("Address family")}</span><select value={v.family} disabled={!!live} onChange={(e) => set({ family: e.target.value })}><option value="">{t("Automatic")}</option><option value="4">IPv4</option><option value="6">IPv6</option></select></label>;
  const buttons = <>
    {other && <p className="note" role="status">{t("{tool} is still running. Stop it to use this one.", { tool: other })}</p>}
    {v.at !== DIAG && <div className="acts">{v.at === NET ? <button type="submit" className="primary">{t("Calculate")}</button> : (live && of !== DNS && of !== WHO ? <button type="submit">{other ? t("Stop {tool}", { tool: other }) : t("Stop")}</button> : <button type="submit" className="primary" disabled={!!live || !begin && !(v.at === WHO ? v.who : v.host).trim() || (far && !ssh)}>{v.at === DNS || v.at === WHO ? t("Look up") : t("Start")}</button>)}<CopyButton text={text} disabled={!text} onError={(e) => setErr(message(e))} /></div>}
  </>;
  return (
    <aside className={`files network${wide ? " wide" : ""}`} aria-label={wide ? t("Ping graph, MTR and iperf3") : t("Network tools")}>
      {wide ? wide.full && <header><Pages tabs={MEASURES.map((x) => [x.at, x.name()])} at={v.at} set={(at) => { setErr(""); set({ at }); }} /></header> : <><header><strong>{t("Network tools")}</strong><button data-area={v.at === DIAG && !title ? "" : undefined} aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button></header>
      <Pages tabs={[[PING, "Ping"], [TRACE, t("Route")], [PORTS, t("Ports")], [DNS, "DNS"], [NET, t("Subnet")], [WHO, t("Owner")], ...(has("diagnose") ? [[DIAG, t("Diagnose")] as [number, string]] : [])]} at={v.at} set={(at) => { setErr(""); set({ at }); }} /></>}
      <form className={v.at === DIAG ? "diagnose-form" : undefined} onKeyDown={(e) => { if (busy && e.key === "Enter" && (e.target as Element).tagName === "INPUT") e.preventDefault(); /* only the button stops it */ }} onSubmit={(e) => { e.preventDefault(); if (v.at !== DIAG) void go(); }}>
        {v.at === DIAG ? <DiagnosePanel term={term} title={title} deviceKind={deviceKind} read={read} /> : v.at === NET ? <>
          <label><span>{t("Address or network")}</span><input data-area="" className="mono" value={v.net} placeholder={t("such as {example}", { example: "10.1.2.0/24" })} spellCheck={false} autoCapitalize="off" onChange={(e) => { setAsked(false); invalidatePlan(); set({ net: e.target.value }); }} /></label>
          {IP.test(terminal) && !v.net.startsWith(terminal) && <button type="button" className="link" onClick={() => { invalidatePlan(); set({ net: terminal + "/24" }); }}>{t("Use {host} from the terminal", { host: terminal })}</button>}
          {net?.mask && lacksSize(v.net) && <p className="note" role="status">{t("No size was written, so this is one address only. Choose the mask below; /24 is common in small networks.")}</p>}
          {net && <>
            <label><span>{net.mask ? t("Mask") : t("Prefix length")}</span><select className="mono" value={lengthOf(net)} onChange={(e) => { invalidatePlan(); set({ net: `${net.address}/${e.target.value}` }); }}>{Array.from({ length: widthOf(net) + 1 }, (_, n) => <option key={n} value={n}>/{n}{net.mask && ` ${maskOf(n)}`}</option>)}</select></label>
            {choices.length > 0 && <label><span>{t("Divide into")}</span><select value={choices.some((d) => String(d.bits) === v.split) ? v.split : ""} onChange={(e) => set({ split: e.target.value })}><option value="">{t("Not divided")}</option>{choices.map((d) => <option key={d.bits} value={d.bits}>{net.mask && d.bits < 32 ? t("{n} × /{bits}, {hosts} addresses in each", { n: d.parts.toLocaleString(locale()), bits: d.bits, hosts: d.hosts.toLocaleString(locale()) }) : `${d.parts.toLocaleString(locale())} × /${d.bits}`}</option>)}</select></label>}
          </>}
          <label><span>{t("How many devices in each part, such as {example}", { example: "100, 50, 2" })}</span><input className="mono" value={v.hostCounts} placeholder="100, 50, 2" spellCheck={false} inputMode="numeric" onChange={(e) => { invalidatePlan(); set({ hostCounts: e.target.value }); }} /></label>
          <button type="button" className="primary" disabled={!net || !v.hostCounts.trim()} onClick={() => void planSubnets()}>{t("Plan subnets")}</button>
          {!net && !!v.hostCounts.trim() && <p className="note">{t("Write the network above first.")}</p>}
        </> : v.at === WHO ? <label><span>{t("Address")}</span><input data-area="" className="mono" value={v.who} placeholder={t("IP, name, AS or MAC")} spellCheck={false} autoCapitalize="off" readOnly={!!live} onChange={(e) => set({ who: e.target.value })} /></label> : <>
          {v.at === SPEED && throughBox}
          {begin || v.at === SPEED && far ? <label><span>{t("iperf3 server")}</span><select data-area={begin ? "" : undefined} value={v.begin ? "1" : ""} disabled={!!live} onChange={(e) => set({ begin: !!e.target.value })}><option value="1">{t("Start one for the test")}</option><option value="">{t("Use one that runs already")}</option></select></label> : null}
          {!begin && <><label><span className={wide && "hear"}>{v.at === DNS ? t("Name or address") : t("Address")}</span><input data-area="" className="mono" placeholder={wide && t("Name or IP address, such as 10.0.0.5")} value={v.host} spellCheck={false} autoCapitalize="off" readOnly={!!live} onChange={(e) => set({ host: e.target.value })} /></label>
          {terminal && terminal !== v.host && !live && <button type="button" className="link" onClick={(e) => { set({ host: terminal }); e.currentTarget.form?.querySelector<HTMLElement>("[data-area]")?.focus(); }}>{t("Use {host} from the terminal", { host: terminal })}</button>}</>}
          {v.at === DNS ? <>
            <label><span>{t("Type")}</span><select value={v.kind} onChange={(e) => set({ kind: e.target.value })}><option value="">{t("The usual ones")}</option>{TYPES.map((x) => <option key={x}>{x}</option>)}</select></label>
            <label><span>{t("DNS server")}</span><input className="mono" value={v.server} placeholder={far ? "10.1.2.3" : t("That of this computer")} required={far} spellCheck={false} onChange={(e) => set({ server: e.target.value })} /></label>
          </> : !wide && !far && familyBox}
          {v.at === PORTS && <label><span>{t("Ports")}</span><input className="mono" value={v.ports} readOnly={!!live} onChange={(e) => set({ ports: e.target.value })} /></label>}
          {can && v.at !== SPEED && throughBox}
          {far && !ssh && !live && <p className="note" role="status">{t("This terminal has no SSH connection. Choose another, or untick it to use this computer.")}</p>}
          {wide && <div className="tools">{buttons}<button type="button" aria-expanded={unfolded} onClick={() => setUnfolded(!unfolded)}><Icon name="gear" />{t("More options")}</button><button type="button" aria-pressed={wide.full} title={wide.full ? t("Back to the tab (Esc)") : t("Fill the whole window")} onClick={() => wide.fill(!wide.full)}><Icon name={wide.full ? "less" : "more"} />{t("Full size")}</button></div>}
          {watching && <div className="fold" hidden={!unfolded}>
            {familyBox}
            <label><span>{t("Interval")}</span><select value={v.every} disabled={!!live} onChange={(e) => set({ every: e.target.value })}><option value="1">{t("Every second")}</option>{[5, 30, 60].map((n) => <option key={n} value={n}>{t("Every {n} seconds", { n })}</option>)}</select></label>
            {v.at === MTR && <label className="check"><input type="checkbox" checked={v.names} disabled={!!live} onChange={(e) => set({ names: e.target.checked })} />{t("Show the names of the steps (asks DNS)")}</label>}
            {v.at === MTR && <label className="check"><input type="checkbox" checked={v.as} disabled={!!live} onChange={(e) => set({ as: e.target.checked })} />{t("Show whose network each step is in, ASN (asks Team Cymru through DNS)")}</label>}
            <label><span>{t("Bytes in each")}</span><input type="number" min={0} max={1472} onInvalid={unfold} value={v.size} placeholder={t("Automatic")} readOnly={!!live} onChange={(e) => set({ size: e.target.value })} /></label>
            <label><span>{t("How many")}</span><select value={v.times} disabled={!!live} onChange={(e) => set({ times: e.target.value })}><option value="0">{t("Until I stop it")}</option>{[10, 100, 1000].map((n) => <option key={n}>{n}</option>)}</select></label>
            {v.at === MTR && <>
              <label><span>{t("Most steps")}</span><input type="number" min={1} max={64} required onInvalid={unfold} value={v.steps} readOnly={!!live} onChange={(e) => set({ steps: e.target.value })} /></label>
              <label className="check"><input type="checkbox" checked={v.more} onChange={(e) => set({ more: e.target.checked })} />{t("Show more numbers")}</label>
              <p className="note">{systemOf(navigator.platform) === "windows" ? t("Windows does not let programs see MPLS labels, so they cannot be shown on this computer.") : t("MPLS labels are shown by themselves at the steps where the routers tell of them.")} {t("For ASN only the first part of public addresses is sent, and never private addresses.")}</p>
            </>}
          </div>}
          {v.at === SPEED && <div className="fold" hidden={!unfolded}>
            {!far && familyBox}
            <label><span>{t("Direction")}</span><select value={v.way} disabled={!!live} onChange={(e) => set({ way: e.target.value as typeof v.way })}><option value="both">{t("Both, one after the other")}</option><option value="up">{t("From here (upload)")}</option><option value="down">{t("To here (download)")}</option></select></label>
            {!begin && <label><span>Port</span><input type="number" min={1} max={65535} required onInvalid={unfold} value={v.port} readOnly={!!live} onChange={(e) => set({ port: e.target.value })} /></label>}
            <label><span>{t("Time for each")}</span><select value={v.seconds} disabled={!!live} onChange={(e) => set({ seconds: e.target.value })}>{[5, 10, 30, 60].map((n) => <option key={n} value={n}>{t("{n} seconds", { n })}</option>)}</select></label>
            <label><span>{t("Connections at once")}</span><select value={v.streams} disabled={!!live} onChange={(e) => set({ streams: e.target.value })}>{[1, 2, 4, 8, 16].map((n) => <option key={n}>{n}</option>)}</select></label>
            {far ? <p className="note">{t("SSH only carries TCP, so UDP cannot be tested through it.")}</p> : <label><span>{t("Kind")}</span><select value={v.udp ? "udp" : ""} disabled={!!live} onChange={(e) => set({ udp: !!e.target.value })}><option value="">{t("Highest speed (TCP)")}</option><option value="udp">{t("Loss at a chosen speed (UDP)")}</option></select></label>}
            {v.udp && !far && <label><span>{t("Speed in Mbit/s")}</span><input type="number" min={1} max={10000} required onInvalid={unfold} value={v.mbits} readOnly={!!live} onChange={(e) => set({ mbits: e.target.value })} /></label>}
          </div>}
          {v.at === PING && <>
            <label><span>{t("How many")}</span><select value={v.count} disabled={!!live} onChange={(e) => set({ count: e.target.value })}><option value="0">{t("Until I stop it")}</option>{[5, 20, 100].map((x) => <option key={x}>{x}</option>)}</select></label>
            <label><span>{t("Bytes in each")}</span><input type="number" min={0} max={65000} value={v.size} placeholder={t("Automatic")} readOnly={!!live} onChange={(e) => set({ size: e.target.value })} /></label>
            {!far && <label className="check"><input type="checkbox" checked={v.whole} disabled={!!live} onChange={(e) => set({ whole: e.target.checked })} />{t("Do not divide the packets (finds the MTU)")}</label>}
          </>}
        </>}
        {!wide && buttons}
      </form>
      {err && (v.at === NET && !asked ? <p className="note" role="status">{err}</p> : <p className="error" role="alert">{err}</p>)}
      {planError && v.at === NET && <p className="error" role="alert">{terr(planError)}</p>}
      <p className="hear" role="status">{!here ? "" : live && v.at !== SPEED ? (v.at === PING && answer ? (silent ? t("No answer") : answer.ms ? t("Answers") : "") : watching ? reached : "") : means.length ? means.join(" ") : speeds.some((x) => x.done) ? speeds.filter((x) => x.done).map((x) => [`${x.back ? t("To here (download)") : t("From here (upload)")}: ${bits(x.bits)}`, ...speedWords(x)].join(". ")).join(". ") : live ? "" : lines.length || records || owner ? t("Finished") : ""}</p>
      {v.at !== DIAG && <div className={`found${v.at === MTR ? " steps-of" : ""}`} aria-busy={!!live && !watching && v.at !== SPEED}>
        {here && from && v.at !== SPEED && (lines.length > 0 || records) && <p className="note">{t("From {name}", { name: from })}</p>}
        {(v.at === PLOT && hop ? means.slice(1) : means).map((x, i) => <p key={i}>{x}</p>)}
        {here && v.at === PING && live && answer && (answer.ms || silent) && <p className={`answer${silent ? " bad" : ""}`}><i className={`dot ${silent ? "closed" : "connected"}`} /><b>{silent ? t("No answer") : t("Answers")}</b> {!silent ? `${answer.ms} ms` : answer.ms && t("last {n} s ago", { n: quiet })}</p>}
        {here && (v.at === PING || v.at === TRACE) && lines.length > 0 && <pre ref={pre} tabIndex={0} aria-label={t("Result")} onScroll={(e) => { const x = e.currentTarget; low.current = x.scrollHeight - x.scrollTop - x.clientHeight < 30; }}>{lines.join("\n")}</pre>}
        {here && v.at === MTR && lines.length > 0 && ran.host !== lines[0] && <p className="note mono">{lines[0]}</p>}
        {here && v.at === MTR && steps.length > 0 && <p className="note">{t("Press a step to see its graph.")}</p>}
        {here && v.at === MTR && steps.length > 0 && <div className="way-side"><Way way={way.current} picked={hop?.hop ?? 0} pick={pick} more={v.more} /></div>}
        {here && watching && hop && <div className="hop-side">
          <div className="hop-top">{v.at === PLOT && <p className="latest"><i className={`dot ${reached === t("No answer") ? "closed" : hop.lost ? "lossy" : live ? "connected" : ""}`} />{live && reached === t("No answer") ? <b className="bad">{t("No answer")}</b> : <b>{hop.last === null ? "–" : `${millis(hop.last)} ms`}</b>} <span>{means[0] ?? (live ? reached : t("Finished"))}{lines.length > 0 && ran.host !== lines[0] && <small className="mono">{lines[0]}</small>}</span></p>}{v.at === MTR && <h3>{t("Step {n}", { n: hop.hop })} {hop.from[0] && <span className="mono">{hop.from[0]}</span>}</h3>}<label><span>{t("Show")}</span><select value={v.span} onChange={(e) => set({ span: e.target.value })}><option value="0">{t("Everything")}</option><option value="5">{t("The last 5 minutes")}</option><option value="60">{t("The last hour")}</option></select></label></div>
          {v.at === PLOT && <HopFacts hop={hop} />}
          <HopPlot live={!!live} hop={hop} span={Number(v.span)} now={now} name={v.at === MTR ? `${t("Step {n}", { n: hop.hop })}. ${t("Answer time")}` : t("Answer time")} />
        </div>}
        {here && v.at === SPEED && [false, true].map((back) => <SpeedResult key={String(back)} back={back} list={speeds.filter((x) => x.back === back)} seconds={ran.count} name={ran.host} />)}
        {here && v.at === PORTS && lines.length > 0 && <><p className="note mono">{lines[0]}</p><table><tbody>{ports.filter((p) => few || p.state !== "closed").map((p) => <tr key={p.port}><td className="mono">{p.port}</td><td>{p.name}</td><td className={p.state}>{states[p.state]}</td><td>{p.state === "open" ? `${p.ms} ms` : ""}</td></tr>)}</tbody></table>{!few && <p className="note">{t("{n} ports are closed.", { n: closed.length })}</p>}</>}
        {here && v.at === DNS && records && <table><tbody>{records.map((r, i) => <tr key={i}><td>{r.type}</td>{r.error ? <td className="blocked">{terr(r.error)}</td> : <td className="mono">{r.value}</td>}</tr>)}</tbody></table>}
        {v.at === NET && !net && !err && <p className="note">{t("Write an address with a length or a mask, such as {a} or {b}. Then you see the network, the addresses in it and how it can be divided.", { a: "10.1.2.0/24", b: "10.1.2.0 255.255.255.0" })}</p>}
        {v.at === NET && net && <><table><tbody>{facts.filter(([, x]) => x).map(([k, x]) => <tr key={k}><th scope="row">{k}</th><td className="mono">{x}</td></tr>)}</tbody></table>
          {net.parts.length > 0 && <><p className="note">{net.parts.length < Number(net.total) ? t("The first {n} of {total} parts:", { n: net.parts.length, total: net.total }) : t("{n} parts:", { n: net.total })}</p><pre tabIndex={0} aria-label={t("Divide into")}>{net.parts.join("\n")}</pre></>}
          {plan && <><h3>{t("Variable-length subnet plan")}</h3><table><thead><tr><th>{t("Request number")}</th><th>{t("Requested hosts")}</th><th>{t("Allocated network")}</th></tr></thead><tbody>{plan.map((x) => <tr key={x.request}><td>{x.request}</td><td>{x.count}</td><td className="mono">{x.prefix}</td></tr>)}</tbody></table><CopyButton text={plan.map((x) => x.prefix).join("\n")} /></>}
        </>}
        {here && v.at === WHO && owner && <>
          <table><tbody>{about.map(([k, x]) => <tr key={k}><th scope="row">{k}</th><td className="mono">{x}</td></tr>)}</tbody></table>
          {owner.asked && <p className="note">{t("{name} has the address {address}. This is who has the address, often a hosting company, and not who has the name.", { name: owner.asked, address: owner.text })}</p>}
          {owner.use && <p className="note">{t("Nobody else was asked, as it is not a public one.")}</p>}
          {unknown && (makers ? <p className="note">{t("The maker is not in the list from {day}.", { day: makers })}</p> : <p className="note">{t("GeekTerm has no list of makers yet. It can be fetched from IEEE, about 5 MB, and is kept on this computer.")}</p>)}
          {unknown && <div className="acts"><button disabled={fetching} onClick={() => void fetchMakers()}>{fetching ? t("Loading…") : makers ? t("Fetch the list again") : t("Fetch the list of makers")}</button></div>}
        </>}
        {live && here && !(watching ? steps.length : v.at === SPEED ? speeds.length : lines.length) && !records && <p className="note" role="status">{t("Loading…")}</p>}
        {v.at !== NET && (!live || other) && !(here && (lines.length || records || owner || speeds.length)) && !err && <div className={wide ? "idle" : undefined}>{wide && <><span className="tile"><Icon name={MEASURES.find((x) => x.at === v.at)?.icon ?? "graph"} /></span><h3>{MEASURES.find((x) => x.at === v.at)?.about()}</h3></>}<p className="note">{v.at === PLOT ? t("Asks a device again and again and draws how long the answers take, so that you can see when the connection is slow or gone. It goes on until you stop it or close this tab, for at most a day.") : v.at === MTR ? t("Asks every step on the way to a device again and again, and shows where packets are lost or slow. It works from this computer. Use it on networks you may examine.") : v.at === SPEED ? speedHelp : v.at === WHO ? t("Shows who has a public address or AS number. It is sent to the internet registry that has it. Private addresses and MAC addresses are looked up on this computer only.") + " " + t("A name is first sent to DNS, to find its address.") : far && (v.at === PING || v.at === TRACE) ? t("The program is run on the server, with the rights of your login there. Use it on networks you may examine.") : far ? t("The server connects, and finds the names. DNS is asked over TCP. Use it on networks you may examine.") : t("The tools work from this computer, not through the jump hosts or proxies of a session. Use them on networks you may examine.")}</p>{wide && !live && !begin && !v.host && known.length > 0 && <div className="actions">{known.slice(0, 6).map((i) => <button key={i.id} title={i.host} onClick={() => { set({ host: i.host }); document.querySelector<HTMLElement>("#measure [data-area]")?.focus(); }}><Icon name="server" />{i.name}</button>)}</div>}</div>}
      </div>}
    </aside>
  );
}
