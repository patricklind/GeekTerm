// Reading configurations at fixed times.
import { Events } from "@wailsio/runtime";
import { useEffect, useState } from "react";
import { api, message, type Folder, type Item, type Schedule, type ScheduleEnd, type ScheduleState } from "./api";
import { locale, t, terr } from "./i18n";
import { folderPaths } from "./logic";
import { Modal, Row } from "./ui";

const when = (s: number) => new Date(s * 1000).toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" });
const WEEK = [1, 2, 3, 4, 5, 6, 0];
const day = (d: number, weekday: "long" | "short") => new Date(2023, 0, 1 + d).toLocaleDateString(locale(), { weekday }); // the first was a Sunday
const daysText = (d: number[]) => (d.length === 7 ? t("Every day") : WEEK.filter((x) => d.includes(x)).map((x) => day(x, "short")).join(", "));

/** One line about how it went. */
export function endText(e: ScheduleEnd): string {
  if (e.error) return `${e.name}: ${terr(e.error)}`;
  return `${e.name}: ${[e.changed > 0 && t("{n} new or changed", { n: e.changed }), e.same > 0 && t("{n} without changes", { n: e.same }), e.failed > 0 && t("{n} failed", { n: e.failed })].filter(Boolean).join(", ")}`;
}

export function SchedulesDialog({ onClose }: { onClose: () => void }) {
  const [list, setList] = useState<ScheduleState[] | null>(null), [folders, setFolders] = useState<Folder[]>([]), [x, setX] = useState<ScheduleState | null>(null), [drop, setDrop] = useState<ScheduleState | null>(null), [err, setErr] = useState("");
  const fail = (e: unknown) => setErr(message(e));
  const load = async () => { setList(await api.schedules()); };
  useEffect(() => {
    load().catch(fail);
    api.tree().then((y) => setFolders(y.folders), fail);
    return Events.On("changed", (e) => { if (e.data === "schedules") load().catch(fail); });
  }, []);
  const go = (f: Promise<void>) => { setErr(""); f.then(load).catch(fail); };
  if (drop) return (
    <Modal key="drop" title={t("Delete the schedule “{name}”?", { name: drop.name })} submit={t("Delete")} danger describe onClose={() => setDrop(null)} onSubmit={async () => { await api.deleteSchedule(drop.id); await load(); setDrop(null); }}>
      <p>{t("The configurations it has saved are kept.")}</p>
    </Modal>
  );
  if (x) return <Editor first={x} folders={folders} onClose={() => setX(null)} onSave={async (y, before) => { await api.saveSchedule(y, before); await load(); setX(null); }} />;
  const paths = folderPaths(folders);
  const what = (s: ScheduleState) => (!s.whole ? s.sessions.map((id) => s.names[id]).filter(Boolean).slice(0, 5).join(", ") + (s.sessions.length > 5 ? ` + ${s.sessions.length - 5}` : "") || t("no sessions are left") : s.folder ? `${t("Folder")}: ${paths.find((p) => p.id === s.folder)?.path ?? t("a folder that is gone")}` : t("All sessions"));
  return (
    <Modal key="list" title={t("Scheduled reading")} onClose={onClose} wide>
      <p className="note">{t("Configurations are read at the times you choose, while GeekTerm is open and not locked. GeekTerm connects by itself, only reads, and disconnects.")}</p>
      {err && <p className="error" role="alert">{err}</p>}
      <ul className="list plans">{list?.map((s) => <li key={s.id}><div><span><b>{s.name}</b><small>{s.at} · {daysText(s.days)} · {what(s)}</small>
        <small role="status">{s.again ? t(s.total === 1 ? "1 did not answer. Tries again {d}" : "{n} did not answer. Tries again {d}", { n: s.total, d: when(s.again) }) : s.running ? t("Reading: {done} of {total}", { done: s.done, total: s.total || "…" }) : s.on ? t("Next: {d}", { d: when(s.next) }) : t("Turned off")}</small></span>
        {s.running ? <button type="button" aria-label={`${t("Stop")}: ${s.name}`} onClick={() => go(api.stopSchedule(s.id))}>{t("Stop")}</button> : <button type="button" aria-label={`${t("Read now")}: ${s.name}`} onClick={() => go(api.runSchedule(s.id))}>{t("Read now")}</button>}
        <button type="button" aria-label={`${t("Edit…")}: ${s.name}`} onClick={() => { setErr(""); setX(s); }}>{t("Edit…")}</button><button type="button" aria-label={`${t("Delete")}: ${s.name}`} onClick={() => { setErr(""); setDrop(s); }}>{t("Delete")}</button></div>
        {(!s.running || s.again > 0) && s.last && <Last s={s} />}</li>)}</ul>
      <button type="button" data-first="" onClick={() => { setErr(""); setX({ id: "", name: "", on: true, at: "02:00", days: [1, 2, 3, 4, 5], late: true, whole: true, folder: "", sessions: [], since: 0, tries: 2, wait: 15, names: {}, next: 0, running: false, done: 0, total: 0, again: 0, last: null }); }}>{t("New schedule")}</button>
    </Modal>
  );
}

function Last({ s }: { s: ScheduleState }) {
  const r = s.last!;
  if (r.missed) return <p className="warn">{t("Missed {d}: GeekTerm was closed or locked.", { d: when(r.due) })}</p>;
  if (r.error) return <p className="error">{when(r.started)}: {terr(r.error)}</p>;
  if (!r.ended) return <p className="warn">{t("Stopped {d}, because GeekTerm was closed.", { d: when(r.started) })}</p>;
  const bad = r.results.filter((x) => x.state === "failed"), n = (st: string[]) => r.results.filter((x) => st.includes(x.state));
  const news = n(["first", "changed"]);
  return <details open={bad.length > 0 && bad.length <= 5}><summary>{when(r.started)}: {endText({ name: "", error: "", changed: news.length, same: n(["same"]).length, failed: bad.length }).slice(2)}</summary>
    <ul>{bad.map((x) => <li key={x.session} className="error"><b>{x.name}</b>: {terr(x.error)}</li>)}{news.map((x) => <li key={x.session}><b>{x.name}</b>: {x.state === "first" ? t("Saved for the first time") : t("Changed, and saved")}</li>)}</ul></details>;
}

