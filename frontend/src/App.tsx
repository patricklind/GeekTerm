import { Events, Window } from "@wailsio/runtime";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, message, type Folder, type Item, type Preferences, type Session, type Tree } from "./api";
import { CredentialsDialog, FolderDialog, HostKeysDialog, QuestionDialog, QuickDialog, SessionDialog, SettingsDialog } from "./dialogs";
import { setLanguage, t } from "./i18n";
import { lineCount, measure, panes as leaves, remove, setRatio, split, type Layout } from "./logic";
import { Sidebar } from "./Sidebar";
import { Term, type Question, type Spec, type State } from "./term";
import { ContextMenu, Icon, Logo, Modal, type MenuAt } from "./ui";

interface Pane { id: string; title: string; detail: string; state: State; term: Term }
interface Tab { id: string; layout: Layout; focus: string }
interface Confirm { title: string; body: ReactNode; submit: string; danger?: boolean; run: () => Promise<void> | void; cancel?: () => void }
type Dialog = { k: "session"; v: Session } | { k: "folder"; v: Folder } | { k: "credentials" | "hostkeys" | "settings" | "quick" } | null;

const systemDark = matchMedia("(prefers-color-scheme: dark)");
const newSession = (folderId: string): Session => ({ id: "", folderId, name: "", host: "", protocol: "ssh", favorite: false, description: "", tags: [], meta: {}, settings: {} });
let serial = 0;
const uid = () => `p${++serial}`;

/** Puts a terminal's own element into React's tree without re-creating it. */
function Host({ term, visible }: { term: Term; visible: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => { ref.current!.append(term.el); term.mount(); }, [term]);
  useEffect(() => term.visible(visible), [term, visible]);
  return <div className="xthost" ref={ref} />;
}

