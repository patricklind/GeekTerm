import { Clipboard, Events, Window } from "@wailsio/runtime";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, message, type Command, type Folder, type Highlight, type Item, type KeyMap, type Opening, type Preferences, type Preview, type Session, type Transfer, type Tree } from "./api";
import { KeysDialog } from "./keys";
import { CredentialsDialog, FolderDialog, HostKeysDialog, QuestionDialog, QuickDialog, SessionDialog, SettingsDialog, SeveralDialog } from "./dialogs";
import { CommandBar, CommandsDialog, HighlightDialog, type Scope } from "./commands";
import { isAction, LayoutsDialog, MappingDialog, OpenDialog, Scratchpad, type Act } from "./desk";
import { FilesPanel } from "./files";
import { setLanguage, t, terr } from "./i18n";
import { cleanPaste, isRisky, keyOf, lineCount, literal, measure, panes as leaves, readLayout, remove, saveLayout, setRatio, showHidden, split, unescape, type Layout, type Quick } from "./logic";
import { onSlowRule, setRules } from "./highlight";
import { Sidebar } from "./Sidebar";
import { Term, type LogState, type Question, type Spec, type State } from "./term";
import { ImportDialog } from "./transfer";
import { ContextMenu, Icon, Logo, Modal, type MenuAt } from "./ui";

interface Pane { id: string; title: string; detail: string; state: State; term: Term; plain: boolean; log: LogState; files: string }
interface Tab { id: string; layout: Layout; focus: string }
interface Confirm { title: string; body: ReactNode; submit: string; danger?: boolean; run: () => Promise<void> | void; cancel?: () => void }
type Dialog = { k: "session"; v: Session } | { k: "folder"; v: Folder } | { k: "import"; v: Preview } | { k: "several"; v: Item[]; done: () => void } | { k: "credentials" | "keys" | "hostkeys" | "settings" | "quick" | "commands" | "highlight" | "layouts" | "open-list" | "key-map" } | null;

