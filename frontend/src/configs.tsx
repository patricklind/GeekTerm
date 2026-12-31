// Saved configurations of equipment: a list of devices, their versions, what
// differs between two, and a search through the newest of all.
import { Clipboard, Events } from "@wailsio/runtime";
import { useEffect, useId, useRef, useState } from "react";
import { api, message, type ConfigChange, type ConfigHit, type ConfigVersion, type Device, type Difference, type ScriptEvent } from "./api";
import { has } from "./features";
import { locale, t, terr } from "./i18n";
import { Changes, SendDialog } from "./send";
import { Icon, Modal } from "./ui";

export interface Read { run: string; term: string; state: ScriptEvent["state"]; result: string; error: string }

/** How it goes outlives the panel, as the reading does. */
export function useReads(): [Read[], () => void] {
  const [reads, setReads] = useState<Read[]>([]);
  useEffect(() => Events.On("config", (e) => {
    const x = e.data as ScriptEvent;
    setReads((all) => {
      const old = all.find((r) => r.run === x.run);
      const now: Read = { run: x.run, term: x.term, state: x.state, error: x.error, result: x.line.trim() || old?.result || "" };
      // A new reading of the same terminal takes the place of its old one.
      return old ? all.map((r) => (r === old ? now : r)) : [now, ...all.filter((r) => r.term !== x.term)];
    });
  }), []);
  return [reads, () => setReads((all) => all.filter((r) => r.state === "running"))];
}

/** With seconds when another in the list is from the same minute, or they would look alike. */
const when = (s: number, list: { at: number }[] = []) => new Date(s * 1000).toLocaleString(locale(), { dateStyle: "medium", timeStyle: list.some((x) => x.at !== s && Math.floor(x.at / 60) === Math.floor(s / 60)) ? "medium" : "short" });

type Open = { k: "text"; id: string; name: string; line?: number } | { k: "compare"; a: ConfigVersion; b: ConfigVersion } | { k: "delete"; ids: string[]; name: string; every: boolean } | { k: "send"; term?: string; text?: string } | null;

