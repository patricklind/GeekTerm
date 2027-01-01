// The file panel: SFTP, or SCP for files whose names are known, over the connection of the terminal in use.
import { Events } from "@wailsio/runtime";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, message, type Entry, type Transfer } from "./api";
import { allow, allows, BITS, placeIn } from "./filelist";
import { locale, t, terr } from "./i18n";
import { bytes, joinPath, parentPath, showHidden } from "./logic";
import { amount, ContextMenu, Icon, usePace, Modal, Row, type MenuAt } from "./ui";

// What a window asks about. It keeps the folder, as another one can come in behind it.
type Ask = { k: "mkdir"; dir: string } | { k: "rename" | "chmod"; dir: string; e: Entry } | { k: "delete"; dir: string; names: string[] } | { k: "scp" } | null;
// Files to send, of which some are on the server already.
type Offer = { pick: string; names: string[]; all: number; within?: boolean; dir: string };
// A press of a key on a button has no place of its own, so a menu goes below the button.
const under = (b: Element) => { const r = b.getBoundingClientRect(); return { clientX: r.left, clientY: r.bottom }; };
const ended = (x: Transfer) => x.state !== "waiting" && x.state !== "running";
// Where each terminal's panel was, for when it is shown again.
const places = new Map<string, string>();
let order = "name"; // as it was chosen last