function Editor({ first, folders, onSave, onClose }: { first: ScheduleState; folders: Folder[]; onSave: (x: Schedule, before: Schedule) => Promise<void>; onClose: () => void }) {
  const [before] = useState<Schedule>(() => { const { names: _n, next: _x, running: _r, done: _d, total: _t, again: _a, last: _l, ...own } = first; return own; }), [x, setX] = useState(before);
  const [names, setNames] = useState(first.names), [q, setQ] = useState(""), [hits, setHits] = useState<Item[]>([]);
  const up = (p: Partial<Schedule>) => setX((o) => ({ ...o, ...p }));
  useEffect(() => {
    let on = true;
    if (q.trim()) api.search(q).then((r) => { if (on) setHits(r.filter((i) => i.protocol !== "local" && i.protocol !== "serial" && !x.sessions.includes(i.id)).slice(0, 8)); }, () => {}); else setHits([]);
    return () => { on = false; };
  }, [q, x.sessions]);
  return (
    <Modal key="edit" title={x.id ? t("Edit schedule") : t("New schedule")} guard wide onClose={onClose} onSubmit={() => {
      if (!x.days.length) throw new Error("choose at least one day");
      const left = x.sessions.filter((id) => names[id]); // one that is deleted
      if (!x.whole && !left.length) throw new Error("choose at least one session");
      return onSave({ ...x, sessions: left }, before);
    }}>
      <Row label={t("Name")}><input data-first="" required maxLength={64} value={x.name} onChange={(e) => up({ name: e.target.value })} /></Row>
      <Row label={t("Turned on")}><input type="checkbox" checked={x.on} onChange={(e) => up({ on: e.target.checked })} /></Row>
      <Row label={t("Time")}><input type="time" required value={x.at} onChange={(e) => up({ at: e.target.value.slice(0, 5) })} /></Row>
      <div className="field"><span>{t("Days")}</span><div className="days" role="group" aria-label={t("Days")}>{WEEK.map((d) => <label key={d} title={day(d, "long")}><input type="checkbox" aria-label={day(d, "long")} checked={x.days.includes(d)} onChange={(e) => up({ days: e.target.checked ? [...x.days, d] : x.days.filter((y) => y !== d) })} />{day(d, "short")}</label>)}</div></div>
      <Row label={t("Read later if the time was missed")} hint={t("When GeekTerm was closed or locked, it is done as soon as it is open again.")}><input type="checkbox" checked={x.late} onChange={(e) => up({ late: e.target.checked })} /></Row>
      <Row label={t("Try again if equipment does not answer")} hint={t("Only what did not answer is tried again. A login that was refused is not, as that could lock the account.")}><div className="split wideleft">
        <select aria-label={t("How often")} value={x.tries} onChange={(e) => { const n = Number(e.target.value); up({ tries: n, wait: n ? x.wait || 15 : 0 }); }}>{[0, 1, 2, 3, 4, 5].map((n) => <option key={n} value={n}>{n === 0 ? t("Not again") : n === 1 ? t("Once") : t("{n} times", { n })}</option>)}</select>
        {x.tries > 0 && <select aria-label={t("Time between")} value={x.wait} onChange={(e) => up({ wait: Number(e.target.value) })}>{[...new Set([5, 15, 30, 60, 120, x.wait])].sort((a, b) => a - b).map((n) => <option key={n} value={n}>{t("after {n} minutes", { n })}</option>)}</select>}</div></Row>
      <Row label={t("Read from")}><select value={x.whole ? `f${x.folder}` : "chosen"} onChange={(e) => { const v = e.target.value; up(v === "chosen" ? { whole: false } : { whole: true, folder: v.slice(1) }); }}>
        <option value="chosen">{t("The sessions I choose")}</option><option value="f">{t("All sessions")}</option>{folderPaths(folders).map((f) => <option key={f.id} value={`f${f.id}`}>{t("Folder")}: {f.path}</option>)}</select></Row>
      {x.whole ? <p className="note">{t("Sessions that are added later are included. Local terminals and serial ports are left out.")}</p> : <div className="field"><span>{t("Sessions")}</span><div>
        <input value={q} placeholder={t("Search sessions")} aria-label={t("Search sessions")} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter" && q) e.preventDefault(); }} spellCheck={false} autoCapitalize="off" />
        {hits.length > 0 && <div className="pick">{hits.map((h) => <button type="button" key={h.id} onClick={() => { setNames((n) => ({ ...n, [h.id]: h.name })); up({ sessions: [...x.sessions, h.id] }); setQ(""); }}>{h.name} <em>{h.host}</em></button>)}</div>}
        <ul className="chosen">{x.sessions.filter((id) => names[id]).map((id) => <li key={id}>{names[id]} <button type="button" aria-label={`${t("Remove")}: ${names[id]}`} onClick={() => up({ sessions: x.sessions.filter((y) => y !== id) })}>{t("Remove")}</button></li>)}</ul></div></div>}
      <p className="note">{t("Nobody is there to answer, so the login must be saved in a credential profile, and you must have connected once and trusted the server. A password manager must be open, or it may ask on the screen.")}</p>
    </Modal>
  );
}
