// Small tools beside the terminal: ping, traceroute, ports, DNS and subnets.
import { Events } from "@wailsio/runtime";
import { useEffect, useRef, useState } from "react";
import { api, message, type DnsRecord, type NetEvent, type NetPort, type Subnet } from "./api";
import { t, terr } from "./i18n";
import { hostOf, pingTime } from "./logic";
import { CopyButton, Icon, Pages } from "./ui";

const LINES = 1000, CLOSED = 20; // that are shown; and closed ports, before they are only counted
const PING = 0, TRACE = 1, PORTS = 2, DNS = 3, NET = 4;
const TOOLS = ["ping", "trace", "ports"] as const;
const TYPES = ["A", "AAAA", "CNAME", "MX", "NS", "TXT", "SRV", "PTR"];
// What was written is kept while the panel is closed.
const wrote = { at: PING, host: "", family: "", count: "0", size: "", whole: false, ports: "22, 23, 80, 443", kind: "", server: "", net: "", split: "", through: false };

const uses = (): Record<string, string> => ({ private: t("Private"), shared: t("Shared by providers (CGNAT)"), loopback: t("This computer itself"), link: t("Only on the same link"), multicast: "Multicast", special: t("Reserved"), public: t("Public"), mixed: t("Several kinds") });

export function NetPanel({ detail, term, title, onClose }: { detail: string; term: string; title: string; onClose: () => void }) {
  const [v, setV] = useState({ ...wrote, host: wrote.host || hostOf(detail) });
  const set = (x: Partial<typeof wrote>) => setV((old) => ({ ...old, ...x }));
  Object.assign(wrote, v);
  const [lines, setLines] = useState<string[]>([]), [ports, setPorts] = useState<NetPort[]>([]), [records, setRecords] = useState<DnsRecord[] | null>(null), [net, setNet] = useState<Subnet | null>(null);
  const [live, setLive] = useState(""), [err, setErr] = useState(""), [of, setOf] = useState(0), [from, setFrom] = useState(""); // of: whose results are shown
  const [answer, setAnswer] = useState<{ ms: string; at: number } | null>(null), [, tick] = useState(0);
  const id = useRef(""), gone = useRef(false), pre = useRef<HTMLPreElement>(null), low = useRef(true);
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
  useEffect(() => {
    if (v.at !== NET) return;
    let on = true;
    if (!v.net.trim()) { setNet(null); setErr(""); return; }
    api.subnet(v.net, Number(v.split.replace("/", "")) || 0).then((x) => { if (on) { setNet(x); setErr(""); } }, (e) => { if (on) { setNet(null); setErr(message(e)); } });
    return () => { on = false; };
  }, [v.at, v.net, v.split]);

  const can = v.at !== NET, far = can && v.through, through = far ? term : "";
  const clear = () => { setErr(""); setAnswer(null); setLines([]); setPorts([]); setRecords(null); low.current = true; };
  const go = async () => {
    if (live) return void api.stopNet(live);
    if (v.at === NET || (far && !term)) return; // never from this computer instead
    clear();
    if (v.at === PING) setAnswer({ ms: "", at: Date.now() }); // so that silence from the start is seen too
    setFrom(far ? title : "");
    setOf(v.at);
    const mine = crypto.randomUUID();
    id.current = mine;
    setLive(mine);
    try {
      if (v.at === DNS) {
        const found = await api.lookup(v.host, v.kind, v.server, through);
        if (id.current === mine) { setRecords(found); over(); }
      } else {
        await api.startNet(mine, { tool: TOOLS[v.at], host: v.host, family: v.family, count: Number(v.count), size: Number(v.size) || 0, whole: v.whole && !far, ports: v.ports, through });
        if (gone.current) void api.stopNet(mine); // the panel was closed meanwhile
      }
    } catch (e) { if (id.current === mine) { setErr(message(e)); over(); } }
  };
  const here = v.at === of && v.at !== NET;
  const closed = ports.filter((p) => p.state === "closed"), few = closed.length <= CLOSED;
  const states = { open: t("Open port"), closed: t("Closed"), silent: t("No answer"), blocked: t("Blocked"), unreachable: t("Cannot be reached"), failed: t("No connection") };
  const facts: [string, string][] = net ? [[t("Network"), net.network], [t("Mask"), net.mask], [t("Wildcard mask"), net.wildcard], [t("First address"), net.first], [t("Last address"), net.last], ["Broadcast", net.broadcast], [t("Usable addresses"), net.hosts], [t("Kind of address"), uses()[net.use]]] : [];
  const text = v.at === NET ? [...facts.filter(([, x]) => x).map((x) => x.join("\t")), ...(net?.parts ?? [])].join("\n")
    : !here ? "" : [...(from ? [t("From {name}", { name: from })] : []), ...lines, ...ports.map((p) => `${p.port}\t${states[p.state]}\t${p.name}`), ...(records ?? []).map((r) => `${r.type}\t${r.error ? terr(r.error) : r.value}`)].join("\n");
  const quiet = answer ? Math.floor((Date.now() - answer.at) / 1000) : 0, silent = quiet >= 3;
  const terminal = hostOf(detail);
  return (
    <aside className="files network" aria-label={t("Network tools")}>
      <header><strong>{t("Network tools")}</strong><button data-area="" aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button></header>
      <Pages tabs={[[PING, "Ping"], [TRACE, t("Route")], [PORTS, t("Ports")], [DNS, "DNS"], [NET, t("Subnet")]]} at={v.at} set={(at) => { setErr(""); set({ at }); }} />
      <form onSubmit={(e) => { e.preventDefault(); void go(); }}>
        {v.at === NET ? <>
          <label><span>{t("Network")}</span><input className="mono" value={v.net} placeholder="10.1.2.0/24" spellCheck={false} onChange={(e) => set({ net: e.target.value })} /></label>
          <label><span>{t("Divide into")}</span><input className="mono" value={v.split} placeholder="/26" onChange={(e) => set({ split: e.target.value })} /></label>
        </> : <>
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
        <div className="acts">{v.at !== NET && (live && of !== DNS ? <button type="submit">{t("Stop")}</button> : <button type="submit" className="primary" disabled={!!live || !v.host.trim() || (far && !term)}>{v.at === DNS ? t("Look up") : t("Start")}</button>)}<CopyButton text={text} disabled={!text} onError={(e) => setErr(message(e))} /></div>
      </form>
      {err && <p className="error" role="alert">{err}</p>}
      <p className="hear" role="status">{!here ? "" : live ? (v.at === PING && answer ? (silent ? t("No answer") : answer.ms ? t("Answers") : "") : "") : lines.length || records ? t("Finished") : ""}</p>
      <div className="found" aria-busy={!!live}>
        {here && from && (lines.length > 0 || records) && <p className="note">{t("From {name}", { name: from })}</p>}
        {here && v.at === PING && live && answer && (answer.ms || silent) && <p className={`answer${silent ? " bad" : ""}`}><i className={`dot ${silent ? "closed" : "connected"}`} /><b>{silent ? t("No answer") : t("Answers")}</b> {!silent ? `${answer.ms} ms` : answer.ms && t("last {n} s ago", { n: quiet })}</p>}
        {here && (v.at === PING || v.at === TRACE) && lines.length > 0 && <pre ref={pre} tabIndex={0} aria-label={t("Result")} onScroll={(e) => { const x = e.currentTarget; low.current = x.scrollHeight - x.scrollTop - x.clientHeight < 30; }}>{lines.join("\n")}</pre>}
        {here && v.at === PORTS && lines.length > 0 && <><p className="note mono">{lines[0]}</p><table><tbody>{ports.filter((p) => few || p.state !== "closed").map((p) => <tr key={p.port}><td className="mono">{p.port}</td><td>{p.name}</td><td className={p.state}>{states[p.state]}</td><td>{p.state === "open" ? `${p.ms} ms` : ""}</td></tr>)}</tbody></table>{!few && <p className="note">{t("{n} ports are closed.", { n: closed.length })}</p>}</>}
        {here && v.at === DNS && records && <table><tbody>{records.map((r, i) => <tr key={i}><td>{r.type}</td>{r.error ? <td className="blocked">{terr(r.error)}</td> : <td className="mono">{r.value}</td>}</tr>)}</tbody></table>}
        {v.at === NET && net && <><table><tbody>{facts.filter(([, x]) => x).map(([k, x]) => <tr key={k}><th scope="row">{k}</th><td className="mono">{x}</td></tr>)}</tbody></table>
          {net.parts.length > 0 && <><p className="note">{net.parts.length < Number(net.total) ? t("The first {n} of {total} parts:", { n: net.parts.length, total: net.total }) : t("{n} parts:", { n: net.total })}</p><pre tabIndex={0} aria-label={t("Divide into")}>{net.parts.join("\n")}</pre></>}</>}
        {live && here && !lines.length && !records && <p className="note" role="status">{t("Loading…")}</p>}
        {v.at !== NET && !live && !(here && (lines.length || records)) && !err && <p className="note">{far && (v.at === PING || v.at === TRACE) ? t("The program is run on the server, with the rights of your login there. Use it on networks you may examine.") : far ? t("The server connects, and finds the names. DNS is asked over TCP. Use it on networks you may examine.") : t("The tools work from this computer, not through the jump hosts or proxies of a session. Use them on networks you may examine.")}</p>}
      </div>
    </aside>
  );
}