export function FilesPanel({ term, title, onClose }: { term: string; title: string; onClose: () => void }) {
  const [dir, setDir] = useState(""), [typed, setTyped] = useState(""), [entries, setEntries] = useState<Entry[]>([]), [total, setTotal] = useState(0);
  const [picked, setPicked] = useState<Set<string>>(new Set()), [at, setAt] = useState(0);
  const [busy, setBusy] = useState(true), [err, setErr] = useState(""), [ask, setAsk] = useState<Ask>(null), [menu, setMenu] = useState<MenuAt | null>(null);
  const [jobs, setJobs] = useState<Transfer[]>([]), [hidden, setHidden] = useState(false);
  const [offers, setOffers] = useState<Offer[]>([]); // asked about one by one, when no other window is open
  const [sort, setSort] = useState(order), [find, setFind] = useState("");
  const cut = useRef(false); // there are more than are shown, so the server's side must look for a name
  const turn = useRef(0), list = useRef<HTMLDivElement>(null), anchor = useRef(0), here = useRef(dir);
  here.current = dir;
  const fail = useCallback((e: unknown) => setErr(message(e)), []);

  const looking = useRef({ sort, find });
  looking.current = { sort, find };
  const heading = useRef(["", ""]); // where it is on its way to
  const go = useCallback(async (to: string, select = "") => {
    const n = ++turn.current, { sort } = looking.current;
    heading.current = [to, select];
    setBusy(true); setErr("");
    try {
      const l = await api.files(term, to, sort, "");
      if (n !== turn.current) return;
      setFind(""); cut.current = l.total > l.entries.length;
      setDir(l.path); setTyped(l.path); setEntries(l.entries); setTotal(l.total);
      places.set(term, l.path);
      setPicked(new Set(select ? [select] : []));
      const i = select ? l.entries.filter((e) => hiddenRef.current || !e.name.startsWith(".")).findIndex((e) => e.name === select) : 0;
      setAt(Math.max(0, i)); anchor.current = Math.max(0, i);
    } catch (e) { if (n === turn.current) fail(e); }
    finally { if (n === turn.current) setBusy(false); }
  }, [term, fail]);
  const hiddenRef = useRef(hidden);
  hiddenRef.current = hidden;
  // What the user does meanwhile is kept: what is selected, a path that is being written, and an error.
  const reads = useRef(0);
  const refresh = useCallback(async () => {
    const to = here.current, n = turn.current, k = ++reads.current, { sort, find } = looking.current;
    if (!to) return;
    try {
      const l = await api.files(term, to, sort, cut.current ? find.trim() : "");
      if (n !== turn.current || k !== reads.current || here.current !== to) return;
      if (!find.trim()) cut.current = l.total > l.entries.length;
      const before = shownRef.current, after = seen(l.entries, hiddenRef.current, looking.current.find).map((e) => e.name), left = new Set(l.entries.map((e) => e.name));
      setEntries(l.entries); setTotal(l.total);
      setPicked((p) => new Set([...p].filter((x) => left.has(x))));
      setAt((i) => placeIn(before, after, i)); anchor.current = placeIn(before, after, anchor.current);
    } catch (e) { if (n === turn.current && k === reads.current) fail(e); }
  }, [term, fail]);

  useEffect(() => {
    void go(places.get(term) ?? "");
    api.transfers(term).then(setJobs, fail);
    const off = Events.On("transfer", (e) => {
      const x = e.data as Transfer;
      if (x.term !== term) return;
      setJobs((all) => {
        const i = all.findIndex((j) => j.id === x.id);
        if (i < 0) return [...all, x];
        return ended(all[i]) ? all : all.map((j, k) => (k === i ? x : j));
      });
      if (x.up && ended(x) && x.to === here.current) void refresh();
    });
    return () => { off(); turn.current++; };
  }, [term, go, refresh, fail]);

  const offer = useCallback(async (pick: string, to: string) => {
    if (!pick || !to) return;
    setErr("");
    try {
      const c = await api.compareFiles(term, to, pick);
      if (c.inUse.length) setOffers((all) => [...all, { pick, names: c.inUse, all: c.names.length, within: c.within, dir: to }]);
      else await api.upload(term, to, pick, false);
    } catch (e) { fail(e); }
  }, [term, fail]);
  useEffect(() => Events.On("dropped", (e) => {
    const d = e.data as { term: string; pick: string };
    if (d.term === term && !document.querySelector("dialog[open]")) void offer(d.pick, here.current);
  }), [term, offer]);

  const shown = useMemo(() => seen(entries, hidden, find), [entries, hidden, find]);
  const shownRef = useRef<string[]>([]);
  shownRef.current = shown.map((e) => e.name);
  const later = useRef(0);
  useEffect(() => () => clearTimeout(later.current), []);
  const look = (v: string) => {
    setFind(v); setAt(0); anchor.current = 0;
    clearTimeout(later.current);
    if (cut.current) later.current = window.setTimeout(() => void refresh(), 300);
  };
  const arrange = (v: string) => { order = v; looking.current.sort = v; setSort(v); void (busy ? go(heading.current[0], heading.current[1]) : refresh()); };
  const cur = shown[at];
  const names = shown.filter((e) => picked.has(e.name)).map((e) => e.name);
  const select = (i: number, how: "one" | "add" | "range") => {
    const e = shown[i];
    if (!e) return;
    setAt(i);
    if (how === "range") setPicked(new Set(shown.slice(Math.min(i, anchor.current), Math.max(i, anchor.current) + 1).map((x) => x.name)));
    else {
      anchor.current = i;
      setPicked((p) => { if (how === "one") return new Set([e.name]); const n = new Set(p); if (!n.delete(e.name)) n.add(e.name); return n; });
    }
    list.current?.querySelector(`[data-i="${i}"]`)?.scrollIntoView({ block: "nearest" });
  };
  const get = (n: string[]) => { if (n.length) { setErr(""); api.download(term, dir, n).catch(fail); } };
  const open = (e?: Entry) => { if (e?.dir) void go(joinPath(dir, e.name)); else if (e) get([e.name]); };
  const up = () => { const p = parentPath(dir); if (p !== dir) void go(p, dir.split("/").pop()); };
  // Shows what was done, unless the user has gone to another folder.
  const again = (d: string, select = "") => { if (d !== here.current) return; if (select) void go(d, select); else void refresh(); };
  const choose = (folder: boolean) => api.chooseFiles(folder).then((pick) => offer(pick, dir), fail);
  const key = (e: React.KeyboardEvent) => {
    const step = { ArrowDown: 1, ArrowUp: -1, PageDown: 15, PageUp: -15, Home: -1e9, End: 1e9 }[e.key];
    if (step) select(Math.min(shown.length - 1, Math.max(0, at + step)), e.shiftKey ? "range" : "one");
    else if (e.key === "Enter") open(cur);
    else if (e.key === "Backspace") up();
    else if (e.key === " ") select(at, "add");
    else if (e.key === "a" && (e.metaKey || e.ctrlKey)) setPicked(new Set(shown.map((x) => x.name)));
    else if (e.key === "F2" && cur) setAsk({ k: "rename", dir, e: cur });
    else if (cur && (e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey))) { const r = list.current?.querySelector(`[data-i="${at}"]`)?.getBoundingClientRect(); if (r) rowMenu({ clientX: r.left + 24, clientY: r.bottom }, at); }
    else if (e.key === "Delete" && names.length) setAsk({ k: "delete", dir, names });
    else return;
    e.preventDefault();
  };
  const rowMenu = (ev: { clientX: number; clientY: number }, i: number) => {
    const e = shown[i], all = picked.has(e.name) ? names : [e.name];
    if (!picked.has(e.name)) select(i, "one");
    setMenu({ x: ev.clientX, y: ev.clientY, items: [
      ...(e.dir && all.length === 1 ? [{ label: t("Open"), run: () => open(e) }] : []), { label: t("Download…"), run: () => get(all) }, null,
      { label: t("Rename…"), key: "F2", off: all.length > 1, run: () => setAsk({ k: "rename", dir, e }) }, { label: t("Permissions…"), off: all.length > 1 || e.link, run: () => setAsk({ k: "chmod", dir, e }) }, null,
      { label: t("Delete…"), danger: true, run: () => setAsk({ k: "delete", dir, names: all }) }] });
  };
  // From a button, for those who do not know the right-click or have no such button. It is about all that is chosen.
  const moreMenu = (b: Element) => { const i = cur && picked.has(cur.name) ? at : shown.findIndex((e) => picked.has(e.name)); if (i >= 0) rowMenu(under(b), i); };
  const first = offers[0], answered = () => setOffers((all) => all.filter((x) => x !== first));
  const closeMenu = useCallback(() => setMenu(null), []);
  const running = jobs.some((x) => !ended(x));
  // Shown as waiting at once; what comes after a finished one is ignored otherwise.
  const resume = (x: Transfer) => {
    setErr("");
    setJobs((all) => all.map((j) => (j.id === x.id ? { ...j, state: "waiting", resume: false, error: "" } : j)));
    api.resumeTransfer(term, x.id).catch((e) => { fail(e); api.transfers(term).then(setJobs, fail); });
  };

  return (
    <aside className="files" aria-label={`${t("Files")}: ${title}`} data-file-drop-target="" data-files={term} data-drop={dir ? t("Upload to {dir}", { dir }) : undefined}>
      <header><strong title={title}>{t("Files")} · {title}</strong><button aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button></header>
      <form className="where" onSubmit={(e) => { e.preventDefault(); void go(typed); }}>
        <button type="button" title={t("Folder above")} aria-label={t("Folder above")} disabled={parentPath(dir) === dir} onClick={up}><Icon name="up" /></button>
        <input value={typed} aria-label={t("Folder on the server")} spellCheck={false} autoCapitalize="off" onChange={(e) => setTyped(e.target.value)} />
        <button type="button" title={t("Refresh")} aria-label={t("Refresh")} onClick={() => void go(dir)}><Icon name="refresh" /></button>
      </form>
      <div className="acts">
        <button disabled={!dir} aria-haspopup="menu" onClick={(e) => setMenu({ x: under(e.currentTarget).clientX, y: under(e.currentTarget).clientY, items: [{ label: t("Files…"), run: () => choose(false) }, { label: t("Folder…"), run: () => choose(true) }] })}>{t("Upload")}</button>
        <button disabled={!names.length} onClick={() => get(names)}>{t("Download…")}</button>
        <button disabled={!dir} onClick={() => setAsk({ k: "mkdir", dir })}>{t("New folder")}</button>
        <button disabled={!names.length} aria-haspopup="menu" title={t("Rename, permissions and delete, for what is selected")} onClick={(e) => moreMenu(e.currentTarget)}>{t("More…")}</button>
      </div>
      <div className="where">
        <input type="search" value={find} disabled={!dir} aria-label={t("Find a name in the folder")} placeholder={t("Find a name in the folder")} spellCheck={false} autoCapitalize="off" autoComplete="off" onChange={(e) => look(e.target.value)} onKeyDown={(e) => { if (e.key === "Escape" && find) { e.preventDefault(); e.stopPropagation(); look(""); } }} />
        <select style={{ width: "auto" }} aria-label={t("Order")} value={sort} onChange={(e) => arrange(e.target.value)}><option value="name">{t("By name")}</option><option value="new">{t("Newest first")}</option><option value="large">{t("Largest first")}</option></select>
        <label className="check"><input type="checkbox" checked={hidden} onChange={(e) => { setHidden(e.target.checked); setAt(0); setPicked(new Set()); }} />{t("Hidden")}</label>
        <button type="button" className="link" title={t("Files by their names, for equipment without SFTP")} onClick={() => setAsk({ k: "scp" })}>SCP…</button>
      </div>
      {err && <p className="error" role="alert">{err}</p>}
      {err && !dir && <p className="note scp">{t("If the equipment only has SCP, files can be moved by their names.")}</p>}
      {total > entries.length && <p className="note" role="status">{t("Only {n} of {all} are shown.", { n: entries.length, all: total })}</p>}
      <div className="list" ref={list} data-area="" role="listbox" aria-multiselectable="true" aria-label={dir} aria-busy={busy} tabIndex={0} aria-activedescendant={cur ? `file-${at}` : undefined} onKeyDown={key}>
        {shown.map((e, i) => (
          <div key={e.name} id={`file-${i}`} data-i={i} role="option" aria-selected={picked.has(e.name)} className={`file${i === at ? " at" : ""}`} title={`${e.mode}  ${e.name}`}
            onClick={(ev) => select(i, ev.shiftKey ? "range" : ev.metaKey || ev.ctrlKey ? "add" : "one")} onDoubleClick={() => open(e)} onContextMenu={(ev) => { ev.preventDefault(); ev.stopPropagation(); rowMenu(ev, i); }}>
            <Icon name={e.dir ? "folder" : "file"} /><span>{showHidden(e.name)}{e.link && " ↗"}</span><small>{e.dir ? "" : bytes(e.size)}</small><small>{e.modified ? new Date(e.modified).toLocaleDateString(locale()) : ""}</small></div>))}
        {!busy && !err && !shown.length && <p className="note">{find.trim() ? t("Nothing found") : t("The folder is empty")}</p>}
        {busy && !entries.length && <p className="note">{t("Loading…")}</p>}
      </div>
      {jobs.length > 0 && <div className="jobs" aria-label={t("Transfers")}>
        {[...jobs].reverse().map((x) => <Job key={x.id} x={x} resume={resume} reveal={(x) => { setErr(""); api.showTransfer(x.id).catch(fail); }} />)}
        {jobs.some(ended) && <button onClick={() => api.clearTransfers(term).then(() => { setJobs((a) => a.filter((x) => !ended(x))); if (jobs.some((x) => x.up && x.resume)) void refresh(); }, fail)}>{t("Clear finished")}</button>}
        {running && <small className="note">{t("Transfers stop if the connection is lost, and can go on when it is back.")}</small>}
      </div>}
      {menu && <ContextMenu at={menu} onClose={closeMenu} />}
      {(ask?.k === "mkdir" || ask?.k === "rename") && <NameDialog key={ask.k} title={ask.k === "mkdir" ? t("New folder") : `${t("Rename")}: ${ask.e.name}`}
        label={t("Name")} initial={ask.k === "mkdir" ? "" : ask.e.name} pattern={/^(?!\.\.?$)[^/]+$/}
        onClose={() => setAsk(null)} onSubmit={async (v) => {
          if (ask.k === "mkdir") await api.makeFolder(term, ask.dir, v);
          else if (v !== ask.e.name) await api.renameFile(term, ask.dir, ask.e.name, v);
          setAsk(null); again(ask.dir, v);
        }} />}
      {ask?.k === "chmod" && <PermissionsDialog e={ask.e} onClose={() => setAsk(null)} onSubmit={async (v) => { await api.permissions(term, ask.dir, ask.e.name, parseInt(v, 8)); setAsk(null); again(ask.dir, ask.e.name); }} />}
      {ask?.k === "scp" && <ScpDialog title={title} term={term} onClose={() => setAsk(null)} />}
      {ask?.k === "delete" && <Modal title={ask.names.length === 1 ? t("Delete “{name}”?", { name: ask.names[0] }) : t("Delete {n} files and folders?", { n: ask.names.length })} submit={t("Delete")} danger onClose={() => setAsk(null)}
        onSubmit={async () => { try { await api.deleteFiles(term, ask.dir, ask.names); } finally { again(ask.dir); } setAsk(null); }}>
        <p>{t("They are deleted on {name}, folders with everything in them. This cannot be undone.", { name: title })}</p><p className="mono">{showHidden(ask.dir)}</p><pre>{ask.names.slice(0, 50).map(showHidden).join("\n")}</pre></Modal>}
      {!ask && first && <Modal key={first.pick} title={t("Replace {n} on the server?", { n: first.names.length })} submit={t("Replace")} danger also={first.names.length < first.all || first.within ? t("Send only the new ones") : undefined} onClose={answered}
        onSubmit={async (fresh) => { await (fresh ? api.uploadNew(term, first.dir, first.pick) : api.upload(term, first.dir, first.pick, true)); answered(); }}>
        <p>{t("These are in {dir} already. Files are replaced, and folders are merged.", { dir: first.dir })} {first.within && t("Or send only the files that are not there yet, also those inside the folders.")} {t("If you cancel, nothing is sent.")}</p><pre>{first.names.slice(0, 50).map(showHidden).join("\n")}</pre></Modal>}
    </aside>
  );
}