const systemDark = matchMedia("(prefers-color-scheme: dark)");
const newSession = (folderId: string): Session => ({ id: "", folderId, name: "", host: "", protocol: "ssh", favorite: false, description: "", tags: [], meta: {}, settings: {} });
let serial = 0;
const mac = navigator.platform.startsWith("Mac");
const isPlain = (protocol: string) => protocol === "telnet" || protocol === "tcp";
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
  const [commands, setCommands] = useState<Command[]>([]);
  const [menu, setMenu] = useState<MenuAt | null>(null);
  const [side, setSide] = useState(() => ({ open: true, width: 260 }));
  const [files, setFiles] = useState(false);
  const [pad, setPad] = useState(false);
  const [marked, setMarked] = useState<Highlight[]>([]); // until the window closes
  const keys = useRef<KeyMap[]>([]);
  const [keyList, setKeyList] = useState<KeyMap[]>([]);
  keys.current = keyList;
  const [find, setFind] = useState(0); // counts requests; 0 is closed
  const [toast, setToast] = useState<{ text: string; error: boolean } | null>(null);
  const search = useRef<HTMLInputElement>(null);
  const work = useRef<HTMLDivElement>(null);

  const isDark = prefs.theme === "dark" || (prefs.theme === "system" && osDark);
  setLanguage(prefs.language);
  const live = useRef({ panes, tabs, current, prefs, isDark, tree, files });
  live.current = { panes, tabs, current, prefs, isDark, tree, files };

  const say = useCallback((text: string, error = false) => setToast({ text, error }), []);
  const fail = useCallback((e: unknown) => say(message(e), true), [say]);
  useEffect(() => { if (toast && !toast.error) { const h = setTimeout(() => setToast(null), 4000); return () => clearTimeout(h); } }, [toast]);

  const reload = useCallback(() => api.tree().then((x) => { setTree(x); setVersion((v) => v + 1); }, fail), [fail]);
  useEffect(() => {
    const load = () => api.commands().then(setCommands, fail);
    void reload();
    const loadKeys = () => api.keys().then(setKeyList, fail);
    void load();
    void loadKeys();
    const off = Events.On("changed", (e) => {
      if (e.data === "sessions") void reload();
      if (e.data === "commands") void load();
      if (e.data === "keys") void loadKeys();
      if (e.data === "preferences") api.preferences().then(setPrefs, fail);
    });
    const os = () => setOsDark(systemDark.matches);
    systemDark.addEventListener("change", os);
    return () => { off(); systemDark.removeEventListener("change", os); };
  }, [reload, fail]);
  useEffect(() => {
    // Marked texts work without the user's own rules.
    setRules({ highlight: true, highlights: [...marked, ...(prefs.highlight ? prefs.highlights : [])] });
    document.documentElement.dataset.theme = isDark ? "dark" : "light";
    for (const p of Object.values(live.current.panes)) p.term.apply(prefs, isDark);
  }, [prefs, isDark, marked]);

  // Saved as off, or the same rule would strike again at the next start.
  useEffect(() => onSlowRule(() => {
    say(t("Highlighting was turned off because a rule is too slow."), true);
    api.savePreferences({ ...live.current.prefs, highlight: false }).catch(fail);
  }), [say, fail]);

  // ---- panes and tabs ----
  const create = (spec: Spec, title: string, detail: string, plain = false, id = uid(), idle = false): Pane => {
    const patch = (x: Partial<Pane>) => setPanes((all) => (all[id] ? { ...all, [id]: { ...all[id], ...x } } : all));
    const term: Term = new Term(spec, live.current.prefs, live.current.isDark, {
      state: (state) => {
        patch({ state });
        if (state !== "connecting") setAsks((a) => a.filter((x) => x.pane !== id));
        // The protocol may have been changed since the terminal was opened.
        if (state === "connecting" && "sessionId" in spec) api.session(spec.sessionId).then((s) => patch({ plain: isPlain(s.protocol) }), () => {});
        if (state === "connected" && "sessionId" in spec) void reload();
      },
      question: (qid, q) => setAsks((a) => [...a, { pane: id, id: qid, q }]),
      withdrawn: (qid) => setAsks((a) => a.filter((x) => x.pane !== id || x.id !== qid)),
      confirmPaste: (text) => new Promise((ok) => {
        const n = lineCount(text);
        setConfirm({ title: t("Paste {n} lines?", { n }), submit: t("Paste"), run: () => { ok(true); }, cancel: () => ok(false),
          body: <><p>{t("Each line runs as soon as it is pasted.")}</p><pre>{showHidden(text)}</pre></> });
      }),
      link: (raw) => {
        // The parsed form shows look-alike letters in the host name as xn--.
        let url: string;
        try { url = new URL(raw).href; } catch { return; }
        setConfirm({ title: t("Open link?"), submit: t("Open"), body: <p className="mono finger">{showHidden(url)}</p>, run: () => api.openURL(url) });
      },
      log: (log) => patch({ log }),
      files: (files) => patch({ files }),
      key: (e) => {
        const name = keys.current.length ? keyOf(e) : "", k = name && keys.current.find((x) => x.key === name);
        if (!k) return false;
        if (!k.menu) term.type(unescape(k.text));
        else if (!e.repeat && isAction(k.menu)) runRef.current(k.menu);
        return true;
      },
      focus: () => setTabs((all) => all.map((x) => (x.focus !== id && leaves(x.layout).includes(id) ? { ...x, focus: id } : x))),
    }, idle);
    return { id, title, detail, state: idle ? "closed" : "connecting", term, plain, log: "off", files: "" };
  };
  const addTab = (p: Pane) => {
    setPanes((all) => ({ ...all, [p.id]: p }));
    setTabs((all) => [...all, { id: p.id, layout: { pane: p.id }, focus: p.id }]);
    setCurrent(p.id);
  };
  // The tabs of the last run come back, but nothing that was typed in them.
  const [restored, setRestored] = useState(false);
  const revive = (json: string, connect: boolean) => {
    const s = readLayout(json, uid);
    const made = Object.fromEntries(Object.entries(s.panes).map(([id, p]) => [id, create(p.spec, p.title, p.detail, p.plain, id, !connect)]));
    setPanes((all) => ({ ...made, ...all }));
    return s;
  };
  const openLayout = (json: string, connect: boolean) => {
    const s = revive(json, connect);
    if (!s.tabs.length) return;
    setTabs((all) => [...all, ...s.tabs]);
    setCurrent(s.current);
  };
  const layoutNow = () => saveLayout({ current, tabs, panes: Object.fromEntries(Object.values(panes).map((p) => [p.id, { ...p, spec: p.term.spec }])) });
  useEffect(() => {
    api.takeLayout().then((json) => {
      if (!json) return;
      const s = revive(json, live.current.prefs.restore === "connect");
      if (!s.tabs.length) return;
      setTabs((all) => [...s.tabs, ...all]);
      setCurrent((c) => c || s.current);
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
    for (const i of items) addTab(create({ sessionId: i.id }, i.name, i.host, isPlain(i.protocol)));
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
    if (p.state === "connected") setConfirm({ title: t("Close terminal"), submit: t("Close"), body: <p>{t("Close “{name}”? The connection will be dropped.", { name: p.title })}</p>, run: () => drop(id) });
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
  const sendCommand = (raw: string, enter: boolean, ask: boolean, scope: Scope): boolean => {
    const l = live.current, { tab, pane } = active(), text = cleanPaste(raw);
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
      for (const p of up) void p.term.command(text, enter).then((all) => { if (!all) say(t("Not every line was sent to {name}. It disconnected or asked for a password.", { name: p.title }), true); });
    };
    const risky = isRisky(text);
    if (!many && !ask && !risky) run();
    else setConfirm({ title: up.length === 1 ? t("Send to {name}?", { name: up[0].title }) : t("Send to {n} terminals?", { n: up.length }), submit: t("Send"), danger: risky, run,
      body: <>{risky && <p className="error">{t("The command may restart equipment or delete something.")}</p>}{text && <pre>{showHidden(text)}</pre>}<p className="note">{enter ? t("Enter is pressed afterwards.") : t("Enter is not pressed afterwards.")}{many && <><br />{up.map((p) => p.title).join(", ")}</>}</p></> });
    return !secret;
  };
  const canSend = (scope: Scope) => { const x = tabs.find((y) => y.id === current); return !!x && targets(tabs, panes, x, scope).length > 0; };

  // Keyboard focus follows the active pane.
  const tab = tabs.find((x) => x.id === current);
  // A question is only shown for the pane in use. One that popped up while the
  // user typed elsewhere could receive a password meant for another server.
  const ask = tab && asks.find((a) => a.pane === tab.focus);
  const waits = (id: string) => asks.some((a) => a.pane === id);
  const busy = !!dialog || !!confirm || !!ask;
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

  // ---- menu commands ----
  const run = (a: string) => {
    if (a.startsWith("open:")) return setWaiting((all) => [...all, JSON.parse(a.slice(5)) as Opening]);
    if (a === "copy" || a === "paste") return void clipboard(a).catch(fail);
    if (document.querySelector("dialog[open]")) return;
    const { tab, pane } = active();
    const step = (n: number) => { const l = live.current; const i = l.tabs.findIndex((x) => x.id === l.current); if (l.tabs.length) setCurrent(l.tabs[(i + n + l.tabs.length) % l.tabs.length].id); };
    const zoom = (n: number) => { const p = live.current.prefs; api.savePreferences({ ...p, fontSize: Math.min(72, Math.max(6, p.fontSize + n)) }).catch(fail); };
    switch (a) {
      case "new-session": return setDialog({ k: "session", v: newSession("") });
      case "quick": case "credentials": case "keys": case "hostkeys": case "settings": return setDialog({ k: a });
      case "commands": case "highlight": case "layouts": case "open-list": case "key-map": return setDialog({ k: a });
      case "log": case "log-pause": {
        if (!pane) return;
        if (pane.state !== "connected") return say(t("No connected terminals"), true);
        if (a === "log") return pane.term.logging(pane.log === "off" ? "on" : "off");
        return pane.log === "off" ? say(t("There is no log to pause"), true) : pane.term.logging(pane.log === "on" ? "pause" : "resume");
      }
      case "files": {
        if (!live.current.files && !pane?.files) return say(pane?.state === "connected" ? t("Files can only be moved over SSH") : t("Connect to a server first"), true);
        if (live.current.files) focusTerm();
        return setFiles((x) => !x);
      }
      case "scratchpad": { if (pad) focusTerm(); return setPad((x) => !x); }
      case "disconnect": return pane && disconnect(pane);
      case "break": return pane?.term.sendBreak();
      case "command-bar": { const p = live.current.prefs; if (p.commandBar) focusTerm(); return void api.savePreferences({ ...p, commandBar: !p.commandBar }).catch(fail); }
      case "local": return openLocal();
      case "backup": return void api.backup().then((p) => p && say(`${t("Backup saved")}: ${p}`), fail);
      case "import": case "import-openssh": return void api.readImport(a === "import-openssh").then((v) => v && setDialog({ k: "import", v }), fail);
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
    setMarked((all) => (all.some((x) => x.pattern === pattern) || all.length > 20 ? all : [...all, { pattern, color: colours[all.length % 6], case: false }]));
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
      { label: t("Files"), off: !p.files, run: () => { p.term.focus(); setFiles(true); } }, null,
      { label: t("Split right"), run: () => splitPane("row") }, { label: t("Split down"), run: () => splitPane("col") }, null, { label: t("Disconnect"), off: p.state === "closed", run: () => disconnect(p) }, { label: t("Close terminal"), run: () => close(p.id) }] });
  };

  const closeMenu = useCallback(() => setMenu(null), []);

  const layouts = useMemo(() => tabs.map((x) => ({ id: x.id, ...measure(x.layout) })), [tabs]);
  const pane = tab && panes[tab.focus];
  const pct = (n: number) => `${n * 100}%`;
  const stateText = { connecting: t("Connecting"), connected: t("Connected"), closed: t("Disconnected") };
  return (
    <div className="app">
      <header className="toolbar">
        <button title={t("Toggle session list")} aria-label={t("Toggle session list")} aria-pressed={side.open} onClick={() => run("sidebar")}><Icon name="sidebar" /></button>
        <button onClick={() => run("new-session")}><Icon name="plus" />{t("New session")}</button>
        <button onClick={() => act.editFolder(null, "")}><Icon name="folder" />{t("New folder")}</button>
        <button onClick={() => run("quick")}><Icon name="bolt" />{t("Quick connect")}</button>
        <button onClick={openLocal}><Icon name="terminal" />{t("Local terminal")}</button>
        <span className="grow" />
        <button aria-pressed={files} disabled={!files && !pane?.files} onClick={() => run("files")}><Icon name="file" />{t("Files")}</button>
        <button aria-pressed={pad} onClick={() => run("scratchpad")}><Icon name="note" />{t("Scratchpad")}</button>
        <button disabled={!pane} title={t("Split right")} aria-label={t("Split right")} onClick={() => run("split-right")}><Icon name="right" /></button>
        <button disabled={!pane} title={t("Split down")} aria-label={t("Split down")} onClick={() => run("split-down")}><Icon name="down" /></button>
      </header>
      <main>
        <div className="side" hidden={!side.open} style={{ width: side.width }}><Sidebar tree={tree} version={version} act={act} searchRef={search} /></div><div className="grip" hidden={!side.open} onPointerDown={resizeSide} />
        <section className="work">
          {tabs.length > 0 && <div className="tabbar" role="tablist">{tabs.map((x) => {
            const p = panes[x.focus], all = leaves(x.layout), on = x.id === current, wait = all.some(waits);
            const pick = () => { setCurrent(x.id); if (on) focusTerm(); };
            const key = (e: React.KeyboardEvent) => {
              if (e.key === "Enter" || e.key === " ") { e.preventDefault(); return pick(); }
              const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
              if (!step) return;
              const list = [...e.currentTarget.closest(".tabbar")!.querySelectorAll<HTMLElement>("[role=tab]")];
              list[(list.indexOf(e.currentTarget as HTMLElement) + step + list.length) % list.length].focus();
            };
            return p && <div key={x.id} role="none" className={`tab${on ? " on" : ""}`} title={p.detail || p.title} onAuxClick={(e) => e.button === 1 && close(x.focus)}>
              <div role="tab" tabIndex={on ? 0 : -1} aria-selected={on} aria-controls="panes" className="name" onClick={pick} onKeyDown={key}>
                <i className={`dot ${wait ? "wait" : p.state}`} role="img" aria-label={wait ? t("Waiting for you") : stateText[p.state]} /><span>{p.title}</span>{all.length > 1 && <small>{all.length}</small>}</div>
              <button aria-label={`${t("Close terminal")}: ${p.title}`} onClick={() => close(x.focus)}><Icon name="close" /></button></div>;
          })}</div>}
          <div className="panes" id="panes" role="tabpanel" ref={work}>
            {layouts.flatMap((l) => Object.entries(l.rects).map(([id, r]) => {
              const p = panes[id], on = l.id === current, many = Object.keys(l.rects).length > 1;
              return p && <div key={id} className={`pane${many && tab?.focus === id ? " focus" : ""}${many ? " many" : ""}`} hidden={!on} onContextMenu={(e) => paneMenu(e, p)} onMouseDown={(e) => middle(e, p)} onAuxClick={(e) => middle(e, p)}
                style={{ left: pct(r.x), top: pct(r.y), width: pct(r.w), height: pct(r.h) }}><Host term={p.term} visible={on} />
                {waits(id) && tab?.focus !== id && <button className="primary waiting" onClick={() => p.term.focus()}>{t("Waiting for you")}</button>}</div>;
            }))}
            {layouts.find((l) => l.id === current)?.dividers.map((d) => <div key={d.path || "root"} className={`divider ${d.dir}`} style={{ left: pct(d.x), top: pct(d.y), width: d.w ? pct(d.w) : undefined, height: d.h ? pct(d.h) : undefined }} onPointerDown={(e) => dragDivider(e, d.path, d.dir, d.start, d.span)} />)}
            {!tabs.length && <div className="empty"><Logo /><p>{t("Create a session or connect directly to a host.")}</p>
              <div><button className="primary" onClick={() => run("new-session")}>{t("New session")}</button><button onClick={() => run("quick")}>{t("Quick connect")}</button></div></div>}
            {find > 0 && pane && <FindBar key={pane.id} term={pane.term} again={find} onClose={() => setFind(0)} />}
          </div>
          {prefs.commandBar && <CommandBar commands={commands} can={canSend} send={sendCommand} edit={() => run("commands")} onClose={() => run("command-bar")} />}
        </section>
        {files && (pane?.files ? <FilesPanel key={pane.files} term={pane.files} title={pane.title} onClose={() => run("files")} />
          : <aside className="files" aria-label={t("Files")}><header><strong>{t("Files")}</strong><button aria-label={t("Close")} onClick={() => run("files")}><Icon name="close" /></button></header><p className="note">{t("Files are shown when the terminal is connected with SSH.")}</p></aside>)}
        {pad && <Scratchpad can={pane?.state === "connected"} send={(text) => { pane?.term.paste(text).catch(fail); }} onClose={() => run("scratchpad")} />}
      </main>
      <footer className="status"><span>{pane ? <><i className={`dot ${pane.state}`} />{stateText[pane.state]}</> : "GeekTerm"}</span>{pane && <span>{pane.title}{pane.detail && pane.detail !== pane.title ? ` · ${pane.detail}` : ""}</span>}{pane?.plain && <span className="error">{t("Not encrypted")}</span>}{pane && pane.log !== "off" && <span className={pane.log === "on" ? "rec" : ""}>{pane.log === "on" ? `● ${t("Logging")}` : t("Log paused")}</span>}<span className="grow" />{pane && <span>UTF-8 · xterm</span>}</footer>
      {toast && <div className={`toast${toast.error ? " bad" : ""}`} role={toast.error ? "alert" : "status"}><span>{toast.text}</span><button aria-label={t("Close")} onClick={() => setToast(null)}><Icon name="close" /></button></div>}
      {menu && <ContextMenu at={menu} onClose={closeMenu} />}
      {dialog?.k === "session" && <SessionDialog initial={dialog.v} folders={tree.folders} onClose={() => setDialog(null)} />}
      {dialog?.k === "folder" && <FolderDialog initial={dialog.v} folders={tree.folders} onClose={() => setDialog(null)} />}
      {dialog?.k === "several" && <SeveralDialog items={dialog.v} done={dialog.done} onClose={() => setDialog(null)} />}
      {dialog?.k === "import" && <ImportDialog v={dialog.v} onClose={() => setDialog(null)} done={(n) => say(t("{n} sessions were imported", { n }))} />}
      {dialog?.k === "keys" && <KeysDialog server={pane?.files ? { term: pane.files, title: pane.title } : null} onClose={() => setDialog(null)} />}
      {dialog?.k === "credentials" && <CredentialsDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "hostkeys" && <HostKeysDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "settings" && <SettingsDialog prefs={prefs} onClose={() => setDialog(null)} />}
      {dialog?.k === "commands" && <CommandsDialog initial={commands} onClose={() => setDialog(null)} />}
      {dialog?.k === "highlight" && <HighlightDialog prefs={prefs} onClose={() => setDialog(null)} />}
      {dialog?.k === "layouts" && <LayoutsDialog now={tabs.length ? layoutNow() : ""} open={openLayout} onClose={() => setDialog(null)} />}
      {dialog?.k === "open-list" && <OpenDialog panes={tabs.flatMap((x) => leaves(x.layout)).flatMap((id) => panes[id] ? [{ id, title: panes[id].title, detail: panes[id].detail, state: panes[id].state, waits: waits(id) }] : [])} show={(id) => { setDialog(null); show(id); }} act={actOn} onClose={() => setDialog(null)} />}
      {dialog?.k === "key-map" && <MappingDialog initial={keyList} onClose={() => setDialog(null)} />}
      {dialog?.k === "quick" && <QuickDialog onClose={() => setDialog(null)} onConnect={openQuick} />}
      {ask && <QuestionDialog key={`${ask.pane}:${ask.id}`} q={ask.q} reply={(ok, v, remember) => { panes[ask.pane]?.term.reply(ask.id, ok, v, remember); setAsks((a) => a.filter((x) => x !== ask)); }} />}
      {confirm && <Modal key={confirm.title} title={confirm.title} submit={confirm.submit} danger={confirm.danger} onClose={() => { confirm.cancel?.(); setConfirm(null); }} onSubmit={async () => { await confirm.run(); setConfirm(null); }}>{confirm.body}</Modal>}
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