export function App({ initial }: { initial: Preferences }) {
  const [prefs, setPrefs] = useState(initial);
  const [osDark, setOsDark] = useState(systemDark.matches);
  const [tree, setTree] = useState<Tree>({ folders: [], rootCount: 0, favorites: [], recent: [] });
  const [version, setVersion] = useState(0);
  const [panes, setPanes] = useState<Record<string, Pane>>({});
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [current, setCurrent] = useState("");
  const [dialog, setDialog] = useState<Dialog>(null);
  const [confirm, setConfirm] = useState<Confirm | null>(null);
  const [asks, setAsks] = useState<{ pane: string; id: number; q: Question }[]>([]);
  const [menu, setMenu] = useState<MenuAt | null>(null);
  const [side, setSide] = useState(() => ({ open: true, width: 260 }));
  const [find, setFind] = useState(false);
  const [toast, setToast] = useState<{ text: string; error: boolean } | null>(null);
  const search = useRef<HTMLInputElement>(null);
  const work = useRef<HTMLDivElement>(null);

  const isDark = prefs.theme === "dark" || (prefs.theme === "system" && osDark);
  setLanguage(prefs.language);
  const live = useRef({ panes, tabs, current, prefs, isDark });
  live.current = { panes, tabs, current, prefs, isDark };

  const say = useCallback((text: string, error = false) => setToast({ text, error }), []);
  const fail = useCallback((e: unknown) => say(message(e), true), [say]);
  useEffect(() => { if (toast && !toast.error) { const h = setTimeout(() => setToast(null), 4000); return () => clearTimeout(h); } }, [toast]);

  const reload = useCallback(() => api.tree().then((x) => { setTree(x); setVersion((v) => v + 1); }, fail), [fail]);
  useEffect(() => {
    void reload();
    const off = Events.On("changed", (e) => {
      if (e.data === "sessions") void reload();
      if (e.data === "preferences") api.preferences().then(setPrefs, fail);
    });
    const os = () => setOsDark(systemDark.matches);
    systemDark.addEventListener("change", os);
    return () => { off(); systemDark.removeEventListener("change", os); };
  }, [reload, fail]);
  useEffect(() => {
    document.documentElement.dataset.theme = isDark ? "dark" : "light";
    for (const p of Object.values(live.current.panes)) p.term.apply(prefs, isDark);
  }, [prefs, isDark]);

  // ---- panes and tabs ----
  const create = (spec: Spec, title: string, detail: string): Pane => {
    const id = uid();
    const patch = (x: Partial<Pane>) => setPanes((all) => (all[id] ? { ...all, [id]: { ...all[id], ...x } } : all));
    const term: Term = new Term(spec, live.current.prefs, live.current.isDark, {
      state: (state) => {
        patch({ state });
        if (state !== "connecting") setAsks((a) => a.filter((x) => x.pane !== id));
        if (state === "connected" && "sessionId" in spec) void reload();
      },
      question: (qid, q) => setAsks((a) => [...a, { pane: id, id: qid, q }]),
      confirmPaste: (text) => new Promise((ok) => {
        const n = lineCount(text);
        setConfirm({ title: t("Paste {n} lines?", { n }), submit: t("Paste"), run: () => { ok(true); }, cancel: () => ok(false),
          body: <><p>{t("Each line runs as soon as it is pasted.")}</p><pre>{text.length > 4000 ? `${text.slice(0, 4000)}…` : text}</pre></> });
      }),
      link: (url) => setConfirm({ title: t("Open link?"), submit: t("Open"), body: <p className="mono finger">{url}</p>, run: () => api.openURL(url) }),
      focus: () => setTabs((all) => all.map((x) => (x.focus !== id && leaves(x.layout).includes(id) ? { ...x, focus: id } : x))),
    });
    return { id, title, detail, state: "connecting", term };
  };
  const addTab = (p: Pane) => {
    setPanes((all) => ({ ...all, [p.id]: p }));
    setTabs((all) => [...all, { id: p.id, layout: { pane: p.id }, focus: p.id }]);
    setCurrent(p.id);
  };
  const openItems = (items: Item[]) => {
    for (const i of items) addTab(create({ sessionId: i.id }, i.name, i.host));
  };
  const openLocal = () => addTab(create({ local: true }, t("Local terminal"), ""));
  const active = () => {
    const l = live.current, tab = l.tabs.find((x) => x.id === l.current);
    return { tab, pane: tab && l.panes[tab.focus] };
  };
  const splitPane = (dir: "row" | "col") => {
    const { tab, pane } = active();
    if (!tab || !pane) return openLocal();
    const p = create(pane.term.spec, pane.title, pane.detail);
    setPanes((all) => ({ ...all, [p.id]: p }));
    setTabs((all) => all.map((x) => (x.id === tab.id ? { ...x, layout: split(x.layout, pane.id, p.id, dir), focus: p.id } : x)));
  };
  const drop = (id: string) => {
    const l = live.current;
    l.panes[id]?.term.dispose();
    setPanes(({ [id]: _, ...rest }) => rest);
    setAsks((a) => a.filter((x) => x.pane !== id));
    const i = l.tabs.findIndex((x) => leaves(x.layout).includes(id));
    if (i < 0) return;
    const layout = remove(l.tabs[i].layout, id);
    if (layout) {
      const rest = leaves(layout);
      setTabs((all) => all.map((x, k) => (k === i ? { ...x, layout, focus: rest.includes(x.focus) ? x.focus : rest[0] } : x)));
    } else {
      setTabs((all) => all.filter((_, k) => k !== i));
      if (l.current === l.tabs[i].id) setCurrent((l.tabs[i + 1] ?? l.tabs[i - 1])?.id ?? "");
    }
  };
  const close = (id: string) => {
    const p = live.current.panes[id];
    if (!p) return;
    if (p.state === "connected") setConfirm({ title: t("Close terminal"), submit: t("Close"), body: <p>{t("Close “{name}”? The connection will be dropped.", { name: p.title })}</p>, run: () => drop(id) });
    else drop(id);
  };

  // Keyboard focus follows the active pane.
  const tab = tabs.find((x) => x.id === current);
  const busy = !!dialog || !!confirm || asks.length > 0;
  useEffect(() => { if (tab && !busy && !find) live.current.panes[tab.focus]?.term.focus(); }, [current, tab?.focus, busy, find]);

  // ---- menu commands ----
  const run = (a: string) => {
    if (document.querySelector("dialog[open]")) return;
    const { tab, pane } = active();
    const step = (n: number) => { const l = live.current; const i = l.tabs.findIndex((x) => x.id === l.current); if (l.tabs.length) setCurrent(l.tabs[(i + n + l.tabs.length) % l.tabs.length].id); };
    const zoom = (n: number) => { const p = live.current.prefs; api.savePreferences({ ...p, fontSize: Math.min(72, Math.max(6, p.fontSize + n)) }).catch(fail); };
    switch (a) {
      case "new-session": return setDialog({ k: "session", v: newSession("") });
      case "quick": case "credentials": case "hostkeys": case "settings": return setDialog({ k: a });
      case "local": return openLocal();
      case "backup": return void api.backup().then((p) => p && say(`${t("Backup saved")}: ${p}`), fail);
      case "close": return tab ? close(tab.focus) : void Window.Close();
      case "find": return setFind(!!pane);
      case "clear": return pane?.term.xterm.clear();
      case "reconnect": return pane?.term.reconnect();
      case "split-right": return splitPane("row");
      case "split-down": return splitPane("col");
      case "next-pane": if (tab) { const l = leaves(tab.layout); pane?.term && live.current.panes[l[(l.indexOf(tab.focus) + 1) % l.length]]?.term.focus(); } return;
      case "sidebar": return setSide((s) => ({ ...s, open: !s.open }));
      case "search": setSide((s) => ({ ...s, open: true })); return void setTimeout(() => search.current?.select(), 0);
      case "next-tab": return step(1);
      case "prev-tab": return step(-1);
      case "zoom-in": return zoom(1);
      case "zoom-out": return zoom(-1);
    }
  };
  const runRef = useRef(run);
  runRef.current = run;
  useEffect(() => {
    // Events reach every window; only the one the menu was used in may act.
    const me = Window.Name();
    return Events.On("menu", (e) => { void me.then((n) => { if (!e.sender || e.sender === n) runRef.current(e.data as string); }); });
  }, []);

  const act = useMemo(() => ({
    open: (i: Item[]) => openItems(i),
    editSession: (id: string | null, folderId: string) => { if (id) api.session(id).then((v) => setDialog({ k: "session", v }), fail); else setDialog({ k: "session", v: newSession(folderId) }); },
    editFolder: (f: Folder | null, parentId: string) => setDialog({ k: "folder", v: f ?? { id: "", parentId, name: "", settings: {}, sessionCount: 0 } }),
    deleteSessions: (i: Item[]) => setConfirm({ title: i.length === 1 ? t("Delete the session “{name}”?", { name: i[0].name }) : t("Delete {n} sessions?", { n: i.length }), submit: t("Delete"), danger: true, body: <p>{t("This cannot be undone.")}</p>, run: () => api.deleteSessions(i.map((x) => x.id)) }),
    deleteFolder: (f: Folder) => setTree((tr) => {
      const inside = (id: string): number => tr.folders.filter((x) => x.parentId === id).reduce((n, x) => n + inside(x.id), tr.folders.find((x) => x.id === id)?.sessionCount ?? 0);
      const n = inside(f.id);
      queueMicrotask(() => setConfirm({ title: t("Delete the folder “{name}” with everything in it?", { name: f.name }), submit: t("Delete"), danger: true, body: <p>{t("{n} sessions will be deleted.", { n })} {t("This cannot be undone.")}</p>, run: () => api.deleteFolder(f.id) }));
      return tr;
    }),
    menu: setMenu, error: fail,
  }), [fail]);

  const resizeSide = (e: React.PointerEvent) => {
    const x0 = e.clientX, w0 = side.width, el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    const move = (ev: Event) => setSide((s) => ({ ...s, width: Math.min(560, Math.max(180, w0 + (ev as PointerEvent).clientX - x0)) }));
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", () => el.removeEventListener("pointermove", move), { once: true });
  };
  const dragDivider = (e: React.PointerEvent, path: string, dir: "row" | "col", start: number, span: number) => {
    const box = work.current!.getBoundingClientRect(), el = e.currentTarget, id = current;
    el.setPointerCapture(e.pointerId);
    const move = (ev: Event) => {
      const p = ev as PointerEvent;
      const at = dir === "row" ? (p.clientX - box.left) / box.width : (p.clientY - box.top) / box.height;
      setTabs((all) => all.map((x) => (x.id === id ? { ...x, layout: setRatio(x.layout, path, (at - start) / span) } : x)));
    };
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", () => el.removeEventListener("pointermove", move), { once: true });
  };
  const paneMenu = (e: React.MouseEvent, p: Pane) => {
    e.preventDefault();
    setMenu({ x: e.clientX, y: e.clientY, items: [
      { label: t("Copy"), off: !p.term.xterm.hasSelection(), run: () => p.term.copy() }, { label: t("Paste"), run: () => p.term.pasteClipboard().catch(fail) }, { label: t("Clear"), run: () => p.term.xterm.clear() }, null,
      { label: t("Split right"), run: () => splitPane("row") }, { label: t("Split down"), run: () => splitPane("col") }, null, { label: t("Close terminal"), run: () => close(p.id) }] });
  };

  const layouts = useMemo(() => tabs.map((x) => ({ id: x.id, ...measure(x.layout) })), [tabs]);
  const pane = tab && panes[tab.focus];
  const pct = (n: number) => `${n * 100}%`;
  const stateText = { connecting: t("Connecting"), connected: t("Connected"), closed: t("Disconnected") };
  const ask = asks[0];
  return (
    <div className="app">
      <header className="toolbar">
        <button title={t("Toggle session list")} aria-label={t("Toggle session list")} aria-pressed={side.open} onClick={() => run("sidebar")}><Icon name="sidebar" /></button>
        <button onClick={() => run("new-session")}><Icon name="plus" />{t("New session")}</button>
        <button onClick={() => act.editFolder(null, "")}><Icon name="folder" />{t("New folder")}</button>
        <button onClick={() => run("quick")}><Icon name="bolt" />{t("Quick connect")}</button>
        <button onClick={openLocal}><Icon name="terminal" />{t("Local terminal")}</button>
        <span className="grow" />
        <button disabled={!pane} title={t("Split right")} aria-label={t("Split right")} onClick={() => run("split-right")}><Icon name="right" /></button>
        <button disabled={!pane} title={t("Split down")} aria-label={t("Split down")} onClick={() => run("split-down")}><Icon name="down" /></button>
      </header>
      <main>
        {side.open && <><div className="side" style={{ width: side.width }}><Sidebar tree={tree} version={version} act={act} searchRef={search} /></div><div className="grip" onPointerDown={resizeSide} /></>}
        <section className="work">
          {tabs.length > 0 && <div className="tabbar" role="tablist">{tabs.map((x) => {
            const p = panes[x.focus], n = leaves(x.layout).length;
            return p && <div key={x.id} role="tab" tabIndex={0} aria-selected={x.id === current} className={`tab${x.id === current ? " on" : ""}`} title={p.detail || p.title}
              onClick={() => setCurrent(x.id)} onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && setCurrent(x.id)} onAuxClick={(e) => e.button === 1 && close(x.focus)}>
              <i className={`dot ${p.state}`} aria-label={stateText[p.state]} /><span>{p.title}</span>{n > 1 && <small>{n}</small>}
              <button aria-label={t("Close terminal")} onClick={(e) => { e.stopPropagation(); close(x.focus); }}><Icon name="close" /></button></div>;
          })}</div>}
          <div className="panes" ref={work}>
            {layouts.flatMap((l) => Object.entries(l.rects).map(([id, r]) => {
              const p = panes[id], on = l.id === current, many = Object.keys(l.rects).length > 1;
              return p && <div key={id} className={`pane${many && tab?.focus === id ? " focus" : ""}${many ? " many" : ""}`} hidden={!on} onContextMenu={(e) => paneMenu(e, p)}
                style={{ left: pct(r.x), top: pct(r.y), width: pct(r.w), height: pct(r.h) }}><Host term={p.term} visible={on} /></div>;
            }))}
            {layouts.find((l) => l.id === current)?.dividers.map((d) => <div key={d.path || "root"} className={`divider ${d.dir}`} style={{ left: pct(d.x), top: pct(d.y), width: d.w ? pct(d.w) : undefined, height: d.h ? pct(d.h) : undefined }} onPointerDown={(e) => dragDivider(e, d.path, d.dir, d.start, d.span)} />)}
            {!tabs.length && <div className="empty"><Logo /><p>{t("Create a session or connect directly to a host.")}</p>
              <div><button className="primary" onClick={() => run("new-session")}>{t("New session")}</button><button onClick={() => run("quick")}>{t("Quick connect")}</button></div></div>}
            {find && pane && <FindBar key={pane.id} term={pane.term} onClose={() => setFind(false)} />}
          </div>
        </section>
      </main>
      <footer className="status"><span>{pane ? <><i className={`dot ${pane.state}`} />{stateText[pane.state]}</> : "GeekTerm"}</span>{pane && <span>{pane.title}{pane.detail && pane.detail !== pane.title ? ` · ${pane.detail}` : ""}</span>}<span className="grow" />{pane && <span>UTF-8 · xterm</span>}</footer>
      {toast && <div className={`toast${toast.error ? " bad" : ""}`} role={toast.error ? "alert" : "status"}><span>{toast.text}</span><button aria-label={t("Close")} onClick={() => setToast(null)}><Icon name="close" /></button></div>}
      {menu && <ContextMenu at={menu} onClose={() => setMenu(null)} />}
      {dialog?.k === "session" && <SessionDialog initial={dialog.v} folders={tree.folders} onClose={() => setDialog(null)} />}
      {dialog?.k === "folder" && <FolderDialog initial={dialog.v} folders={tree.folders} onClose={() => setDialog(null)} />}
      {dialog?.k === "credentials" && <CredentialsDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "hostkeys" && <HostKeysDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "settings" && <SettingsDialog prefs={prefs} onClose={() => setDialog(null)} />}
      {dialog?.k === "quick" && <QuickDialog onClose={() => setDialog(null)} onConnect={(q) => addTab(create({ quick: q }, q.host, q.user ? `${q.user}@${q.host}` : ""))} />}
      {ask && <QuestionDialog key={`${ask.pane}:${ask.id}`} q={ask.q} reply={(ok, v) => { panes[ask.pane]?.term.reply(ask.id, ok, v); setAsks((a) => a.filter((x) => x !== ask)); }} />}
      {confirm && <Modal key={confirm.title} title={confirm.title} submit={confirm.submit} danger={confirm.danger} onClose={() => { confirm.cancel?.(); setConfirm(null); }} onSubmit={async () => { await confirm.run(); setConfirm(null); }}>{confirm.body}</Modal>}
    </div>
  );
}