/** Those that are to be seen: a filter also finds what begins with a dot only when that is shown. */
const seen = (l: Entry[], hidden: boolean, find: string) => { const q = find.trim().toLowerCase(); return l.filter((e) => (hidden || !e.name.startsWith(".")) && e.name.toLowerCase().includes(q)); };

function Job({ x, resume, reveal }: { x: Transfer; resume: (x: Transfer) => void; reveal: (x: Transfer) => void }) {
  const left = usePace(x.done, x.total, x.state === "running");
  const text = { waiting: t("Waiting"), running: "", done: t("Done"), failed: x.resume ? t("Stopped") : t("Failed"), cancelled: t("Cancelled") }[x.state];
  return (
    <div className="job" title={x.to}>
      <span>{x.up ? "↑" : "↓"} {showHidden(x.name)}</span>
      {!ended(x) ? <button aria-label={`${t("Cancel")}: ${x.name}`} title={t("Cancel")} onClick={() => void api.cancelTransfer(x.id)}><Icon name="close" /></button> : <small className={x.state === "failed" ? "error" : ""}>{text}</small>}
      {x.state === "running" && <progress max={Math.max(1, x.total)} value={x.done} aria-label={x.name} />}
      <small>{x.state === "failed" ? terr(x.error) + (x.resume ? ` · ${bytes(x.done)} / ${bytes(x.total)}` : "") : `${text && !ended(x) ? `${text} · ` : ""}${ended(x) ? bytes(x.done) : amount(x.done, x.total, left)}${x.skipped ? ` · ${t("{n} links or special files left out", { n: x.skipped })}` : ""}`}</small>
      {x.resume && <button className="again" title={t("Goes on from where it stopped")} aria-label={`${t("Go on")}: ${x.name}`} onClick={() => resume(x)}>{t("Go on")}</button>}
      {x.state === "done" && !x.up && <button className="again" aria-label={`${t("Show in folder")}: ${x.name}`} onClick={() => reveal(x)}>{t("Show in folder")}</button>}
      <small className="to">→ {showHidden(x.to)}</small>
    </div>
  );
}