export function ConfigPanel({ changes, clearChanges, reads, clear, terms, now, say, plan, onClose }: { changes: ConfigChange[]; clearChanges: () => void; plan: () => void; reads: Read[]; clear: () => void; terms: { run: string; title: string }[]; now: string; say: (text: string) => void; onClose: () => void }) {
  const [devices, setDevices] = useState<Device[] | null>(null), [at, setAt] = useState(""), [versions, setVersions] = useState<ConfigVersion[]>([]);
  const [every, setEvery] = useState(false), [q, setQ] = useState(""), [hits, setHits] = useState<{ q: string; list: ConfigHit[]; skipped: string[] } | null>(null);
  const [open, setOpen] = useState<Open>(null), [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  const titles = useRef<Record<string, string>>({}), cur = useRef(at);
  for (const x of terms) titles.current[x.run] = x.title;
  cur.current = at;
  const fail = (e: unknown) => setErr(message(e));
  const show = async (device: string) => {
    setAt(device);
    cur.current = device;
    const l = device ? await api.configVersions(device) : [];
    if (cur.current === device) setVersions(l);
  };
  const load = async () => { setDevices(await api.devices()); await show(cur.current); };
  useEffect(() => {
    load().catch(fail);
    return Events.On("changed", (e) => { if (e.data === "configs") void load().catch(fail); });
  }, []);
  const live = reads.filter((r) => r.state === "running"), to = every ? terms.map((x) => x.run) : now ? [now] : [];
  const take = async () => {
    setErr("");
    setBusy(true);
    try {
      const bad = Object.entries(await api.takeConfigs(to));
      if (bad.length) setErr(bad.map(([id, e]) => `${titles.current[id] ?? id}: ${terr(e)}`).join("\n"));
    } catch (e) { fail(e); } finally { setBusy(false); }
  };
  const find = async () => {
    setErr("");
    if (!q.trim()) return setHits(null);
    setBusy(true);
    try { const x = await api.findInConfigs(q); setHits({ q: q.trim(), list: x.hits, skipped: x.skipped }); } catch (e) { fail(e); } finally { setBusy(false); }
  };
  const results: Record<string, string> = { first: t("Saved for the first time"), changed: t("Changed, and saved"), same: t("No changes") };
  const states = { running: t("Reading…"), done: "", failed: t("Failed"), stopped: t("Stopped") };
  return (
    <aside className="files scripts configs" aria-label={t("Configurations")}>
      <header><strong>{t("Configurations")}</strong><button aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button></header>
      <div className="where"><select data-area="" aria-label={t("Read from")} value={every ? "all" : ""} onChange={(e) => setEvery(e.target.value === "all")}><option value="">{t("This terminal")}</option><option value="all">{t("All connected terminals ({n})", { n: terms.length })}</option></select>
        <button className="primary" disabled={busy || !to.length} title={t("If the session is logged, they are also in the log, which is not encrypted.")} onClick={() => void take()}>{t("Fetch a copy")}</button></div>
      <p className="note why">{t("The copy is kept on this computer. Nothing is saved or changed on the equipment.")}</p>
      <div className="acts"><button disabled={!terms.length} onClick={() => setOpen({ k: "send" })}>{t("Send configuration…")}</button>{has("schedules") && <button onClick={plan}>{t("Scheduled reading…")}</button>}</div>
      {!to.length && !!devices?.length && <p className="note why">{terms.length ? t("The terminal in front is not connected. Choose another one, or all of them.") : t("Connect to the equipment first, and then you can read from it and send to it.")}</p>}
      {err && <p className="error" role="alert">{err.split("\n").map((l, i) => <span key={i}>{l}<br /></span>)}</p>}
      <Changes list={changes} clear={clearChanges} title={(id) => titles.current[id] ?? ""} compare={(c) => setOpen({ k: "compare", a: c.before!, b: c.after! })} again={(term, text) => terms.some((x) => x.run === term) ? () => setOpen({ k: "send", term, text }) : undefined} />
      {reads.length > 0 && <><ul className="runs reads" aria-label={t("Results")}>{reads.map((r) => <li key={r.run}><div className="head"><span><b>{titles.current[r.term] ?? "–"}</b> · {r.state === "done" ? results[r.result] ?? r.result : states[r.state]}</span>{r.state === "running" && <button onClick={() => void api.stopConfigs([r.run])}>{t("Stop")}</button>}</div>
        {r.error && <p className={r.state === "failed" ? "error" : "note"} role="status">{terr(r.error)}</p>}</li>)}</ul>
        <div className="acts">{live.length > 1 && <button onClick={() => void api.stopConfigs(live.map((r) => r.run))}>{t("Stop all")}</button>}<button disabled={live.length === reads.length} onClick={clear}>{t("Clear results")}</button></div></>}
      {!!devices?.length && <form className="where" role="search" onSubmit={(e) => { e.preventDefault(); void find(); }}><input type="search" aria-label={t("Search all configurations")} placeholder={t("Search all configurations")} value={q} spellCheck={false} autoCapitalize="off" onChange={(e) => { setQ(e.target.value); if (!e.target.value) setHits(null); }} /><button disabled={busy || !q.trim()}>{t("Search")}</button></form>}
      {hits ? <div className="found"><div className="acts"><b role="status">{hits.list.length >= 500 ? t("The first 500 lines with “{q}”", { q: hits.q }) : hits.list.length === 1 ? t("1 line with “{q}”", { q: hits.q }) : t("{n} lines with “{q}”", { n: hits.list.length, q: hits.q })}</b><button onClick={() => { setHits(null); setQ(""); }}>{t("Back to the list")}</button></div>
        {hits.skipped.length > 0 && <p className="error" role="alert">{t("Could not be read: {names}", { names: hits.skipped.join(", ") })}</p>}
        <ul>{hits.list.map((h) => <li key={`${h.id} ${h.line}`}><button onClick={() => setOpen({ k: "text", id: h.id, name: h.name, line: h.line })}><b>{h.name}</b>{h.section && <small>{h.section}</small>}<code>{h.text}</code></button></li>)}</ul></div>
        : devices && !devices.length ? <div className="note"><p>{t("Nothing is saved yet. Connect to a switch, router or firewall, and choose Fetch a copy.")}</p><p>{t("A new version is kept when something has changed, and you can see what.")}</p><p>{t("They are encrypted on this computer, since they may hold passwords. The key is in the system's keychain.")} {t("If the session is logged, they are also in the log, which is not encrypted.")}</p></div>
        : <ul className="devices">{devices?.map((d) => <li key={d.device}>
          <button className="device" aria-expanded={at === d.device} onClick={() => void show(at === d.device ? "" : d.device).catch(fail)}><Icon name="chevron" /><b>{d.name}</b><small>{d.host !== d.name && d.host}</small><small title={t("Last read {d}", { d: when(d.seen) })}>{when(d.at)}</small></button>
          {at === d.device && <ul>{versions.map((v, i) => <li key={v.id}><div><span>{when(v.at, versions)}</span><small>{t("{n} lines", { n: v.lines })}{v.seen > v.at && ` · ${t("the same until {d}", { d: when(v.seen) })}`}</small></div>
            {i < versions.length - 1 && <button onClick={() => setOpen({ k: "compare", a: versions[i + 1], b: v })}>{t("See changes")}</button>}
            <button aria-label={`${t("Show")} ${when(v.at, versions)}`} onClick={() => setOpen({ k: "text", id: v.id, name: d.name })}>{t("Show")}</button>
            <button aria-label={`${t("Delete")} ${when(v.at, versions)}`} title={t("Delete")} onClick={() => setOpen({ k: "delete", ids: [v.id], name: `${d.name}, ${when(v.at, versions)}`, every: false })}><Icon name="close" /></button></li>)}
            {versions.length > 0 && <li className="acts"><button onClick={() => setOpen({ k: "compare", a: versions[1] ?? versions[0], b: versions[0] })}>{t("Compare…")}</button><button onClick={() => setOpen({ k: "delete", ids: versions.map((v) => v.id), name: d.name, every: true })}>{t("Delete all versions…")}</button></li>}</ul>}</li>)}</ul>}
      {open?.k === "send" && <SendDialog terms={terms} now={open.term ?? now} first={open.text} failed={setErr} starts={clearChanges} onClose={() => setOpen(null)} />}
      {open?.k === "text" && <TextDialog {...open} say={say} onClose={() => setOpen(null)} />}
      {open?.k === "compare" && <CompareDialog a={open.a} b={open.b} devices={devices ?? []} onClose={() => setOpen(null)} />}
      {open?.k === "delete" && <Modal title={open.every ? t("Delete all saved configurations of {name}?", { name: open.name }) : t("Delete the saved configuration {name}?", { name: open.name })} submit={t("Delete")} danger onClose={() => setOpen(null)} onSubmit={async () => { await api.deleteConfigs(open.ids); setOpen(null); }}><p className="note">{t("This cannot be undone.")}</p></Modal>}
    </aside>
  );
}

function TextDialog({ id, name, line, say, onClose }: { id: string; name: string; line?: number; say: (text: string) => void; onClose: () => void }) {
  const [text, setText] = useState<string | null>(null), [err, setErr] = useState(""), box = useRef<HTMLTextAreaElement>(null);
  const fail = (e: unknown) => setErr(message(e));
  useEffect(() => { api.configText(id).then(setText, fail); }, [id]);
  useEffect(() => {
    const b = box.current;
    if (text === null || !b || !line) return;
    const l = text.split("\n"), from = l.slice(0, line - 1).join("\n").length + (line > 1 ? 1 : 0);
    b.focus();
    b.setSelectionRange(from, from + l[line - 1].length);
    b.scrollTop = Math.max(0, (b.scrollHeight / l.length) * (line - 1) - b.clientHeight / 2);
  }, [text, line]);
  return <Modal title={name} wide className="config" cancel={t("Close")} onClose={onClose}
    extra={<><button type="button" disabled={!text} onClick={() => void Clipboard.SetText(text!).then(() => say(t("Copied")), fail)}>{t("Copy")}</button><button type="button" disabled={text === null} onClick={() => void api.exportConfig(id).then((p) => { if (p) say(`${t("Saved")}: ${p}`); }, fail)}>{t("Save as file…")}</button></>}>
    {err ? <p className="error" role="alert">{err}</p> : <textarea ref={box} data-first="" className="mono" readOnly aria-label={t("Configuration")} value={text ?? ""} spellCheck={false} />}
    <p className="note">{t("A file, and what is copied, is not encrypted. Configurations may hold passwords.")}</p>
  </Modal>;
}

/** A device and one of its versions. */
function Pick({ label, v, devices, set }: { label: string; v: ConfigVersion; devices: Device[]; set: (v: ConfigVersion) => void }) {
  const [list, setList] = useState<ConfigVersion[]>([v]), id = useId();
  useEffect(() => { let on = true; api.configVersions(v.device).then((l) => { if (on) setList(l); }, () => {}); return () => { on = false; }; }, [v.device]);
  return <fieldset className="pick"><legend id={id}>{label}</legend>
    <select aria-label={`${label}: ${t("Equipment")}`} value={v.device} onChange={(e) => void api.configVersions(e.target.value).then((l) => { if (l.length) { setList(l); set(l[0]); } }, () => {})}>{devices.map((d) => <option key={d.device} value={d.device}>{d.name}</option>)}</select>
    <select aria-label={`${label}: ${t("Version")}`} value={v.id} onChange={(e) => { const x = list.find((y) => y.id === e.target.value); if (x) set(x); }}>{(list.some((x) => x.id === v.id) ? list : [v]).map((x) => <option key={x.id} value={x.id}>{when(x.at, list)}</option>)}</select></fieldset>;
}

function CompareDialog({ a: a0, b: b0, devices, onClose }: { a: ConfigVersion; b: ConfigVersion; devices: Device[]; onClose: () => void }) {
  const [a, setA] = useState(a0), [b, setB] = useState(b0), [d, setD] = useState<Difference | null>(null), [err, setErr] = useState("");
  useEffect(() => {
    let on = true;
    setErr("");
    api.compareConfigs(a.id, b.id).then((x) => { if (on) setD(x); }, (e) => { if (on) { setD(null); setErr(message(e)); } });
    return () => { on = false; };
  }, [a.id, b.id]);
  const said = { "-": t("Removed"), "+": t("Added") } as Record<string, string>;
  return <Modal title={t("Compare configurations")} wide className="config" cancel={t("Close")} onClose={onClose}>
    <div className="picks"><Pick label={t("From")} v={a} devices={devices} set={setA} /><Pick label={t("To")} v={b} devices={devices} set={setB} /></div>
    {err && <p className="error" role="alert">{err}</p>}
    {d && <><p role="status">{d.added + d.removed === 0 ? t("There is no difference.") : <><b className="plus">+{d.added}</b> {t("added")} <b className="minus">−{d.removed}</b> {t("removed")}</>} <small className="note">{t("Times and the like, which change by themselves, are left out.")}{(a.kind === "fortios" || b.kind === "fortios") && ` ${t("FortiOS writes passwords and private keys in a new way each time, so a change of them is not seen here.")}`}</small></p>
      {d.rows.length > 0 && <div className="diff mono" tabIndex={0} data-first="" role="region" aria-label={t("Differences")}><table><tbody>{d.rows.map((r, i) => r.op === "@" ? <tr key={i} className="at"><td colSpan={4}>{r.text || "…"}</td></tr>
        : <tr key={i} className={r.op === "+" ? "plus" : r.op === "-" ? "minus" : undefined}><td>{r.a || ""}</td><td>{r.b || ""}</td><td aria-label={said[r.op]}>{r.op === "-" ? "−" : r.op}</td><td>{r.text}</td></tr>)}</tbody></table></div>}
      {d.cut && <p className="note">{t("There are more differences than can be shown here.")}</p>}</>}
  </Modal>;
}
