import { Clipboard, Events, Window } from "@wailsio/runtime";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, message, type Command, type Equipment, type Folder, type Highlight, type Item, type KeyMap, type Move, type Opening, type Preferences, type Preview, type ScheduleEnd, type ScriptEvent, type Session, type Transfer, type Tree, type LockState, type OwnScheme, type UpdateState } from "./api";
import { KeysDialog } from "./keys";
import { charsetName, CredentialsDialog, FolderDialog, QuestionDialog, QuickDialog, SessionDialog, SeveralDialog } from "./dialogs";
import { SettingsDialog } from "./settings";
import { SchemesDialog } from "./schemes-dialog";
import { HostKeysDialog } from "./hostkeys";
import { StartupDialog } from "./startup";
import { ProxiesDialog } from "./proxies";
import { InventoryDialog } from "./inventory";
import { endText, SchedulesDialog } from "./schedules";
import { LockDialog } from "./lock";
import { setOwn, themeOf } from "./schemes";
import { isShut, useShut } from "./shut";
import { type Offer, CommandBar, CommandsDialog, FillDialog, HighlightDialog, type Scope } from "./commands";
import { SCRIPT, USUAL, isAction, LayoutsDialog, MappingDialog, OpenDialog, Scratchpad, type Act } from "./desk";
import { FilesPanel } from "./files";
import { MoveDialog, MoveStrip, OfferStrip, TftpDialog, TftpSign, useMoves, useTftp } from "./moves";
import { NetPanel } from "./nettools";
import { UpdateDialog } from "./update";
import { SaveTemplateDialog, TemplatesDialog } from "./templates";
import { Palette } from "./palette";
import { setLanguage, t, terr } from "./i18n";
import { cleanPaste, fill, isRisky, keyOf, lineCount, literal, measure, panes as leaves, readLayout, remove, saveLayout, setRatio, showHidden, split, unescape, variables, type Layout, type Quick } from "./logic";
import { onSlowRule, setRules } from "./highlight";
import { Sidebar } from "./Sidebar";
import { ConfigPanel, useReads } from "./configs";
import { useChanges } from "./send";
import { ScriptsPanel, useRuns } from "./scripts";
import { Term, type LogState, type Mark, type Question, type Spec, type State } from "./term";
import { ImportDialog } from "./transfer";
import { ContextMenu, Icon, keep, kept, Logo, Modal, Splitter, type MenuAt } from "./ui";

interface Pane { id: string; title: string; detail: string; state: State; term: Term; plain: boolean; log: LogState; files: string; run: string; again: boolean; mark: Mark; offer: "" | "send" | "receive"; scheme: string; kind: string; keys: KeyMap[]; charset: string }
interface Tab { id: string; layout: Layout; focus: string }
interface Confirm { title: string; body: ReactNode; submit: string; danger?: boolean; run: () => Promise<void> | void; cancel?: () => void }
type Dock = "" | "files" | "scratchpad" | "scripts" | "configs" | "network";
type Dialog = { k: "session"; v: Session; page?: number; from?: string } | { k: "folder"; v: Folder } | { k: "import"; v: Preview } | { k: "template"; v: Session } | { k: "several"; v: Item[]; done: () => void } | { k: "fill"; v: Command; scope: Scope } | { k: "credentials" | "keys" | "startup" | "hostkeys" | "proxies" | "inventory" | "schedules" | "settings" | "quick" | "commands" | "highlight" | "layouts" | "open-list" | "key-map" | "palette" | "tftp" | "update" | "templates" } | { k: "modem"; pane: Pane } | { k: "lock"; v: LockState } | { k: "schemes"; v: OwnScheme[] } | null;

const systemDark = matchMedia("(prefers-color-scheme: dark)");
const newSession = (folderId: string): Session => ({ id: "", folderId, name: "", host: "", protocol: "ssh", favorite: false, description: "", tags: [], meta: {}, settings: {} });
let serial = 0;
const mac = navigator.platform.startsWith("Mac");
const isPlain = (protocol: string) => protocol === "telnet" || protocol === "tcp";
const clampDock = (n: number) => Math.min(800, Math.max(260, n));
const uid = () => `p${++serial}`;

function targets(tabs: Tab[], panes: Record<string, Pane>, tab: Tab, scope: Scope): Pane[] {
  const ids = scope === "pane" ? [tab.focus] : (scope === "tab" ? [tab] : tabs).flatMap((x) => leaves(x.layout));
  return ids.map((id) => panes[id]).filter((p) => p?.state === "connected");
}

/** Puts a terminal's own element into React's tree without re-creating it. */
function Host({ term, visible }: { term: Term; visible: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => { ref.current!.append(term.el); term.mount(); }, [term]);
  useEffect(() => term.visible(visible), [term, visible]);
  return <div className="xthost" ref={ref} />;
}