function ScpDialog({ title, term, onClose }: { title: string; term: string; onClose: () => void }) {
  const [up, setUp] = useState(false), [path, setPath] = useState("");
  const files = path.split("\n").map((l) => l.trim()).filter(Boolean), to = files[0] ?? "";
  const submit = async () => { if (await (up ? api.putScp(term, to) : api.getScp(term, files))) onClose(); };
  return (
    <Modal title={`SCP: ${title}`} submit={up ? t("Choose files and send…") : t("Download…")} disabled={!files.length || (!up && files.some((f) => /[/:]$/.test(f)))} onClose={onClose} onSubmit={submit}>
      <Row label={t("Direction")}><select value={up ? "up" : ""} onChange={(e) => setUp(!!e.target.value)}><option value="">{t("From the server to this computer")}</option><option value="up">{t("From this computer to the server")}</option></select></Row>
      {up ? <Row label={t("Place on the server")} hint={t("If it ends with / or :, the files keep their names. Several files need that.")}><input data-first="" className="mono" value={to} placeholder="flash:" onChange={(e) => setPath(e.target.value)} spellCheck={false} autoCapitalize="off" /></Row>
        : <Row label={t("Files on the server")} hint={t("One on each line.")}><textarea data-first="" className="mono" rows={4} value={path} placeholder={"flash:/config.text\nflash:/vlan.dat"} onChange={(e) => setPath(e.target.value)} spellCheck={false} autoCapitalize="off" /></Row>}
      {up && <p className="error">{t("A file with the same name is replaced without a question, as SCP cannot tell whether there is one.")}</p>}
    </Modal>
  );
}