function FindBar({ term, onClose }: { term: Term; onClose: () => void }) {
  const [q, setQ] = useState(""), [regex, setRegex] = useState(false), [bad, setBad] = useState(false);
  const go = (back: boolean, text = q, re = regex) => {
    if (re) { try { new RegExp(text); } catch { return setBad(true); } }
    const o = { regex: re };
    setBad(!!text && !(back ? term.search.findPrevious(text, o) : term.search.findNext(text, o)));
  };
  useEffect(() => () => term.search.clearDecorations(), [term]);
  return (
    <div className="find" role="search" onKeyDown={(e) => { if (e.key === "Escape") onClose(); if (e.key === "Enter") go(!e.shiftKey); }}>
      <input autoFocus value={q} className={bad ? "bad" : ""} aria-invalid={bad} aria-label={t("Find")} placeholder={t("Find")} spellCheck={false} onChange={(e) => { setQ(e.target.value); go(true, e.target.value); }} />
      <button aria-pressed={regex} title={t("Regular expression")} aria-label={t("Regular expression")} onClick={() => { setRegex(!regex); go(true, q, !regex); }}>.*</button>
      <button onClick={() => go(true)}>{t("Previous")}</button><button onClick={() => go(false)}>{t("Next")}</button><button aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button>
    </div>
  );
}