export function App({ initial }: { initial: Preferences }) {
  const [saved, setPrefs] = useState(initial), [preview, setPreview] = useState<Partial<Preferences> | null>(null);
  const prefs = useMemo(() => ({ ...saved, ...preview }), [saved, preview]);
  const [osDark, setOsDark] = useState(systemDark.matches);
  const [tree, setTree] = useState<Tree>({ folders: [], rootCount: 0, favorites: [], recent: [] });
  const [version, setVersion] = useState(0);
  const [panes, setPanes] = useState<Record<string, Pane>>({});
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [current, setCurrent] = useState("");
  const [dialog, setDialog] = useState<Dialog>(null);
  const [confirm, setConfirm] = useState<Confirm | null>(null);
  const [asks, setAsks] = useState<{ pane: string; id: number; q: Question }[]>([]);
  const [commands, setCommands] = useState<Command[]>([]);
  const [gear, setGear] = useState<Equipment[]>([]);
  const [owned, setOwned] = useState(0); // counts changes to the user's own colours
  const shut = useShut();
  const [menu, setMenu] = useState<MenuAt | null>(null);
  const [side, setSide] = useState(() => kept("side", { open: true, width: 260 }));
  useEffect(() => keep("side", side), [side]);
  // One panel at a time, or there would be no room for the terminal.
  const [dock, setDock] = useState<Dock>(""), [dockWidth, setDockWidth] = useState(() => kept("dock", 360));
  useEffect(() => keep("dock", dockWidth), [dockWidth]);
  const files = dock === "files", pad = dock === "scratchpad", scripts = dock === "scripts", configs = dock === "configs", network = dock === "network";
  const [runs, clearRuns] = useRuns(), [reads, clearReads] = useReads(), [changes, clearChanges] = useChanges();
  const [marked, setMarked] = useState<Highlight[]>([]); // until the window closes
  const keys = useRef<KeyMap[]>([]);
  const [keyList, setKeyList] = useState<KeyMap[]>([]);
  keys.current = keyList;
  const [find, setFind] = useState(0); // counts requests; 0 is closed
  const [toasts, setToasts] = useState<{ id: number; text: string; error: boolean; n: number }[]>([]);
  const [spoken, setSpoken] = useState(""); // for screen readers
  const search = useRef<HTMLInputElement>(null);
  const work = useRef<HTMLDivElement>(null);

  const isDark = prefs.theme === "dark" || (prefs.theme === "system" && osDark);
  setLanguage(prefs.language);
  const [renewal, setRenewal] = useState<UpdateState | null>(null); // a new version of GeekTerm
  const live = useRef({ panes, tabs, current, prefs, isDark, tree, files });
  live.current = { panes, tabs, current, prefs, isDark, tree, files };

  // An error stays until it is closed; the rest go by themselves.
  const unsay = useCallback((id: number) => setToasts((all) => all.filter((x) => x.id !== id)), []);
  const say = useCallback((text: string, error = false) => {
    const id = ++serial;
    setToasts((all) => {
      const same = all.find((x) => x.text === text && x.error === error);
      const next = [...all.filter((x) => x !== same), { id, text, error, n: (same?.n ?? 0) + 1 }];
      while (next.length > 4) next.splice(Math.max(0, next.findIndex((x) => !x.error)), 1);
      return next;
    });
    if (!error) setTimeout(() => unsay(id), 5000);
  }, [unsay]);
  const fail = useCallback((e: unknown) => say(message(e), true), [say]);

  const reload = useCallback(() => api.tree().then((x) => { setTree(x); setVersion((v) => v + 1); }, fail), [fail]);
  useEffect(() => {
    const load = () => api.commands().then(setCommands, fail);
    void reload();
    const loadKeys = () => api.keys().then(setKeyList, fail);
    void load();
    void loadKeys();
    api.equipment().then(setGear, fail);
    const off = Events.On("changed", (e) => {
      if (e.data === "sessions") void reload();
      if (e.data === "commands") void load();
      if (e.data === "keys") void loadKeys();
      if (e.data === "schemes") api.schemes().then((l) => { setOwn(l); setOwned((n) => n + 1); }, fail);
      if (e.data === "preferences") api.preferences().then(setPrefs, fail);
    });
    api.update().then(setRenewal, fail);
    const news = Events.On("update", (e) => setRenewal(e.data as UpdateState));
    const ran = Events.On("schedule", (e) => { const x = e.data as ScheduleEnd; say(endText(x), !!x.error || x.failed > 0); });
    const os = () => setOsDark(systemDark.matches);
    systemDark.addEventListener("change", os);
    return () => { off(); ran(); news(); systemDark.removeEventListener("change", os); };
  }, [reload, fail, say]);
  useEffect(() => {
    // Marked texts work without the user's own rules.
    setRules([...marked, ...(prefs.highlight ? prefs.highlights : [])], prefs.highlight ? Object.fromEntries(gear.map((k) => [k.id, k.marks])) : {});
    const root = document.documentElement, colours = themeOf(prefs, isDark);
    root.dataset.theme = isDark ? "dark" : "light";
    root.style.setProperty("--term", colours.background);
    root.style.setProperty("--term-text", colours.foreground);
    for (const p of Object.values(live.current.panes)) p.term.apply(prefs, isDark);
  }, [prefs, isDark, marked, owned, gear]);

  useEffect(() => { void Window.SetZoom(prefs.uiSize / 100).catch(() => {}); }, [prefs.uiSize]);

  // Saved as off, or the same rule would strike again at the next start.
  useEffect(() => onSlowRule(() => {
    say(t("Highlighting was turned off because a rule is too slow."), true);
    api.changePreferences({ highlight: false }).catch(fail);
  }), [say, fail]);

  // ---- panes and tabs ----
  const create = (spec: Spec, title: string, detail: string, plain = false, id = uid(), idle = false): Pane => {
    let mine: KeyMap[] = []; // keys of the session itself
    const patch = (x: Partial<Pane>) => setPanes((all) => (all[id] ? { ...all, [id]: { ...all[id], ...x } } : all));
    const term: Term = new Term(spec, live.current.prefs, live.current.isDark, {
      state: (state) => {
        patch({ state });
        if (state !== "connecting") setSpoken(`${title}: ${state === "connected" ? t("Connected") : t("Disconnected")}`);
        if (state !== "connecting") setAsks((a) => a.filter((x) => x.pane !== id));
        // The protocol may have been changed since the terminal was opened.
        if (state === "connecting" && "sessionId" in spec) api.session(spec.sessionId).then((s) => patch({ plain: isPlain(s.protocol) }), () => {});
        if (state === "connected" && "sessionId" in spec) void reload();
      },
      question: (qid, q) => { setAsks((a) => [...a, { pane: id, id: qid, q }]); setSpoken(`${title}: ${t("Waiting for you")}`); },
      withdrawn: (qid) => setAsks((a) => a.filter((x) => x.pane !== id || x.id !== qid)),
      mark: (mark) => patch({ mark }),
      confirmPaste: (text) => new Promise((ok) => {
        if (!live.current.prefs.confirmPaste && !isRisky(text)) return ok(true);
        const n = lineCount(text);
        setConfirm({ title: t("Paste {n} lines?", { n }), submit: t("Paste"), run: () => { ok(true); }, cancel: () => ok(false),
          body: <><p>{t("Each line runs as soon as it is pasted.")}</p><pre>{showHidden(text.slice(0, 20_000))}</pre>{text.length > 20_000 && <p className="note">{t("Only the first part is shown here.")}</p>}</> });
      }),
      link: (raw) => {
        // The parsed form shows look-alike letters in the host name as xn--.
        let url: string;
        try { url = new URL(raw).href; } catch { return; }
        setConfirm({ title: t("Open link?"), submit: t("Open"), body: <p className="mono finger">{showHidden(url)}</p>, run: () => api.openURL(url) });
      },
      log: (log) => patch({ log }),
      files: (files) => patch({ files }),
      term: (run) => patch({ run, offer: "" }),
      offer: (offer) => { patch({ offer }); setSpoken(`${title}: ${t("Waiting for you")}`); },
      look: (scheme, kind, own, charset) => { mine = own; patch({ scheme, kind, keys: own, charset }); },
      waiting: (again) => patch({ again }),
      key: (e) => {
        const name = keys.current.length || mine.length ? keyOf(e) : "", k = name && (mine.find((x) => x.key === name) ?? keys.current.find((x) => x.key === name));
        if (!k || k.menu === USUAL) return false;
        if (!k.menu) void term.type(unescape(k.text)).then((all) => { if (!all) say(t("Not every line was sent to {name}. It disconnected, asked for a password, or GeekTerm was locked.", { name: title }), true); });
        else if (e.repeat) return true;
        else if (k.menu === SCRIPT) void scriptRef.current(k.text, id);
        else if (isAction(k.menu)) runRef.current(k.menu);
        return true;
      },
      focus: () => setTabs((all) => all.map((x) => (x.focus !== id && leaves(x.layout).includes(id) ? { ...x, focus: id } : x))),
    }, idle);
    term.el.setAttribute("role", "group");
    term.el.setAttribute("aria-label", title);
    return { id, title, detail, state: idle ? "closed" : "connecting", term, plain, log: "off", files: "", run: "", again: false, mark: "", offer: "", scheme: "", kind: "", keys: [], charset: "" };
  };
  const addTab = (p: Pane, front = true) => {
    setPanes((all) => ({ ...all, [p.id]: p }));
    setTabs((all) => [...all, { id: p.id, layout: { pane: p.id }, focus: p.id }]);
    setCurrent((c) => (front ? p.id : c || p.id));
  };
  // The tabs of the last run come back, but nothing that was typed in them.
  const [restored, setRestored] = useState(false);
  const revive = (json: string, connect: (spec: Spec) => boolean) => {
    const s = readLayout(json, uid);
    const made = Object.fromEntries(Object.entries(s.panes).map(([id, p]) => [id, create(p.spec, p.title, p.detail, p.plain, id, !connect(p.spec))]));
    setPanes((all) => ({ ...made, ...all }));
    return s;
  };
  const openLayout = (json: string, connect: boolean) => {
    const s = revive(json, () => connect);
    if (!s.tabs.length) return;
    setTabs((all) => [...all, ...s.tabs]);
    setCurrent(s.current);
  };
  const layoutNow = () => saveLayout({ current, tabs, panes: Object.fromEntries(Object.values(panes).map((p) => [p.id, { ...p, spec: p.term.spec }])) });
  useEffect(() => {
    api.takeLayout().then(({ layout: json, sessions: begin, error }) => {
      if (error) say(terr(error), true);
      // One that is among the tabs is connected there, and not opened again.
      const left = new Map(begin.map((i) => [i.id, i]));
      if (json) {
        const s = revive(json, (spec) => ("sessionId" in spec && left.delete(spec.sessionId)) || live.current.prefs.restore === "connect");
        if (s.tabs.length) {
          setTabs((all) => [...s.tabs, ...all]);
          setCurrent((c) => c || s.current);
        }
      }
      for (const i of left.values()) addTab(create({ sessionId: i.id }, i.name, i.host, isPlain(i.protocol)), false);
    }).catch(fail).finally(() => { setRestored(true); });
  }, []);
  const stored = useRef("");
  useEffect(() => {
    // Turning this off deletes what was stored, so the same tabs are saved again when it is turned on.
    if (prefs.restore === "off") stored.current = "";
    if (!restored || prefs.restore === "off" || tabs.some((x) => leaves(x.layout).some((id) => !panes[id]))) return;
    const h = setTimeout(() => {
      const json = layoutNow();
      // An empty window has nothing to say until it has had a tab.
      if (json === stored.current || (!stored.current && !tabs.length)) return;
      api.saveLayout(json).then(() => { if (live.current.prefs.restore !== "off") stored.current = json; }, fail);
    }, 300);
    return () => clearTimeout(h);
  }, [restored, tabs, panes, current, prefs.restore, fail]);
  const openItems = (items: Item[]) => {
    for (const i of items) {
      const open = live.current.prefs.reuse && Object.values(live.current.panes).find((p) => "sessionId" in p.term.spec && p.term.spec.sessionId === i.id);
      if (open) { show(open.id); if (open.state === "closed") open.term.reconnect(); continue; }
      addTab(create({ sessionId: i.id }, i.name, i.host, isPlain(i.protocol)));
    }
  };
  const openFolder = (f: Folder) => api.below(f.id).then((items) => {
    if (!items.length) return say(t("The folder has no sessions"));
    if (items.length > 100) return say(t("The folder has more than 100 sessions. Select some of them instead."), true);
    if (items.length < 6) return openItems(items);
    setConfirm({ title: t("Connect to {n} sessions?", { n: items.length }), submit: t("Connect"), run: () => openItems(items), body: <p className="note">{items.map((x) => x.name).join(", ")}</p> });
  }, fail);
  // From the command line. A dialog may be waiting for a password, so nothing
  // opens on top of it.
  const [waiting, setWaiting] = useState<Opening[]>([]);
  const openAsked = (o: Opening) => {
    openItems(o.sessions);
    for (const q of o.quick) openQuick(q);
    if (o.errors.length) say(o.errors.map((x) => showHidden(terr(x))).join("\n"), true);
  };
  const openQuick = (q: Quick) => addTab(create({ quick: q }, q.host, q.user ? `${q.user}@${q.host}` : ""));
  const openLocal = () => addTab(create({ local: true }, t("Local terminal"), ""));
  const active = () => {
    const l = live.current, tab = l.tabs.find((x) => x.id === l.current);
    return { tab, pane: tab && l.panes[tab.focus] };
  };
  const splitPane = (dir: "row" | "col") => {
    const { tab, pane } = active();
    if (!tab || !pane) return openLocal();
    const p = create(pane.term.spec, pane.title, pane.detail, pane.plain);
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
  const dropAll = (ids: string[]) => {
    const l = live.current, gone = new Set(ids);
    for (const id of ids) l.panes[id]?.term.dispose();
    setPanes((all) => Object.fromEntries(Object.entries(all).filter(([id]) => !gone.has(id))));
    setAsks((a) => a.filter((x) => !gone.has(x.pane)));
    const left = l.tabs.flatMap((x) => {
      const layout = ids.reduce<Layout | null>((y, id) => y && remove(y, id), x.layout);
      return layout ? [{ ...x, layout, focus: gone.has(x.focus) ? leaves(layout)[0] : x.focus }] : [];
    });
    setTabs(left);
    if (!left.some((x) => x.id === l.current)) setCurrent(left[0]?.id ?? "");
  };
  const close = (id: string) => {
    const p = live.current.panes[id];
    if (!p) return;
    if (p.state === "connected" && live.current.prefs.confirmClose) setConfirm({ title: t("Close terminal"), submit: t("Close"), body: <p>{t("Close “{name}”? The connection will be dropped.", { name: p.title })}</p>, run: () => drop(id) });
    else drop(id);
  };
  const reconnect = (p: Pane) => {
    if (p.state === "connected") setConfirm({ title: t("Reconnect"), submit: t("Reconnect"), body: <p>{t("Reconnect “{name}”? The connection will be dropped.", { name: p.title })}</p>, run: () => p.term.reconnect() });
    else p.term.reconnect();
  };

  const disconnect = (p: Pane) => {
    if (p.state === "connected") setConfirm({ title: t("Disconnect"), submit: t("Disconnect"), body: <p>{t("Disconnect “{name}”?", { name: p.title })}</p>, run: () => p.term.disconnect() });
    else p.term.disconnect();
  };
  const show = (id: string) => {
    const x = live.current.tabs.find((y) => leaves(y.layout).includes(id));
    if (!x) return;
    setTabs((all) => all.map((y) => (y.id === x.id ? { ...y, focus: id } : y)));
    setCurrent(x.id);
  };
  // The user has already agreed in the list.
  const actOn = (a: Act, ids: string[]) => {
    if (a === "close") return dropAll(ids);
    for (const id of ids) { const p = live.current.panes[id]; if (a === "connect") p?.term.connect(); else p?.term.disconnect(); }
  };

  /** Returns whether the command may be kept in the history. */
  const sendCommand = (raw: string, enter: boolean, ask: boolean, scope: Scope, values?: Record<string, string>): boolean => {
    const l = live.current, { tab, pane } = active();
    const text = (p: Pane) => cleanPaste(values ? fill(raw, { ...values, session: p.title, host: p.detail }) : raw);
    if (!tab || !pane) return false;
    const many = scope !== "pane", up = targets(l.tabs, l.panes, tab, scope);
    if (!up.length) { say(t("No connected terminals"), true); return false; }
    // What is typed now may be the password itself, so nobody gets it.
    const asked = () => {
      const p = up.filter((x) => x.term.secretPrompt);
      if (p.length) say(t("Nothing was sent, because a password is asked for in: {names}", { names: p.map((x) => x.title).join(", ") }), true);
      return p.length > 0;
    };
    if (many && asked()) return false;
    const secret = pane.term.secretPrompt;
    const run = () => {
      if (many && asked()) return; // it may have appeared during the question
      for (const p of up) void p.term.command(text(p), enter).then((all) => { if (!all) say(t("Not every line was sent to {name}. It disconnected, asked for a password, or GeekTerm was locked.", { name: p.title }), true); });
    };
    const risky = up.some((p) => isRisky(text(p)));
    const kinds = new Set(up.map(text)), shown = kinds.size === 1 ? text(up[0]) : up.map((p) => `${p.title}:\n${text(p)}`).join("\n\n");
    if (!many && !ask && !risky) run();
    else setConfirm({ title: up.length === 1 ? t("Send to {name}?", { name: up[0].title }) : t("Send to {n} terminals?", { n: up.length }), submit: t("Send"), danger: risky, run,
      body: <>{risky && <p className="error">{t("The command may restart equipment or delete something.")}</p>}{shown && <pre>{showHidden(shown)}</pre>}<p className="note">{enter ? t("Enter is pressed afterwards.") : t("Enter is not pressed afterwards.")}{many && <><br />{up.map((p) => p.title).join(", ")}</>}</p></> });
    return !secret;
  };
  const sendSaved = (c: Command, scope: Scope) => { if (variables(c.text).length) setDialog({ k: "fill", v: c, scope }); else sendCommand(c.text, c.enter, c.confirm, scope, {}); };
  /** Started with a key, so there may be no panel to show how it goes. */
  const runScript = async (name: string, id: string) => {
    if (isShut()) return;
    const p = live.current.panes[id];
    try {
      const x = (await api.scripts()).find((y) => y.name === name);
      if (!x) return say(t("There is no script called {name}", { name }), true);
      if (p?.state !== "connected" || !p.run) return say(t("No connected terminals"), true);
      const go = async () => {
        if (isShut()) return;
        // Noted first, as a short script can end before the answer is here.
        const had = byKey.current.has(p.run), undo = () => { if (!had) byKey.current.delete(p.run); };
        byKey.current.add(p.run);
        try {
          const bad = Object.values(await api.startScript(x.id, [p.run]));
          if (bad.length) { undo(); say(`${name}: ${terr(bad[0])}`, true); } else say(t("Running {name}", { name }));
        } catch (e) { undo(); throw e; }
      };
      if (!isRisky(x.source.replace(/["'()\\]/g, "\n"))) return await go();
      setConfirm({ title: t("Run “{name}” in {to}?", { name, to: p.title }), submit: t("Run"), danger: true, body: <p>{t("The command may restart equipment or delete something.")}</p>, run: () => go().catch(fail) });
    } catch (e) { fail(e); }
  };
  const byKey = useRef(new Set<string>()), scriptRef = useRef(runScript);
  scriptRef.current = runScript;
  useEffect(() => Events.On("script", (e) => {
    const x = e.data as ScriptEvent;
    if (x.state === "running" || !byKey.current.delete(x.term)) return;
    if (x.state === "done") say(t("{name} is done", { name: x.name })); else say(`${x.name}: ${x.error ? terr(x.error) : t("Stopped")}`, true);
  }), [say]);
  const canSend = (scope: Scope) => { const x = tabs.find((y) => y.id === current); return !!x && targets(tabs, panes, x, scope).length > 0; };

  // Keyboard focus follows the active pane.
  const tab = tabs.find((x) => x.id === current);
  // A question is only shown for the pane in use. One that popped up while the
  // user typed elsewhere could receive a password meant for another server.
  const ask = tab && asks.find((a) => a.pane === tab.focus);
  const waits = (id: string) => asks.some((a) => a.pane === id);
  const busy = shut || !!dialog || !!confirm || !!ask;
  useEffect(() => {
    if (busy || !waiting.length) return;
    setWaiting([]);
    waiting.forEach(openAsked);
  }, [busy, waiting]);
  const busyRef = useRef(busy);
  busyRef.current = busy;
  const focusTerm = () => { const { pane } = active(); if (!busyRef.current) pane?.term.focus(); };
  useEffect(() => { if (!find) focusTerm(); }, [current, tab?.focus, find]);
  useEffect(() => { document.querySelector(".tab.on")?.scrollIntoView({ block: "nearest", inline: "nearest" }); }, [current]);
  // Dialogs give the focus back themselves, unless its owner is gone.
  useEffect(() => { if (!busy && document.activeElement === document.body) focusTerm(); }, [busy]);

  const exportFolder = (id: string) => api.export(id).then((p) => p && say(`${t("Sessions exported")}: ${p}`), fail);

  // Tells how a transfer ended when its panel is not in sight.
  useEffect(() => Events.On("transfer", (e) => {
    const x = e.data as Transfer, l = live.current, p = Object.values(l.panes).find((y) => y.files === x.term), { pane } = active();
    if (!p || (l.files && pane === p) || (x.state !== "done" && x.state !== "failed")) return;
    say(x.state === "done" ? t("{file} was transferred ({name})", { file: showHidden(x.name), name: p.title }) : `${showHidden(x.name)}: ${terr(x.error)}`, x.state === "failed");
  }), [say]);

  // Files through the terminal itself.
  const moves = useMoves(useCallback((x: Move) => {
    const p = Object.values(live.current.panes).find((y) => y.run === x.term), all = x.saved ?? [], got = all.slice(0, 5).map(showHidden).join(", ") + (all.length > 5 ? ` … (${all.length})` : "");
    if (!p) return;
    const kept = !x.up && got ? t("Saved in {folder}: {names}", { folder: x.folder, names: got }) : "";
    if (x.state === "done" && x.error) return say(`${p.title}: ${showHidden(x.name)}: ${terr(x.error)}`);
    if (x.state === "done") return say(x.up ? t("{file} was transferred ({name})", { file: showHidden(x.name), name: p.title }) : kept || t("No files came"));
    say(`${p.title}: ${x.state === "stopped" ? t("The transfer was stopped") : terr(x.error)}${kept ? `. ${kept}` : ""}`, x.state === "failed");
  }, [say]));
  const patchPane = (id: string, x: Partial<Pane>) => setPanes((all) => (all[id] ? { ...all, [id]: { ...all[id], ...x } } : all));
  const answerOffer = (p: Pane, yes: boolean) => {
    if (!yes) { patchPane(p.id, { offer: "" }); p.term.focus(); return void api.refuseMove(p.run).catch(fail); }
    (p.offer === "send" ? api.sendMove(p.run, "zmodem") : api.receiveMove(p.run, "zmodem", "")).then((on) => { if (on) { patchPane(p.id, { offer: "" }); p.term.focus(); } }, fail);
  };
  const tftpOn = useTftp();

  const toggleDock = (d: Dock) => { if (dock === d) focusTerm(); setDock(dock === d ? "" : d); };
  // The keyboard follows into the panel that was opened.
  useEffect(() => { if (dock) setTimeout(() => { const box = document.querySelector(".dock"); if (box && !box.contains(document.activeElement)) box.querySelector<HTMLElement>("[data-area]")?.focus(); }); }, [dock]);
  const editPane = (p: Pane, page = 0) => {
    const spec = p.term.spec;
    if ("sessionId" in spec) return void api.session(spec.sessionId).then((v) => setDialog({ k: "session", v, page }), fail);
    if (!("quick" in spec)) return say(t("A local terminal has nothing to edit"), true);
    const { host, port, user } = spec.quick;
    setDialog({ k: "session", v: { ...newSession(""), name: p.title, host, settings: { ...(port ? { port } : {}), ...(user ? { username: user } : {}) } } });
  };
  const closeMany = (ids: string[]) => {
    const n = ids.filter((id) => panes[id]?.state === "connected").length;
    if (!n) return dropAll(ids);
    setConfirm({ title: t("Close {n} terminals?", { n: ids.length }), submit: t("Close"), danger: true, body: <><p>{t("{n} of them are connected.", { n })}</p><p className="note">{ids.map((id) => panes[id]?.title).join(", ")}</p></>, run: () => dropAll(ids) });
  };
  const editText = (p: Pane) => ("sessionId" in p.term.spec ? t("Edit session…") : t("Save as session…"));
  const tabMenu = (at: { clientX: number; clientY: number }, x: Tab) => {
    const p = panes[x.focus], mine = leaves(x.layout), others = tabs.filter((y) => y !== x).flatMap((y) => leaves(y.layout));
    if (p) setMenu({ x: at.clientX, y: at.clientY, items: [
      { label: t("Reconnect"), run: () => reconnect(p) }, { label: t("Disconnect"), off: p.state === "closed" && !p.again, run: () => disconnect(p) }, { label: t("Open another"), run: () => addTab(create(p.term.spec, p.title, p.detail, p.plain)) },
      { label: editText(p), off: "local" in p.term.spec, run: () => editPane(p) }, null,
      { label: t("Close tab"), run: () => (mine.length > 1 ? closeMany(mine) : close(x.focus)) }, { label: t("Close the other tabs"), off: !others.length, run: () => closeMany(others) }] });
  };

  // ---- menu commands ----
  const run = (a: string) => {
    if (a.startsWith("open:")) return setWaiting((all) => [...all, JSON.parse(a.slice(5)) as Opening]);
    if (isShut()) return;
    if (a === "copy" || a === "paste") return void clipboard(a).catch(fail);
    const open = !!document.querySelector("dialog[open]");
    if (a === "lock" || a === "lock-setup") return void api.lockState().then((s) => { if (s.set && a === "lock") return api.lockNow(); if (!open) setDialog({ k: "lock", v: s }); }, fail);
    if (open) return;
    const { tab, pane } = active();
    const step = (n: number) => { const l = live.current; const i = l.tabs.findIndex((x) => x.id === l.current); if (l.tabs.length) setCurrent(l.tabs[(i + n + l.tabs.length) % l.tabs.length].id); };
    const zoom = (n: number) => { const p = live.current.prefs; api.changePreferences({ fontSize: Math.min(72, Math.max(6, p.fontSize + n)) }).catch(fail); };
    switch (a) {
      case "new-folder": return act.editFolder(null, "");
      case "edit-session": return pane && editPane(pane);
      case "copy-coloured": return pane?.term.copyColoured();
      case "mark": return pane && (markable(pane) ? mark(pane) : say(t("Select a text in the terminal first"), true));
      case "unmark": return setMarked([]);
      case "next-area": {
        const areas = [".sidebar .tree", ".pane:not([hidden]) .xterm-helper-textarea", ".cmdbar input", ".dock [data-area]", ".toolbar button"].map((s) => document.querySelector<HTMLElement>(s)).filter((el) => el && el.offsetParent);
        const box = (el: Element | null) => el?.closest(".sidebar, .panes, .cmdbar, .dock, .toolbar"), at = areas.findIndex((el) => box(el) === box(document.activeElement));
        // Of several panes, the one that was used last.
        const next = areas[(at + 1) % areas.length];
        return next?.closest(".panes") ? pane?.term.focus() : next?.focus();
      }
      case "new-session": return setDialog({ k: "session", v: newSession("") });
      case "quick": case "credentials": case "keys": case "hostkeys": case "proxies": case "inventory": case "schedules": case "startup": case "settings": return setDialog({ k: a });
      case "commands": return void api.commands().then((l) => { setCommands(l); setDialog({ k: a }); }, fail); // never an old or empty list
      case "key-map": return void api.keys().then((l) => { setKeyList(l); setDialog({ k: a }); }, fail);
      case "schemes": return void api.schemes().then((l) => setDialog({ k: a, v: l }), fail);
      case "highlight": case "layouts": case "open-list": case "palette": case "tftp": case "update": case "templates": return setDialog({ k: a });
      case "log": case "log-pause": {
        if (!pane) return;
        if (pane.state !== "connected") return say(t("No connected terminals"), true);
        if (a === "log") return pane.term.logging(pane.log === "off" ? "on" : "off");
        return pane.log === "off" ? say(t("There is no log to pause"), true) : pane.term.logging(pane.log === "on" ? "pause" : "resume");
      }
      case "files": {
        if (!live.current.files && !pane?.files) return say(pane?.state === "connected" ? t("Files can only be moved over SSH") : t("Connect to a server first"), true);
        return toggleDock("files");
      }
      case "scratchpad": case "scripts": case "configs": case "network": return toggleDock(a);
      case "modem": {
        if (pane?.state !== "connected") return say(t("Connect to a server first"), true);
        if (moves[pane.run]) return say(t("A file is already on its way in this terminal"), true);
        return setDialog({ k: "modem", pane });
      }
      case "disconnect": return pane && disconnect(pane);
      case "break": return pane?.term.sendBreak();
      case "command-bar": { const p = live.current.prefs; if (p.commandBar) focusTerm(); return void api.changePreferences({ commandBar: !p.commandBar }).catch(fail); }
      case "local": return openLocal();
      case "backup": return void api.backup().then((p) => { if (p) void api.devices().then((d) => say(`${t("Backup saved")}: ${p}${d.length ? `. ${t("The saved configurations in it can only be opened with the key in this computer's keychain.")}` : ""}`), () => say(`${t("Backup saved")}: ${p}`)); }, fail);
      case "import": case "import-openssh": case "import-putty": return void api.readImport(a === "import" ? "file" : a === "import-openssh" ? "openssh" : "putty").then((v) => v && setDialog({ k: "import", v }), fail);
      case "export": return void exportFolder("");
      case "close": return tab ? close(tab.focus) : void Window.Close();
      case "find": return setFind((n) => (pane ? n + 1 : 0));
      case "clear": return pane?.term.xterm.clear();
      case "reconnect": return pane && reconnect(pane);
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
  // Copy and Paste in the menu outside macOS: a text field or the terminal.
  const clipboard = async (a: "copy" | "paste") => {
    const el = document.activeElement;
    if ((el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) && !el.closest(".xt")) {
      if (a === "copy") document.execCommand("copy");
      else document.execCommand("insertText", false, await Clipboard.Text());
    } else if (!document.querySelector("dialog[open]")) {
      const { pane } = active();
      if (a === "copy") pane?.term.copy(); else await pane?.term.pasteClipboard();
    }
  };
  useEffect(() => {
    if (mac) return;
    // Menus on Windows cannot have shortcuts with punctuation.
    const keys: Record<string, string> = { "+": "zoom-in", "=": "zoom-in", "-": "zoom-out", ",": "settings" };
    const key = (e: KeyboardEvent) => {
      const a = e.ctrlKey && !e.altKey && !e.metaKey && keys[e.key];
      if (a) { e.preventDefault(); e.stopPropagation(); runRef.current(a); }
    };
    addEventListener("keydown", key, true);
    return () => removeEventListener("keydown", key, true);
  }, []);
  const runRef = useRef(run);
  runRef.current = run;
  useEffect(() => {
    // Events reach every window; only the one the menu was used in may act.
    const me = Window.Name();
    return Events.On("menu", (e) => { void me.then((n) => { if (!e.sender || e.sender === n) runRef.current(e.data as string); }); });
  }, []);
  // A menu choice that opened this window comes with its address.
  useEffect(() => {
    const action = decodeURIComponent(location.hash.slice(1));
    if (!action) return;
    history.replaceState(null, "", "/");
    runRef.current(action);
  }, []);

  const act = useMemo(() => ({
    open: (i: Item[]) => openItems(i),
    editSession: (id: string | null, folderId: string) => { if (id) api.session(id).then((v) => setDialog({ k: "session", v }), fail); else setDialog({ k: "session", v: newSession(folderId) }); },
    saveTemplate: (id: string) => void api.session(id).then((v) => setDialog({ k: "template", v }), fail),
    editFolder: (f: Folder | null, parentId: string) => setDialog({ k: "folder", v: f ?? { id: "", parentId, name: "", settings: {}, sessionCount: 0 } }),
    deleteSessions: (i: Item[], done: () => void) => setConfirm({ title: i.length === 1 ? t("Delete the session “{name}”?", { name: i[0].name }) : t("Delete {n} sessions?", { n: i.length }), submit: t("Delete"), danger: true, body: <p>{t("This cannot be undone.")}</p>, run: () => api.deleteSessions(i.map((x) => x.id)).then(done) }),
    deleteFolder: (f: Folder, done: () => void) => {
      const tr = live.current.tree;
      const inside = (id: string): number => tr.folders.filter((x) => x.parentId === id).reduce((n, x) => n + inside(x.id), tr.folders.find((x) => x.id === id)?.sessionCount ?? 0);
      const n = inside(f.id);
      setConfirm({ title: t("Delete the folder “{name}” with everything in it?", { name: f.name }), submit: t("Delete"), danger: true, body: <p>{t("{n} sessions will be deleted.", { n })} {t("This cannot be undone.")}</p>, run: () => api.deleteFolder(f.id).then(done) });
    },
    exportFolder: (id: string) => void exportFolder(id),
    openFolder: (f: Folder) => void openFolder(f),
    editSeveral: (v: Item[], done: () => void) => setDialog({ k: "several", v, done }),
    menu: setMenu, error: fail,
  }), [fail]);

  const resizeSide = (e: React.PointerEvent) => {
    const x0 = e.clientX, w0 = side.width, el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    const move = (ev: Event) => setSide((s) => ({ ...s, width: Math.min(560, Math.max(180, w0 + (ev as PointerEvent).clientX - x0)) }));
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", () => el.removeEventListener("pointermove", move), { once: true });
  };
  const resizeDock = (e: React.PointerEvent) => {
    const x0 = e.clientX, w0 = dockWidth, el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    const move = (ev: Event) => setDockWidth(clampDock(w0 - (ev as PointerEvent).clientX + x0));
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
  // A program that uses the mouse gets the click, unless Shift is held.
  const middle = (e: React.MouseEvent, p: Pane) => {
    if (e.button !== 1 || !prefs.middlePaste || (p.term.mouse && !e.shiftKey)) return;
    e.preventDefault();
    if (e.type === "auxclick") p.term.pasteClipboard().catch(fail);
  };
  const markable = (p: Pane) => { const s = p.term.xterm.getSelection().trim(); return s !== "" && s.length <= 200 && !/[\r\n]/.test(s); };
  const mark = (p: Pane) => {
    const colours = ["yellow", "cyan", "magenta", "green", "blue", "red"] as const, pattern = literal(p.term.xterm.getSelection().trim());
    setMarked((all) => (all.some((x) => x.pattern === pattern) ? all : [...all.slice(-20), { pattern, color: colours[all.length % 6], case: false }]));
    p.term.xterm.clearSelection();
  };
  const paneMenu = (e: React.MouseEvent, p: Pane) => {
    e.preventDefault();
    if (prefs.rightClick === "paste" && !e.shiftKey) { if (!p.term.mouse) p.term.pasteClipboard().catch(fail); return; }
    setMenu({ x: e.clientX, y: e.clientY, items: [
      { label: t("Copy"), off: !p.term.xterm.hasSelection(), run: () => p.term.copy() }, { label: t("Copy with colours"), off: !p.term.xterm.hasSelection(), run: () => p.term.copyColoured() }, { label: t("Paste"), run: () => p.term.pasteClipboard().catch(fail) }, { label: t("Clear"), run: () => p.term.xterm.clear() },
      { label: t("Highlight the selected text"), off: !markable(p), run: () => mark(p) }, ...(marked.length ? [{ label: t("Remove the highlighting again"), run: () => setMarked([]) }] : []), { label: t("Send Break"), off: p.state !== "connected", run: () => p.term.sendBreak() }, null,
      { label: p.log === "off" ? t("Start log") : t("Stop log"), off: p.state !== "connected", run: () => p.term.logging(p.log === "off" ? "on" : "off") },
      ...(p.log === "off" ? [] : [{ label: p.log === "on" ? t("Pause log") : t("Resume log"), run: () => p.term.logging(p.log === "on" ? "pause" : "resume") }]),
      { label: t("File through the terminal…"), off: p.state !== "connected" || !!moves[p.run], run: () => setDialog({ k: "modem", pane: p }) },
      { label: t("Files"), off: !p.files, run: () => { p.term.focus(); setDock("files"); } }, { label: editText(p), off: "local" in p.term.spec, run: () => editPane(p) }, null,
      { label: t("Split right"), run: () => splitPane("row") }, { label: t("Split down"), run: () => splitPane("col") }, null, { label: t("Disconnect"), off: p.state === "closed" && !p.again, run: () => disconnect(p) }, { label: t("Close terminal"), run: () => close(p.id) }] });
  };

  const closeMenu = useCallback(() => setMenu(null), []);

  const layouts = useMemo(() => tabs.map((x) => ({ id: x.id, ...measure(x.layout) })), [tabs]);
  const pane = tab && panes[tab.focus];
  // The commands that suit the equipment come after the user's own.
  const suits = gear.find((k) => k.id === pane?.kind);
  const offered: Offer[] = suits ? [...commands, ...suits.commands.map((text) => ({ name: text, text, enter: true, confirm: false, folder: suits.name, gear: true }))] : commands;
  const online = tabs.flatMap((x) => leaves(x.layout)).flatMap((id) => (panes[id]?.run && panes[id].state === "connected" ? [{ run: panes[id].run, title: panes[id].title }] : []));
  const pct = (n: number) => `${n * 100}%`;
  const openIds = new Map(Object.values(panes).flatMap((p) => ("sessionId" in p.term.spec ? [[p.term.spec.sessionId, p.state] as [string, string]] : [])).sort((a) => (a[1] === "connected" ? 1 : -1)));
  const marks = (ids: string[]) => ids.some((id) => panes[id]?.mark === "bell") ? "bell" : ids.some((id) => panes[id]?.mark) ? "output" : "";
  const stateText = { connecting: t("Connecting"), connected: t("Connected"), closed: t("Disconnected") };
  return (
    <div className="app">
      <header className="toolbar">
        <button title={t("Toggle session list")} aria-label={t("Toggle session list")} aria-pressed={side.open} onClick={() => run("sidebar")}><Icon name="sidebar" /></button>
        <button title={t("New session")} onClick={() => run("new-session")}><Icon name="plus" />{t("New session")}</button>
        <button title={t("New folder")} onClick={() => act.editFolder(null, "")}><Icon name="folder" />{t("New folder")}</button>
        <button title={t("Quick connect")} onClick={() => run("quick")}><Icon name="bolt" />{t("Quick connect")}</button>
        <button title={t("Local terminal")} onClick={openLocal}><Icon name="terminal" />{t("Local terminal")}</button>
        <span className="grow" />
        <button className="anything" title={`${t("Command palette")} (${mac ? "⇧⌘P" : "Ctrl+Shift+A"})`} onClick={() => run("palette")}><Icon name="search" />{t("Find anything")}</button>
        <span className="grow" />
        <button title={t("Files")} aria-pressed={files} onClick={() => run("files")}><Icon name="file" />{t("Files")}</button>
        <button title={t("Scratchpad")} aria-pressed={pad} onClick={() => run("scratchpad")}><Icon name="note" />{t("Scratchpad")}</button>
        <button title={t("Scripts")} aria-pressed={scripts} onClick={() => run("scripts")}><Icon name="play" />{t("Scripts")}</button>
        <button title={t("Configurations")} aria-pressed={configs} onClick={() => run("configs")}><Icon name="diff" />{t("Configs")}</button>
        <button disabled={!pane} title={t("Split right")} aria-label={t("Split right")} onClick={() => run("split-right")}><Icon name="right" /></button>
        <button disabled={!pane} title={t("Split down")} aria-label={t("Split down")} onClick={() => run("split-down")}><Icon name="down" /></button>
        <button title={t("Settings")} aria-label={t("Settings")} onClick={() => run("settings")}><Icon name="gear" /></button>
      </header>
      <main>
        <div className="side" hidden={!side.open} style={{ width: side.width }}><Sidebar tree={tree} version={version} act={act} on={openIds} searchRef={search} /></div>{side.open && <Splitter className="grip" label={t("Width of the session list")} across value={side.width} onPointerDown={resizeSide} move={(n) => setSide((s) => ({ ...s, width: Math.min(560, Math.max(180, s.width + n * 20)) }))} />}
        <section className="work">
          {tabs.length > 0 && <div className="tabrow"><div className="tabbar" role="tablist">{tabs.map((x) => {
            const p = panes[x.focus], all = leaves(x.layout), on = x.id === current, wait = all.some(waits);
            const pick = () => { setCurrent(x.id); if (on) focusTerm(); };
            const key = (e: React.KeyboardEvent) => {
              if (e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey)) { const r = e.currentTarget.getBoundingClientRect(); e.preventDefault(); return tabMenu({ clientX: r.left, clientY: r.bottom }, x); }
              if (e.key === "Enter" || e.key === " ") { e.preventDefault(); return pick(); }
              const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
              if (!step) return;
              const list = [...e.currentTarget.closest(".tabbar")!.querySelectorAll<HTMLElement>("[role=tab]")];
              list[(list.indexOf(e.currentTarget as HTMLElement) + step + list.length) % list.length].focus();
            };
            return p && <div key={x.id} role="none" className={`tab${on ? " on" : ""}`} title={`${p.title}${p.detail && p.detail !== p.title ? ` · ${p.detail}` : ""} · ${wait ? t("Waiting for you") : stateText[p.state]}`} onContextMenu={(e) => { e.preventDefault(); tabMenu(e, x); }} onAuxClick={(e) => e.button === 1 && close(x.focus)}>
              <div role="tab" tabIndex={on ? 0 : -1} aria-selected={on} aria-controls="panes" className="name" onClick={pick} onKeyDown={key}>
                <i className={`dot ${wait ? "wait" : p.state}`} role="img" aria-label={wait ? t("Waiting for you") : stateText[p.state]} /><span>{p.title}</span>{marks(all) && <em className="mark" role="img" aria-label={marks(all) === "bell" ? t("The bell rang") : t("New output")} title={marks(all) === "bell" ? t("The bell rang") : t("New output")}>{marks(all) === "bell" ? "!" : "•"}</em>}{all.length > 1 && <small>{all.length}</small>}</div>
              <button aria-label={`${t("Close terminal")}: ${p.title}`} onClick={() => close(x.focus)}><Icon name="close" /></button></div>;
          })}</div>{Object.keys(panes).length > 1 && <button className="all" title={t("Open terminals")} onClick={() => run("open-list")}><Icon name="list" />{t("{n} open", { n: Object.keys(panes).length })}</button>}</div>}
          <div className="panes" id="panes" role="tabpanel" ref={work}>
            {layouts.flatMap((l) => Object.entries(l.rects).map(([id, r]) => {
              const p = panes[id], on = l.id === current, many = Object.keys(l.rects).length > 1;
              return p && <div key={id} className={`pane${many && tab?.focus === id ? " focus" : ""}${many ? " many" : ""}${p.state === "closed" && !p.again ? " ending" : ""}`} hidden={!on} onContextMenu={(e) => paneMenu(e, p)} onMouseDown={(e) => middle(e, p)} onAuxClick={(e) => middle(e, p)}
                style={{ left: pct(r.x), top: pct(r.y), width: pct(r.w), height: pct(r.h), ...(p.scheme && { "--term": themeOf(prefs, isDark, p.scheme).background }) } as React.CSSProperties}><Host term={p.term} visible={on} />
                {waits(id) && tab?.focus !== id && <button className="primary waiting" onClick={() => p.term.focus()}>{t("Waiting for you")}</button>}
                {p.run && moves[p.run] ? <MoveStrip m={moves[p.run]} onError={fail} /> : p.offer && p.state === "connected" && <OfferStrip dir={p.offer} yes={() => answerOffer(p, true)} no={() => answerOffer(p, false)} />}
                {p.state === "closed" && !p.again && <div className="ended"><button className="primary" onClick={() => { p.term.focus(); p.term.reconnect(); }}>{t("Connect")}</button>{!("local" in p.term.spec) && <button onClick={() => editPane(p)}>{editText(p)}</button>}<button onClick={() => drop(p.id)}>{t("Close")}</button></div>}</div>;
            }))}
            {layouts.find((l) => l.id === current)?.dividers.map((d) => <Splitter key={d.path || "root"} className={`divider ${d.dir}`} label={t("Dividing line between terminals")} across={d.dir === "row"} value={((d.dir === "row" ? d.x : d.y) - d.start) / d.span * 100} move={(n) => setTabs((all) => all.map((x) => (x.id === current ? { ...x, layout: setRatio(x.layout, d.path, ((d.dir === "row" ? d.x : d.y) - d.start) / d.span + n * 0.05) } : x)))} style={{ left: pct(d.x), top: pct(d.y), width: d.w ? pct(d.w) : undefined, height: d.h ? pct(d.h) : undefined }} onPointerDown={(e) => dragDivider(e, d.path, d.dir, d.start, d.span)} />)}
            {!tabs.length && <div className="empty"><Logo /><p>{t("Create a session or connect directly to a host.")}</p>
              <div><button className="primary" onClick={() => run("new-session")}>{t("New session")}</button><button onClick={() => run("quick")}>{t("Quick connect")}</button></div>
              {tree.rootCount + tree.folders.length === 0 ? <><p>{t("Do you have sessions in another program?")}</p><div><button onClick={() => run("import")}>{t("Import sessions…")}</button><button onClick={() => run("import-openssh")}>{t("Import from OpenSSH…")}</button><button onClick={() => run("import-putty")}>{t("Import from PuTTY…")}</button></div></>
                : tree.recent.length > 0 && <><p>{t("Recent")}</p><ul className="recent">{tree.recent.slice(0, 6).map((i) => <li key={i.id}><button onClick={() => openItems([i])}><Icon name="server" />{i.name}{i.host !== i.name && <small>{i.host}</small>}</button></li>)}</ul></>}</div>}
            {find > 0 && pane && <FindBar key={pane.id} term={pane.term} again={find} onClose={() => setFind(0)} />}
          </div>
          {prefs.commandBar && <CommandBar commands={offered} can={canSend} send={sendCommand} saved={sendSaved} edit={() => run("commands")} onClose={() => run("command-bar")} />}
        </section>
        {dock && <><Splitter className="grip" label={t("Width of the panel")} across value={dockWidth} onPointerDown={resizeDock} move={(n) => setDockWidth((w) => clampDock(w - n * 20))} /><div className="dock" style={{ width: dockWidth }}>
        {files && (pane?.files ? <FilesPanel key={pane.files} term={pane.files} title={pane.title} onClose={() => run("files")} />
          : <aside className="files" aria-label={t("Files")}><header><strong>{t("Files")}</strong><button data-area="" aria-label={t("Close")} onClick={() => run("files")}><Icon name="close" /></button></header><p className="note">{t("Files are shown when the terminal is connected with SSH.")}</p></aside>)}
        {pad && <Scratchpad can={pane?.state === "connected"} send={(text) => { pane?.term.paste(text).catch(fail); }} onError={fail} onClose={() => run("scratchpad")} />}
        {scripts && <ScriptsPanel runs={runs} clear={clearRuns} terms={online} now={pane?.state === "connected" ? pane.run : ""} show={(term) => { const p = Object.values(live.current.panes).find((x) => x.run === term); if (p) show(p.id); }} started={focusTerm} onClose={() => run("scripts")} />}
        {configs && <ConfigPanel changes={changes} clearChanges={clearChanges} reads={reads} clear={clearReads} terms={online} now={pane?.state === "connected" ? pane.run : ""} say={say} plan={() => run("schedules")} onClose={() => run("configs")} />}
        {network && <NetPanel detail={pane ? ("quick" in pane.term.spec ? pane.term.spec.quick.host : pane.detail) : ""} term={pane?.state === "connected" ? pane.files : ""} title={pane?.title ?? ""} onClose={() => run("network")} />}
        </div></>}
      </main>
      <footer className="status"><span>{pane ? <><i className={`dot ${pane.state}`} />{stateText[pane.state]}</> : "GeekTerm"}</span>{pane && <span>{pane.title}{pane.detail && pane.detail !== pane.title ? ` · ${pane.detail}` : ""}</span>}{pane?.plain && <span className="error">{t("Not encrypted")}</span>}{pane && pane.log !== "off" && <span className={pane.log === "on" ? "rec" : ""}>{pane.log === "on" ? `● ${t("Logging")}` : t("Log paused")}</span>}<span className="grow" />{renewal && ["available", "fetching", "ready"].includes(renewal.state) && <button className="sign" onClick={() => run("update")}>{renewal.state === "ready" ? t("Restart to update") : renewal.state === "fetching" ? t("Fetching {percent} %", { percent: renewal.percent }) : t("Version {version} is out", { version: renewal.version })}</button>}{renewal?.state === "idle" && renewal.error && <button className="sign" onClick={() => run("update")}>{t("The update failed")}</button>}{prefs.updates === "ask" && renewal?.state === "idle" && !renewal.error && <button className="sign" onClick={() => run("update")}>{t("Updates?")}</button>}{tftpOn && <TftpSign open={() => run("tftp")} />}{pane && <span>{charsetName(pane?.charset)} · xterm</span>}</footer>
      <div className="hear" role="status">{spoken}</div>
      <div className="toasts">{toasts.map((x) => <div key={x.id} className={`toast${x.error ? " bad" : ""}`} role={x.error ? "alert" : "status"}><span>{x.text}{x.n > 1 && ` (${x.n})`}</span><button aria-label={t("Close")} onClick={() => unsay(x.id)}><Icon name="close" /></button></div>)}</div>
      {menu && <ContextMenu at={menu} onClose={closeMenu} />}
      {dialog?.k === "session" && <SessionDialog initial={dialog.v} from={dialog.from} page={dialog.page} connect={(s) => openItems([s])} folders={tree.folders} onClose={() => setDialog(null)} />}
      {dialog?.k === "folder" && <FolderDialog initial={dialog.v} folders={tree.folders} onClose={() => setDialog(null)} />}
      {dialog?.k === "several" && <SeveralDialog items={dialog.v} done={dialog.done} onClose={() => setDialog(null)} />}
      {dialog?.k === "import" && <ImportDialog v={dialog.v} folders={tree.folders} onClose={() => setDialog(null)} done={(n) => say(t("{n} sessions were imported", { n }))} />}
      {dialog?.k === "keys" && <KeysDialog server={pane?.files ? { term: pane.files, title: pane.title } : null} onClose={() => setDialog(null)} />}
      {dialog?.k === "credentials" && <CredentialsDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "hostkeys" && <HostKeysDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "startup" && <StartupDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "proxies" && <ProxiesDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "inventory" && <InventoryDialog onClose={() => setDialog(null)} done={(n) => say(n === 1 ? t("1 session was saved") : t("{n} sessions were saved", { n }))} />}
      {dialog?.k === "schedules" && <SchedulesDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "settings" && <SettingsDialog prefs={saved} preview={setPreview} open={(a) => { setDialog(null); setTimeout(() => runRef.current(a)); }} onSaved={(x) => setPrefs((all) => ({ ...all, ...x }))} onClose={() => setDialog(null)} />}
      {dialog?.k === "commands" && <CommandsDialog initial={commands} onClose={() => setDialog(null)} />}
      {dialog?.k === "fill" && <FillDialog command={dialog.v} go={(v) => { const { v: c, scope } = dialog; setDialog(null); sendCommand(c.text, c.enter, c.confirm, scope, v); }} onClose={() => setDialog(null)} />}
      {dialog?.k === "palette" && <Palette commands={canSend("pane") ? offered : []} panes={tabs.flatMap((x) => leaves(x.layout)).flatMap((id) => (panes[id] ? [{ id, title: panes[id].title, detail: panes[id].detail }] : []))}
        menu={(a) => { setDialog(null); setTimeout(() => runRef.current(a)); }} command={(c) => { setDialog(null); sendSaved(c, "pane"); }} show={(id) => { setDialog(null); show(id); }} open={(i) => { setDialog(null); openItems([i]); }} onClose={() => setDialog(null)} />}
      {dialog?.k === "modem" && <MoveDialog term={dialog.pane.run} title={dialog.pane.title} text={(x) => { dialog.pane.term.paste(x).catch(fail); }} onClose={() => setDialog(null)} />}
      {dialog?.k === "update" && <UpdateDialog x={renewal} ask={prefs.updates === "ask"} open={(a) => { setDialog(null); setTimeout(() => runRef.current(a)); }} onClose={() => setDialog(null)} />}
      {dialog?.k === "template" && <SaveTemplateDialog from={dialog.v} onClose={() => setDialog(null)} done={() => say(t("The template was saved."))} />}
      {dialog?.k === "templates" && <TemplatesDialog use={(x) => setDialog({ k: "session", v: { ...newSession(""), ...x.session }, from: x.id })} onClose={() => setDialog(null)} />}
      {dialog?.k === "tftp" && <TftpDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "highlight" && <HighlightDialog prefs={saved} onClose={() => setDialog(null)} />}
      {dialog?.k === "layouts" && <LayoutsDialog now={tabs.length ? layoutNow() : ""} open={openLayout} onClose={() => setDialog(null)} />}
      {dialog?.k === "open-list" && <OpenDialog panes={tabs.flatMap((x) => leaves(x.layout)).flatMap((id) => panes[id] ? [{ id, title: panes[id].title, detail: panes[id].detail, state: panes[id].state, again: panes[id].again, waits: waits(id) }] : [])} show={(id) => { setDialog(null); show(id); }} act={actOn} onClose={() => setDialog(null)} />}
      {dialog?.k === "lock" && <LockDialog first={dialog.v} onClose={() => setDialog(null)} />}
      {dialog?.k === "schemes" && <SchemesDialog initial={dialog.v} now={isDark ? prefs.darkScheme : prefs.lightScheme} onClose={() => setDialog(null)} />}
      {dialog?.k === "key-map" && <MappingDialog initial={keyList} onClose={() => setDialog(null)} />}
      {dialog?.k === "quick" && <QuickDialog onClose={() => setDialog(null)} onConnect={openQuick} />}
      {ask && <QuestionDialog key={`${ask.pane}:${ask.id}`} q={ask.q} reply={(ok, v, remember) => { panes[ask.pane]?.term.reply(ask.id, ok, v, remember); setAsks((a) => a.filter((x) => x !== ask)); }} />}
      {confirm && <Modal key={confirm.title} describe title={confirm.title} submit={confirm.submit} danger={confirm.danger} onClose={() => { confirm.cancel?.(); setConfirm(null); }} onSubmit={async () => { await confirm.run(); setConfirm(null); }}>{confirm.body}</Modal>}
    </div>
  );
}

function FindBar({ term, again, onClose }: { term: Term; again: number; onClose: () => void }) {
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current!.select(), [again]);
  const [q, setQ] = useState(""), [regex, setRegex] = useState(false), [bad, setBad] = useState(false);
  const go = (back: boolean, text = q, re = regex) => {
    if (re) { try { new RegExp(text); } catch { return setBad(true); } }
    setBad(!!text && !term.find(text, back, re));
  };
  useEffect(() => () => term.search.clearDecorations(), [term]);
  return (
    <div className="find" role="search" onKeyDown={(e) => { if (e.key === "Escape") onClose(); if (e.key === "Enter" && e.target === input.current) go(!e.shiftKey); }}>
      <input ref={input} value={q} className={bad ? "bad" : ""} aria-invalid={bad} aria-label={t("Find")} placeholder={t("Find")} spellCheck={false} onChange={(e) => { setQ(e.target.value); go(true, e.target.value); }} />
      <button aria-pressed={regex} title={t("Regular expression")} aria-label={t("Regular expression")} onClick={() => { setRegex(!regex); go(true, q, !regex); }}>.*</button>
      <button onClick={() => go(true)}>{t("Previous")}</button><button onClick={() => go(false)}>{t("Next")}</button><button aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button>
    </div>
  );
}