function NameDialog({ title, label, initial, pattern, onClose, onSubmit }: { title: string; label: string; initial: string; pattern: RegExp; onClose: () => void; onSubmit: (v: string) => Promise<void> }) {
  const [v, setV] = useState(initial);
  return <Modal title={title} submit={t("Save")} disabled={!pattern.test(v)} onClose={onClose} onSubmit={() => onSubmit(v)}><Row label={label}><input data-first value={v} maxLength={255} spellCheck={false} autoCapitalize="off" onChange={(e) => setV(e.target.value)} /></Row></Modal>;
}

function PermissionsDialog({ e, onClose, onSubmit }: { e: Entry; onClose: () => void; onSubmit: (v: string) => Promise<void> }) {
  const [v, setV] = useState(e.perm), what = [t("Read"), t("Write"), e.dir ? t("Open") : t("Run")];
  return (
    <Modal title={`${t("Permissions")}: ${e.name}`} submit={t("Save")} disabled={!/^[0-7]{3}$/.test(v)} onClose={onClose} onSubmit={() => onSubmit(v)}>
      {[t("Owner"), t("Group"), t("Everyone else")].map((who, i) => <div key={who} className="field" role="group" aria-label={who}><span>{who}</span>
        <div className="days">{BITS.map((bit, k) => <label key={bit}><input type="checkbox" data-first={i || k ? undefined : ""} aria-label={`${who}: ${what[k]}`} checked={allows(v, i, bit)} onChange={(x) => setV(allow(v, i, bit, x.target.checked))} />{what[k]}</label>)}</div></div>)}
      <Row label={t("As a number")} hint={t("The same as above, for those who know it, such as 644.")}><input className="mono" inputMode="numeric" value={v} maxLength={3} spellCheck={false} onChange={(x) => setV(x.target.value)} /></Row>
    </Modal>
  );
}
