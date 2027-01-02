import { Clipboard, Events, Window } from "@wailsio/runtime";
import { flushSync } from "react-dom";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, message, type Command, type Effective, type Equipment, type Folder, type Highlight, type Item, type KeyMap, type Move, type Opening, type Preferences, type Preview, type ScheduleEnd, type ScriptEvent, type Session, type Settings, type Transfer, type Tree, type LockState, type OwnScheme, type Restored, type UpdateState } from "./api";
import { KeysDialog } from "./keys";
import { charsetName, CredentialsDialog, FolderDialog, QuestionDialog, MoveToDialog, QuickDialog, SessionDialog, SeveralDialog } from "./dialogs";
import { has, NAMES, offFor, setOff, type Fn } from "./features";
import { openAtFunctions, SettingsDialog } from "./settings";
import { SchemesDialog } from "./schemes-dialog";
import { HostKeysDialog } from "./hostkeys";
import { StartupDialog } from "./startup";
import { ProxiesDialog } from "./proxies";
import { InventoryDialog } from "./inventory";
import { endText, SchedulesDialog } from "./schedules";
import { LockDialog } from "./lock";
import { setOwn, themeOf } from "./schemes";
import { isShut, useShut } from "./shut";
import { type Offer, CommandBar, CommandsDialog, FillDialog, HighlightDialog, MAX_RULES, type Scope } from "./commands";
import { SCRIPT, USUAL, isAction, LayoutsDialog, MappingDialog, OpenDialog, Scratchpad, type Act } from "./desk";
import { DataDialog, SyncDialog } from "./data";
import { BackupDone, RestoreDialog, RestoredDialog } from "./restore";
import { Welcome } from "./welcome";
import { FilesPanel } from "./files";
import { offerText, reach, reachAbove, MoveDialog, MoveStrip, OfferStrip, TftpDialog, TftpSign, useMoves, useTftp } from "./moves";
import { nextArea } from "./areas";
import { announce } from "./spoken";
import { findAndShow } from "./find";
import { MEASURES, NetPanel, type Asked } from "./nettools";
import { ReportDialog } from "./report";
import { UpdateDialog } from "./update";
import { SaveTemplateDialog, TemplatesDialog } from "./templates";
import { Palette } from "./palette";
import { language, loadLanguage, setLanguage, t, terr } from "./i18n";
import { putAsk, type Ask, around, arrange, beside, best, cleanPaste, grow, place, roomy, shift, spotAt, swap, type Rect, type Side, type Spot, fill, isRisky, keyOf, lineCount, literal, measure, moveTo, panes as leaves, readLayout, remove, saveLayout, setRatio, showHidden, split, statusOf, unescape, tooOld, variables, withoutPane, worst, type Hits, type Layout, type Quick, type Status } from "./logic";
import { onSlowRule, setRules } from "./highlight";
import { Sidebar } from "./Sidebar";
import { ConfigPanel, useReads } from "./configs";
import { useChanges } from "./send";
import { isRiskyScript } from "./steps";
import { forgetDiagnosis } from "./diagnose";
import { ScriptsPanel, useRuns } from "./scripts";
import { Term, type Device, type LogState, type Mark, type Retry, type Spec, type State } from "./term";
import { ExportDialog, ImportDialog, ImportFrom } from "./transfer";
import { Start } from "./start";
import { RetryStrip, Toasts, useEnded, WrongStrip, wrongText, type Said } from "./notice";
import { atHome, meet, named, type Met, sameDevice } from "./guard";
import { carry, CarryLayer, PlaceDialog, useAim } from "./snap";
import { chosen, setChosen, shortcut, withKey, lacksTerminal } from "./shortcuts";
import { ContextMenu, drag, Icon, keep, kept, Modal, Splitter, statusText, useTurn, type MenuAt } from "./ui";

interface Pane { id: string; title: string; detail: string; state: State; term: Term; plain: boolean; log: LogState; files: string; run: string; again: boolean; next?: Retry; mark: Mark; offer: "" | "send" | "receive"; scheme: string; kind: string; keys: KeyMap[]; charset: string; /** Marked as production. */ guarded: boolean; known: string[]; device: Device }
interface Tab { id: string; layout: Layout; focus: string; /** One that is shown alone. */ max?: string }
/** The page with the ping graph, MTR and iperf3. ask: what it was opened for, the last time. */
interface Meter { on: boolean; at: number; full: boolean; name: string; live: boolean; ask: Asked }
interface Confirm { title: string; body: ReactNode; submit: string; danger?: boolean; run: () => Promise<void> | void; cancel?: () => void }
type Dock = "" | "files" | "scratchpad" | "scripts" | "configs" | "network";
type Dialog = { k: "session"; v: Session; page?: number; from?: string; /** The terminal it was asked for in. */ pane?: string } | { k: "move-to"; name: string; not?: string; land: (folder: string) => Promise<void> } | { k: "folder"; v: Folder } | { k: "import"; v: Preview } | { k: "export"; id: string } | { k: "template"; v: Session } | { k: "several"; v: Item[]; done: () => void } | { k: "fill"; v: Command; scope: Scope } | { k: "credentials" | "keys" | "startup" | "hostkeys" | "proxies" | "inventory" | "schedules" | "settings" | "quick" | "commands" | "highlight" | "layouts" | "open-list" | "key-map" | "palette" | "tftp" | "update" | "templates" | "import-from" | "report" | "data" | "sync" | "welcome" | "restore" } | { k: "restored"; v: Restored } | { k: "backup-done"; path: string } | { k: "place"; what: Layout; focus: string; name: string } | { k: "modem"; pane: Pane } | { k: "lock"; v: LockState } | { k: "schemes"; v: OwnScheme[] } | null;

const systemDark = matchMedia("(prefers-color-scheme: dark)");
const newSession = (folderId: string): Session => ({ id: "", folderId, name: "", host: "", protocol: "ssh", favorite: false, description: "", tags: [], meta: {}, settings: {} });
let serial = 0;
const mac = navigator.platform.startsWith("Mac");
const isPlain = (protocol: string) => protocol === "telnet" || protocol === "tcp";
const clampDock = (n: number) => Math.min(800, Math.max(260, n)), clampSide = (n: number) => Math.min(560, Math.max(180, n));
const ROOM = 480; // the least a terminal must have beside a panel, before the session list gives way
/** Goes to one in the tab. When another is shown alone, it takes its place. */
const turnTo = (x: Tab, id: string): Tab => ({ ...x, focus: id, ...(x.max && { max: id }) });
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

/** Whether a terminal on production equipment is where it should be; "" for all others. */
const seenAs = (p: Pane): Met => (p.state === "connected" ? meet({ title: p.title, known: p.known, home: p.device.home, now: p.device.now, raw: p.device.raw }) : "");
const metOf = (p: Pane): Met => (p.guarded ? seenAs(p) : "");
const wrong = (p: Pane) => { const m = metOf(p); return m === "other" || m === "moved" ? m : ""; };
const usualName = (p: Pane) => p.device.home || p.known.at(-1) || p.title;

/** Names the production equipment that something is about to be sent to. */
function Where({ to }: { to: Pane[] }) {
  const all = to.filter((p) => p.guarded);
  return all.length > 0 && <div className="onprod"><Icon name="guard" /><ul aria-label={t("Production")}>{all.map((p) => { const bad = wrong(p); return <li key={p.id}>{bad && <b className="off"><Icon name="alert" />{wrongText(bad, p.device.now, usualName(p))}</b>}<span className={bad ? "" : "only"}>{t("Production")}: {p.title}</span></li>; })}</ul></div>;
}

/** What a session chooses itself, and what it gets from its folders. */
const ownSettings = async (id: string, seen?: (s: Session) => void): Promise<[Settings, Effective]> => { const s = await api.session(id); seen?.(s); return [s.settings, await api.inherited(s.folderId)]; };

export function App({ initial, fresh }: { initial: Preferences; /** Somebody who is new. */ fresh?: boolean }) {
  const [saved, setPrefs] = useState(initial), [preview, setPreview] = useState<Partial<Preferences> | null>(null);
  const prefs = useMemo(() => ({ ...saved, ...preview }), [saved, preview]);
  const prefsNow = useRef(saved), going = useRef<Record<string, unknown>>({}); // the terminals that have given their connection to a file
  prefsNow.current = saved;
  const [osDark, setOsDark] = useState(systemDark.matches);
  const [tree, setTree] = useState<Tree>({ folders: [], rootCount: 0, favorites: [], recent: [] });
  const [version, setVersion] = useState(0);
  const [panes, setPanes] = useState<Record<string, Pane>>({});
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [current, setCurrent] = useState("");
  const [dialog, setDialog] = useState<Dialog>(fresh ? { k: "welcome" } : null);
  const [confirm, setConfirm] = useState<Confirm | null>(null);
  const [asks, setAsks] = useState<Ask[]>([]);
  const [commands, setCommands] = useState<Command[]>([]);
  const [gear, setGear] = useState<Equipment[]>([]);
  const [owned, setOwned] = useState(0); // counts changes to the user's own colours
  const shut = useShut();
  const [menu, setMenu] = useState<MenuAt | null>(null);
  const [side, setSide] = useState(() => kept("side", { open: true, width: 260 }));
  useEffect(() => { const h = setTimeout(() => keep("side", side), 300); return () => clearTimeout(h); }, [side]);
  // One panel at a time, or there would be no room for the terminal.
  const [dock, setDock] = useState<Dock>(""), [dockWidth, setDockWidth] = useState(() => kept("dock", 360));
  useEffect(() => { const h = setTimeout(() => keep("dock", dockWidth), 300); return () => clearTimeout(h); }, [dockWidth]);
  // In a narrow window a panel takes the place of the session list, which is
  // then shown on top of the terminal for as long as it is used.
  const [room, setRoom] = useState(innerWidth), [peek, setPeek] = useState(false), whole = useRef<HTMLElement>(null);
  useLayoutEffect(() => { const el = whole.current!, o = new ResizeObserver(() => setRoom(el.clientWidth)); o.observe(el); return () => o.disconnect(); }, []);
  const tight = !!dock && side.open && room - side.width - dockWidth < ROOM, sideShown = side.open && (!tight || peek);
  // The list may not be made so wide that it has to give way itself.
  const sideMax = dock ? Math.max(180, Math.min(560, room - dockWidth - ROOM)) : 560;
  useEffect(() => { if (!tight && peek) setPeek(false); }, [tight, peek]);
  const into = useRef(false); // the list was asked for; on top of the terminal it takes the keyboard
  useEffect(() => {
    if (into.current && sideShown && tight) document.querySelector<HTMLElement>(".sidebar .tree")?.focus();
    into.current = false;
  }, [sideShown, tight]);
  const [dockLeft, setDockLeft] = useState(() => kept("dockLeft", false));
  useEffect(() => keep("dockLeft", dockLeft), [dockLeft]);
  setOff(saved.off);
  const files = dock === "files", pad = dock === "scratchpad", scripts = dock === "scripts", configs = dock === "configs", network = dock === "network";
  const [runs, clearRuns] = useRuns(), [reads, clearReads] = useReads(), [changes, clearChanges] = useChanges(Object.values(panes).map((p) => p.run));
  const [marked, setMarked] = useState<Highlight[]>([]); // until the window closes
  const keys = useRef<KeyMap[]>([]);
  const [keyList, setKeyList] = useState<KeyMap[]>([]);
  keys.current = keyList;
  const [find, setFind] = useState(0); // counts requests; 0 is closed
  const [toasts, setToasts] = useState<Said[]>([]);
  const [spoken, setSpoken] = useState(""); // for screen readers
  const words = useRef<string[]>([]), soon = useRef(0);
  /** What happens at once is read as one message, or only the last would be heard. */
  const hear = useCallback((text: string) => {
    words.current = [...words.current.filter((x) => x !== text), text].slice(-6);
    clearTimeout(soon.current);
    soon.current = window.setTimeout(() => { const all = words.current.join(". "); announce(all); setSpoken((old) => (old === all ? `${all}\u00a0` : all)); words.current = []; }, 250);
  }, []);
  const search = useRef<HTMLInputElement>(null), inFolder = useRef(""); // the folder in use in the session list
  const work = useRef<HTMLDivElement>(null);

  const isDark = prefs.theme === "dark" || (prefs.theme === "system" && osDark);
  // The old language is shown until the texts of the new one have been read.
  const [spokenNow, heard] = useState("");
  if (!setLanguage(prefs.language)) void loadLanguage(prefs.language).then(() => heard(prefs.language), () => {});
  const [renewal, setRenewal] = useState<UpdateState | null>(null); // a new version of GeekTerm
  // A tab of its own beside the terminals. What it measures goes on while another tab is shown.
  const [meter, setMeter] = useState<Meter | null>(null), measuring = !!meter?.on, wide = measuring && !!meter?.full;
  const live = useRef({ panes, tabs, current, prefs, isDark, tree, files, tight, meter });
  live.current = { panes, tabs, current, prefs, isDark, tree, files, tight, meter };

  // An error stays until it is closed; the rest go by themselves.
  const unsay = useCallback((id: number) => setToasts((all) => all.filter((x) => x.id !== id)), []);
  const say = useCallback((text: string, error = false, act?: Said["act"]) => {
    const id = ++serial;
    announce(text);
    setToasts((all) => {
      const same = all.find((x) => x.text === text && x.error === error);
      const next = [...all.filter((x) => x !== same), { id, text, error, act, n: (same?.n ?? 0) + 1 }];
      while (next.length > 4) next.splice(Math.max(0, next.findIndex((x) => !x.error)), 1);
      return next;
    });
  }, []);
  const fail = useCallback((e: unknown) => say(message(e), true), [say]);
  // Shown on the icon, if the user is working in another program.
  const away = useCallback((what: string) => { void api.tell(what).catch(() => {}); }, []);
  const [here, setHere] = useState(() => document.hasFocus());
  useEffect(() => {
    const look = () => setHere(document.hasFocus());
    addEventListener("focus", look); addEventListener("blur", look);
    return () => { removeEventListener("focus", look); removeEventListener("blur", look); };
  }, []);

  const reload = useCallback(() => api.tree().then((x) => { setTree(x); setVersion((v) => v + 1); }, fail), [fail]);
  // Many sessions may connect at once, and each has a new place among the recent.
  const later = useRef(0);
  const reloadSoon = useCallback(() => { later.current ||= window.setTimeout(() => { later.current = 0; void reload(); }, 400); }, [reload]);
  useEffect(() => {
    const load = () => api.commands().then(setCommands, fail);
    void reload();
    const loadKeys = () => api.keys().then(setKeyList, fail);
    void load();
    void loadKeys();
    api.equipment().then(setGear, fail);
    const off = Events.On("changed", (e) => {
      if (e.data === "sessions") {
        void reload();
        for (const p of Object.values(live.current.panes)) if ("sessionId" in p.term.spec) {
          const id = p.term.spec.sessionId;
          // One that is connected is still at the old address, and takes the new one when it connects again.
          void p.term.follow(() => ownSettings(id, (s) => setPanes((all) => { const x = all[p.id]; return x?.state === "closed" && (x.title !== s.name || x.detail !== s.host) ? { ...all, [p.id]: { ...x, title: s.name, detail: s.host } } : all; })));
        }
      }
      if (e.data === "commands") void load();
      if (e.data === "keys") void loadKeys();
      if (e.data === "schemes") api.schemes().then((l) => { setOwn(l); setOwned((n) => n + 1); }, fail);
      if (e.data === "preferences") api.preferences().then(setPrefs, fail);
    });
    api.update().then(setRenewal, fail);
    const news = Events.On("update", (e) => setRenewal(e.data as UpdateState));
    const ran = Events.On("schedule", (e) => { const x = e.data as ScheduleEnd; say(endText(x), !!x.error || x.failed > 0); away(endText(x)); });
    const os = () => setOsDark(systemDark.matches);
    systemDark.addEventListener("change", os);
    return () => { off(); ran(); news(); systemDark.removeEventListener("change", os); };
  }, [reload, fail, say, away]);
  useEffect(() => {
    // Marked texts work without the user's own rules.
    setRules([...marked, ...(prefs.highlight ? prefs.highlights : [])], prefs.highlight ? Object.fromEntries(gear.map((k) => [k.id, k.marks])) : {});
    const root = document.documentElement, colours = themeOf(prefs, isDark);
    root.dataset.theme = isDark ? "dark" : "light";
    root.style.setProperty("--term", colours.background);
    root.style.setProperty("--term-text", colours.foreground);
    for (const p of Object.values(live.current.panes)) p.term.apply(prefs, isDark);
  }, [prefs, isDark, marked, owned, gear, spokenNow]); // the terminals have texts for screen readers too

  useEffect(() => { void Window.SetZoom(prefs.uiSize / 100).catch(() => {}); }, [prefs.uiSize]);

  // Saved as off, or the same rule would strike again at the next start.
  useEffect(() => onSlowRule(() => {
    say(t("Highlighting was turned off because a rule is too slow."), true);
    api.changePreferences({ highlight: false }).catch(fail);
  }), [say, fail]);

  // ---- panes and tabs ----
  const create = (spec: Spec, title: string, detail: string, plain = false, id = uid(), idle = false, ticket = ""): Pane => {
    let mine: KeyMap[] = []; // keys of the session itself
    let asked = 0; // the last question
    const patch = (x: Partial<Pane>) => setPanes((all) => (all[id] ? { ...all, [id]: { ...all[id], ...x } } : all));
    const term: Term = new Term(spec, live.current.prefs, live.current.isDark, {
      state: (state, why) => {
        patch({ state });
        if (state !== "connecting") hear(`${title}: ${state === "connected" ? t("Connected") : t("Disconnected")}${why ? `: ${why}` : ""}`);
        // Also when it connects again: what the connection before asked is void.
        setAsks((a) => a.filter((x) => x.pane !== id));
        // The protocol, name or address may have been changed since the terminal was opened.
        if (state === "connecting" && "sessionId" in spec) api.session(spec.sessionId).then((s) => { title = s.name; patch({ plain: isPlain(s.protocol), title, detail: s.host }); }, () => {});
        if (state === "connected" && "sessionId" in spec) reloadSoon();
      },
      question: (qid, q) => {
        // It comes again when the terminal comes back from a move.
        setAsks((a) => putAsk(a, { pane: id, id: qid, q }));
        if (qid === asked) return;
        asked = qid;
        hear(`${title}: ${t("Waiting for you")}`); away(`${id} ${qid}`);
      },
      withdrawn: (qid) => setAsks((a) => a.filter((x) => x.pane !== id || x.id !== qid)),
      mark: (mark) => patch({ mark }),
      lost: () => away(`${id} lost`),
      confirmPaste: (text, required) => new Promise((ok) => {
        const p = live.current.panes[id];
        if (!required && !isRisky(text) && !(p && wrong(p))) return ok(true);
        const n = lineCount(text);
        setConfirm({ title: t("Paste {n} lines?", { n }), submit: t("Paste"), run: () => { ok(true); }, cancel: () => ok(false),
          body: <>{p && <Where to={[p]} />}<p>{t("Each line runs as soon as it is pasted.")}</p><pre>{showHidden(text.slice(0, 20_000))}</pre>{text.length > 20_000 && <p className="note">{t("Only the first part is shown here.")}</p>}</> });
      }),
      moving: () => !!going.current[live.current.panes[id]?.run ?? ""],
      unpasted: (why) => say(why === "offline" ? t("Nothing was pasted, because the terminal is not connected.") : t("Nothing was pasted, because a file is on its way in the terminal."), true),
      link: (raw) => {
        // The parsed form shows look-alike letters in the host name as xn--.
        let url: string;
        try { url = new URL(raw).href; } catch { return; }
        setConfirm({ title: t("Open link?"), submit: t("Open"), body: <p className="mono finger">{showHidden(url)}</p>, run: () => api.openURL(url) });
      },
      log: (log, told) => {
        const was = live.current.panes[id]?.log;
        patch({ log });
        if (told && log === "off" && was && was !== "off") say(t("The log of {name} was stopped", { name: title }), false, { label: t("Show log folder"), run: () => { api.showFolder("logs").catch(fail); } });
      },
      files: (files) => patch({ files }),
      term: (run) => patch({ run, offer: "" }),
      moved: () => { const here = live.current.panes[id]; drop(id); if (here && !ticket) hear(t("{name} is in the other window", { name: title })); },
      stayed: () => say(t("{name} stayed here, as the other window did not take it", { name: title }), true),
      offer: (offer) => { patch({ offer }); if (offer) hear(`${title}: ${offerText(offer)} ${reach()}`); },
      look: (scheme, kind, own, charset) => { mine = own; patch({ scheme, kind, keys: own, charset }); },
      guarded: (guarded, known) => patch({ guarded, known }),
      device: (device) => patch({ device }),
      waiting: (again, next) => { patch({ again, next }); if (next) hear(`${title}: ${t("Connects again by itself")}`); },
      key: (e) => {
        const name = keys.current.length || mine.length ? keyOf(e) : "", k = name && (mine.find((x) => x.key === name) ?? keys.current.find((x) => x.key === name));
        if (!k || k.menu === USUAL) return false;
        if (!k.menu) {
          const text = unescape(k.text), p = live.current.panes[id];
          const go = () => void term.type(text).then((all) => { if (!all) say(t("Not every line was sent to {name}. It disconnected, asked for a password, or GeekTerm was locked.", { name: title }), true); });
          // Without Enter nothing is run yet, and the warning is in sight.
          if (!p || !wrong(p) || !/[\r\n]/.test(text)) go();
          else if (!e.repeat) setConfirm({ title: t("Send to {name}?", { name: title }), submit: t("Send"), run: go, body: <><Where to={[p]} />{!term.secretPrompt && <pre>{showHidden(text)}</pre>}</> });
        }
        else if (e.repeat) return true;
        else if (k.menu === SCRIPT) void scriptRef.current(k.text, id);
        else if (isAction(k.menu)) runRef.current(k.menu);
        return true;
      },
      focus: () => setTabs((all) => all.map((x) => (x.focus !== id && leaves(x.layout).includes(id) ? turnTo(x, id) : x))),
    }, idle, ticket);
    if ("sessionId" in spec) void term.follow(() => ownSettings(spec.sessionId));
    return { id, title, detail, state: idle && !ticket ? "closed" : "connecting", term, plain, log: "off", files: "", run: "", again: false, mark: "", offer: "", scheme: "", kind: "", keys: [], charset: "", guarded: false, known: [], device: { now: "", home: "", hushed: "" } };
  };
  const addTab = (p: Pane, front = true) => {
    setPanes((all) => ({ ...all, [p.id]: p }));
    setTabs((all) => [...all, { id: p.id, layout: { pane: p.id }, focus: p.id }]);
    if (front) goTo(p.id); else setCurrent((c) => c || p.id);
  };
  // The name that is right is kept for the rest of the connection, and a new one for the next.
  const warnedOf = useRef<Record<string, string>>({}), learnt = useRef<Record<string, string>>({});
  useEffect(() => {
    for (const p of Object.values(panes)) {
      // Followed also without the mark, as it may come while the terminal is open.
      const met = seenAs(p), { now, home } = p.device, bad = wrong(p);
      // The next time it is the wrong one, it is told again.
      const right = atHome(met, p.device);
      if (right) p.term.settle(right);
      // Once for each connection, so that one that is forgotten is not back at once.
      if (!home) delete learnt.current[p.id];
      else if (p.guarded && !learnt.current[p.id] && "sessionId" in p.term.spec) {
        learnt.current[p.id] = home;
        if (meet({ title: p.title, known: p.known, home: "", now: home }) === "first") api.knowPrompt(p.term.spec.sessionId, home).catch(fail);
      }
      if (bad && warnedOf.current[p.id] !== now) hear(`${p.title}: ${wrongText(bad, now, usualName(p))} ${reachAbove()}`);
      if (bad) warnedOf.current[p.id] = now; else delete warnedOf.current[p.id];
    }
  }, [panes, fail]);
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
    goTo(s.current);
  };
  /** Terminals that come from another window, with their connections. */
  const arrive = (parcel: string) => {
    const { layout, tickets } = JSON.parse(parcel) as { layout: string; tickets: string[] }, s = readLayout(layout, uid), one = s.tabs[0];
    if (!one || leaves(one.layout).length !== tickets.length) return; // they stay where they are
    const made = Object.fromEntries(leaves(one.layout).map((id, i) => { const p = s.panes[id]; return [id, create(p.spec, p.title, p.detail, p.plain, id, true, tickets[i])]; }));
    forget();
    setPanes((all) => ({ ...all, ...made }));
    setTabs((all) => [...all, one]);
    goTo(one.id);
    setTimeout(focusTerm);
    hear(tickets.length > 1 ? t("{n} terminals came from another window", { n: tickets.length }) : t("{name} came from another window", { name: s.panes[one.focus].title }));
  };
  const arriveRef = useRef(arrive);
  arriveRef.current = arrive;
  useEffect(() => {
    const me = Window.Name(); // events reach every window
    return Events.On("arrive", (e) => { void me.then((n) => { if (e.sender === n) arriveRef.current(e.data as string); }); });
  }, []);
  const layoutNow = () => saveLayout({ current, tabs, panes: Object.fromEntries(Object.values(panes).map((p) => [p.id, { ...p, spec: p.term.spec }])) });
  useEffect(() => {
    api.takeLayout().then(({ layout: json, sessions: begin, error, parcel }) => {
      if (parcel) return arrive(parcel);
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
  /** Shows a tab with terminals. */
  const goTo = (id: string) => { setMeter((m) => m && { ...m, on: false, full: false }); setCurrent(id); };
  /** Nothing while measurements are shown, so that no key or menu does something to a terminal that is out of sight. */
  const active = () => {
    const l = live.current, tab = l.meter?.on ? undefined : l.tabs.find((x) => x.id === l.current);
    return { tab, pane: tab && l.panes[tab.focus] };
  };
  const splitPane = (dir: "row" | "col") => {
    const { tab, pane } = active();
    if (!tab || !pane) return openLocal();
    const p = create(pane.term.spec, pane.title, pane.detail, pane.plain);
    setPanes((all) => ({ ...all, [p.id]: p }));
    setTabs((all) => all.map((x) => (x.id === tab.id ? { ...x, layout: split(x.layout, pane.id, p.id, dir), focus: p.id, max: undefined } : x)));
  };
  const drop = (id: string) => {
    const l = live.current, next = withoutPane(l.tabs, l.current, id);
    l.panes[id]?.term.dispose();
    // Several may go before the page is drawn again, as when a tab moves to
    // another window, and each must see what the one before left.
    const { [id]: _, ...panes } = l.panes;
    live.current = { ...l, panes, ...next };
    setPanes(({ [id]: _, ...rest }) => rest);
    setAsks((a) => a.filter((x) => x.pane !== id));
    setTabs((all) => withoutPane(all, "", id).tabs);
    if (next.current !== l.current) setCurrent(next.current);
  };
  const dropAll = (ids: string[]) => {
    const l = live.current, gone = new Set(ids);
    for (const id of ids) l.panes[id]?.term.dispose();
    setPanes((all) => Object.fromEntries(Object.entries(all).filter(([id]) => !gone.has(id))));
    setAsks((a) => a.filter((x) => !gone.has(x.pane)));
    const left = l.tabs.flatMap((x) => {
      const layout = ids.reduce<Layout | null>((y, id) => y && remove(y, id), x.layout);
      return layout ? [{ ...x, layout, focus: gone.has(x.focus) ? leaves(layout)[0] : x.focus, max: gone.has(x.max ?? "") ? undefined : x.max }] : [];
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
    setTabs((all) => all.map((y) => (y.id === x.id ? turnTo(y, id) : y)));
    goTo(x.id);
  };
  // The user has already agreed in the list.
  const moveTab = (id: string, to: number) => {
    const l = live.current, from = l.tabs.findIndex((x) => x.id === id), next = moveTo(l.tabs, from, to), at = next.findIndex((x) => x.id === id);
    forget();
    setTabs((all) => moveTo(all, all.findIndex((x) => x.id === id), to));
    if (at !== from) hear(t("{name} is tab {i} of {n}", { name: l.panes[next[at].focus]?.title ?? "", i: at + 1, n: next.length }));
  };

  // ---- moving terminals about ----
  // Only their places change: nothing is typed, connected or closed by it.
  const before = useRef<{ tabs: Tab[]; current: string } | null>(null);
  const members = (l: Tab[]) => l.flatMap((x) => leaves(x.layout)).sort().join();
  const undoRef = useRef(() => {}), undo = useCallback(() => undoRef.current(), []);
  /** Only the last move can be undone, so what told of those before it goes. */
  const settle = () => setToasts((all) => (all.some((x) => x.act?.run === undo) ? all.filter((x) => x.act?.run !== undo) : all));
  /** Something else was changed since, that undoing would take along. */
  const forget = () => { before.current = null; settle(); };
  const undoMove = () => {
    const was = before.current;
    before.current = null;
    settle();
    if (!was) return say(t("There is no move to undo"));
    if (members(was.tabs) !== members(live.current.tabs)) return say(t("Terminals have been opened or closed since, so the move cannot be undone"));
    setTabs(was.tabs);
    goTo(was.current);
    setTimeout(focusTerm);
    hear(t("The move was undone"));
  };
  undoRef.current = undoMove;
  /** Takes them out of their tabs. One that becomes empty goes away. */
  const without = (all: Tab[], ids: string[]): Tab[] => all.flatMap((x) => {
    if (!leaves(x.layout).some((id) => ids.includes(id))) return [x];
    const layout = ids.reduce<Layout | null>((l, id) => l && remove(l, id), x.layout);
    return layout ? [{ ...x, layout, focus: ids.includes(x.focus) ? leaves(layout)[0] : x.focus, max: undefined }] : [];
  });
  const rearrange = (tabs: Tab[], to: string, text: string, quiet = false) => {
    const l = live.current;
    before.current = { tabs: l.tabs, current: l.current };
    settle();
    setTabs(tabs);
    goTo(to);
    setTimeout(focusTerm);
    const n = leaves(tabs.find((x) => x.id === to)!.layout).length, had = leaves(l.tabs.find((x) => x.id === to)?.layout ?? { pane: "" }).length;
    if (quiet) hear(text);
    // Who gets what is sent to the whole tab has changed.
    else say(n > had && n > 1 ? `${text}. ${t("The tab now has {n} terminals", { n })}` : text, false, { label: t("Undo"), run: undo });
  };
  const nameOf = (id: string) => live.current.panes[id]?.title ?? "";
  const sideText = (side: Side, name: string) => (name ? { left: t("Left of {name}", { name }), right: t("Right of {name}", { name }), top: t("Above {name}", { name }), bottom: t("Below {name}", { name }) } : { left: t("All of the left side"), right: t("All of the right side"), top: t("All of the top"), bottom: t("All of the bottom") })[side];
  /** Puts terminals that are open beside another. */
  const putAt = (what: Layout, spot: Spot, focus: string, into = live.current.current) => {
    const l = live.current, ids = leaves(what);
    const next = without(l.tabs, ids).map((x) => (x.id === into ? { ...x, layout: place(x.layout, what, spot), focus, max: undefined } : x));
    rearrange(next, into, `${ids.length > 1 ? t("{n} terminals", { n: ids.length }) : nameOf(focus)}: ${sideText(spot.side as Side, nameOf(spot.at))}`);
  };
  const ownTab = (id: string, to?: number) => {
    const l = live.current, from = l.tabs.findIndex((x) => leaves(x.layout).includes(id));
    if (from < 0 || leaves(l.tabs[from].layout).length < 2) return;
    const rest = without(l.tabs, [id]), made: Tab = { id: uid(), layout: { pane: id }, focus: id };
    rest.splice(to ?? from + 1, 0, made);
    rearrange(rest, made.id, t("{name} has its own tab", { name: nameOf(id) }));
  };
  const join = (id: string, into: string) => {
    const l = live.current, one = l.tabs.find((x) => x.id === id), two = l.tabs.find((x) => x.id === into);
    if (!one || !two) return;
    const layout = place(two.layout, one.layout, { at: "", side: l.tabs.indexOf(one) < l.tabs.indexOf(two) ? "left" : "right" });
    rearrange(l.tabs.filter((x) => x !== one).map((x) => (x === two ? { ...x, layout, focus: one.focus, max: undefined } : x)), into, t("The tabs were joined"));
  };
  const reshape = (id: string, change: (l: Layout) => Layout, text: string, none: string, quiet = true) => {
    const l = live.current, x = l.tabs.find((y) => leaves(y.layout).includes(id));
    if (!x) return;
    const layout = change(x.layout);
    if (JSON.stringify(layout) === JSON.stringify(x.layout)) return hear(none);
    rearrange(l.tabs.map((y) => (y === x ? { ...y, layout, focus: id, max: undefined } : y)), x.id, text, quiet);
  };
  const step = (id: string, side: Side) => {
    const x = live.current.tabs.find((y) => leaves(y.layout).includes(id));
    if (!x) return;
    const next = beside(measure(x.layout).rects, id, side), name = nameOf(id);
    reshape(id, (l) => shift(l, id, side), next ? t("{name} and {other} changed places", { name, other: nameOf(next) }) : `${name}: ${sideText(side, "")}`, t("{name} cannot be moved further that way", { name }));
  };
  const enlarge = (id: string) => {
    const x = live.current.tabs.find((y) => leaves(y.layout).includes(id)), n = x ? leaves(x.layout).length : 0;
    if (!x || n < 2) return;
    setTabs((all) => all.map((y) => (y.id === x.id ? { ...y, focus: id, max: y.max ? undefined : id } : y)));
    hear(x.max ? t("All {n} terminals are shown", { n }) : t("{name} is shown alone. {n} are hidden", { name: nameOf(id), n: n - 1 }));
    setTimeout(focusTerm);
  };
  /** Opens sessions, or takes those that are open already, beside another. */
  const openAt = (items: Item[], spot: Spot) => {
    const l = live.current;
    if (!l.tabs.length || spot.side === "middle") return openItems(items);
    const here = l.tabs.find((x) => x.id === l.current)!;
    const openOf = (i: Item) => (l.prefs.reuse ? Object.values(l.panes).find((p) => "sessionId" in p.term.spec && p.term.spec.sessionId === i.id) : undefined);
    const moved = items.flatMap((i) => openOf(i)?.id ?? []);
    // Not beside itself, and something must be left to be beside.
    if (moved.includes(spot.at) || leaves(here.layout).every((id) => moved.includes(id))) return openItems(items);
    const ids: string[] = [], made: Record<string, Pane> = {};
    for (const i of items) {
      const open = openOf(i);
      if (open) { ids.push(open.id); if (open.state === "closed") open.term.reconnect(); } else { const p = create({ sessionId: i.id }, i.name, i.host, isPlain(i.protocol)); made[p.id] = p; ids.push(p.id); }
    }
    if (ids.length === moved.length) return putAt(arrange(ids, "grid"), spot, ids[0]);
    forget();
    setPanes((all) => ({ ...all, ...made }));
    setTabs(without(l.tabs, ids).map((x) => (x.id === l.current ? { ...x, layout: place(x.layout, arrange(ids, "grid"), spot), focus: ids[0], max: undefined } : x)));
    goTo(l.current);
    setTimeout(focusTerm);
    const n = leaves(here.layout).filter((id) => !ids.includes(id)).length + ids.length;
    say(t("The tab now has {n} terminals", { n }));
  };
  /** Terminals go to another window, or to a new one, and stay connected. */
  const moveOut = async (what: Layout, focus: string, to: number, at: { x: number; y: number } | null = null) => {
    const l = live.current, ids = leaves(what), all = ids.flatMap((id) => l.panes[id] ?? []);
    if (all.length < ids.length) return;
    if (!to && ids.length === Object.keys(l.panes).length) return say(t("There is nothing else in this window"));
    const wait = all.find((p) => p.state === "connecting");
    if (wait) return say(t("Wait until {name} is connected", { name: wait.title }), true);
    forget();
    const tickets = await Promise.all(all.map((p) => p.term.leave()));
    try {
      if (tickets.some((x) => !x)) throw new Error("The terminal cannot be moved right now");
      const tab: Tab = { id: ids[0], layout: what, focus };
      await api.give(to, at, JSON.stringify({ tickets, layout: saveLayout({ current: tab.id, tabs: [tab], panes: Object.fromEntries(all.map((p) => [p.id, { ...p, spec: p.term.spec }])) }) }));
    } catch (e) {
      all.forEach((p, i) => { if (tickets[i]) p.term.stay(); });
      fail(e);
    }
  };
  /** Asks which window, when there are others. */
  const windowItem = (at: { clientX: number; clientY: number }, what: Layout, focus: string) => ({ label: t("Move to another window…"), run: () => void api.otherWindows().then((list) => {
    if (!list.length) return moveOut(what, focus, 0);
    setMenu({ x: at.clientX, y: at.clientY, items: [{ label: t("A new window"), off: leaves(what).length === Object.keys(live.current.panes).length, run: () => void moveOut(what, focus, 0) }, null, ...list.map((x) => ({ label: x.name || t("An empty window"), run: () => void moveOut(what, focus, x.id) }))] });
  }).catch(fail) });
  useAim((load, x, y, under) => {
    if (load.k === "folder") return null;
    if ((load.k === "pane" || load.k === "tab") && (x < -8 || y < -8 || x > innerWidth + 8 || y > innerHeight + 8)) {
      const from = live.current.tabs.find((z) => (load.k === "tab" ? z.id === load.id : leaves(z.layout).includes(load.id)));
      return from ? { key: "out", text: t("To another window, or one of its own"), land: () => void api.under(x, y).then((u) => moveOut(load.k === "tab" ? from.layout : { pane: load.id }, load.k === "tab" ? from.focus : load.id, u.window, u.spot)).catch(fail) } : null;
    }
    const items = load.k === "items" ? load.items : [];
    const l = live.current;
    if (load.k === "pane" && !l.panes[load.id]) return null; // closed while it was held
    const box = (el: Element): Rect => { const r = el.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; };
    if (load.k === "dock") {
      if (under.some((el) => el.closest(".dock"))) return null; // where it is
      const m = box(whole.current!), side = whole.current!.querySelector(".side:not([hidden]):not(.over)"), edge = side ? side.getBoundingClientRect().right : m.x, left = x < (edge + m.x + m.w) / 2;
      return { key: `dock:${left}`, text: left ? t("The panel on the left") : t("The panel on the right"), rect: { ...m, x: left ? edge : m.x + m.w - dockWidth, w: dockWidth }, land: () => moveDock(left) };
    }
    if (under.some((el) => el.closest(".side, .dock, .toolbar, .rail, .status"))) return null;
    const bar = under.find((el) => el.closest(".tabbar"))?.closest(".tabbar");
    if (bar) {
      const list = [...bar.querySelectorAll(".tab")], on = list.findIndex((el) => el.contains(under[0])), i = on < 0 ? list.length - 1 : on, r = box(list[i]), after = x > r.x + r.w / 2, at = i + Number(after), id = l.tabs[i]?.id;
      const rest = on >= 0 && (id !== l.current || l.meter?.on) && !(load.k === "tab" && load.id === id) ? () => goTo(id) : undefined;
      const place = { key: `tab:${at}:${on}`, rect: { x: r.x + (after ? r.w : 0) - 2, y: r.y, w: 4, h: r.h }, line: true, rest };
      if (load.k === "tab") { const from = l.tabs.findIndex((z) => z.id === load.id); return { ...place, text: t("Move the tab here"), land: () => moveTab(load.id, at > from ? at - 1 : at) }; }
      if (load.k === "pane") return { ...place, text: t("A tab of its own"), land: () => ownTab(load.id, at) };
      const last = box(list[list.length - 1]); // new ones come last
      return { ...place, rect: { ...place.rect, x: last.x + last.w - 2 }, text: t("Open in a new tab"), land: () => openItems(items) };
    }
    const w = box(work.current!);
    if (x < w.x || y < w.y || x > w.x + w.w || y > w.y + w.h) return null;
    const here = l.meter?.on ? undefined : l.tabs.find((z) => z.id === l.current);
    if (!here) return load.k === "items" ? { key: "empty", text: t("Open"), rect: w, land: () => { setPeek(false); openItems(load.items); } } : null;
    const full = { x: 0, y: 0, w: 1, h: 1 }, shown = here.max ? { [here.max]: full } : measure(here.layout).rects;
    const spot = spotAt(shown, x - w.x, y - w.y, w.w, w.h);
    if (!spot) return null;
    const px = (r: Rect): Rect => ({ x: w.x + r.x * w.w, y: w.y + r.y * w.h, w: r.w * w.w, h: r.h * w.h });
    const key = `spot:${here.id}:${spot.at}:${spot.side}`;
    if (load.k === "items" && (spot.side === "middle" || load.items.length > 4)) return { key: "new", text: load.items.length > 1 ? t("Open in {n} new tabs", { n: load.items.length }) : t("Open in a new tab"), rect: w, land: () => { setPeek(false); openItems(load.items); } };
    if (load.k === "pane" && spot.side === "middle") return spot.at === load.id ? null : { key, text: t("Change places with {name}", { name: nameOf(spot.at) }), rect: px(shown[spot.at]), land: () => {
      if (!leaves(here.layout).includes(load.id)) { // it was carried here from another tab
        const other = live.current.tabs.find((z) => leaves(z.layout).includes(load.id));
        if (!other) return;
        return rearrange(live.current.tabs.map((z) => (z.id === other.id || z.id === here.id ? { ...z, layout: swap(z.layout, load.id, spot.at), focus: z.id === here.id ? load.id : z.focus === load.id ? spot.at : z.focus, max: undefined } : z)), here.id, t("{name} and {other} changed places", { name: nameOf(load.id), other: nameOf(spot.at) }));
      }
      reshape(load.id, (z) => swap(z, load.id, spot.at), t("{name} and {other} changed places", { name: nameOf(load.id), other: nameOf(spot.at) }), "", false);
    } };
    if (spot.side === "middle") return null;
    const from = load.k === "tab" ? l.tabs.find((z) => z.id === load.id) : undefined;
    if (load.k === "tab" && (!from || from === here)) return null;
    const what: Layout = from ? from.layout : load.k === "pane" ? { pane: load.id } : arrange(load.k === "items" ? load.items.map((_, i) => `new${i}`) : [], "grid"), ids = leaves(what);
    if (ids.includes(spot.at)) return null;
    const base = ids.reduce<Layout | null>((z, id) => z && remove(z, id), here.layout);
    if (!base) return null;
    const next = place(base, what, spot), rects = measure(next).rects, text = sideText(spot.side, nameOf(spot.at));
    if (JSON.stringify(rects) === JSON.stringify(measure(here.layout).rects)) return null; // it is there already
    const rect = px(around(ids.map((id) => rects[id])));
    if (!roomy(measure(here.layout).rects, rects, w.w, w.h)) return { key, text: t("There is not room for it here"), rect };
    return { key, text, rect, land: () => { setPeek(false); if (load.k === "items") openAt(load.items, spot); else putAt(what, spot, from ? from.focus : ids[0]); } };
  });
  const moveDock = (left: boolean) => { if (left === dockLeft) return; setDockLeft(left); hear(left ? t("The panel on the left") : t("The panel on the right")); };
  const actOn = (a: Act, ids: string[]) => {
    if (a === "close") return dropAll(ids);
    for (const id of ids) { const p = live.current.panes[id]; if (a === "connect") p?.term.connect(); else p?.term.disconnect(); }
  };

  /** sent is told when it is on its way, and whether it may be kept in the history. */
  const sendCommand = (raw: string, enter: boolean, ask: boolean, scope: Scope, values?: Record<string, string>, sent?: (keep: boolean) => void) => {
    const l = live.current, { tab, pane } = active();
    const text = (p: Pane) => cleanPaste(values ? fill(raw, { ...values, session: p.title, host: p.detail }) : raw);
    if (!tab || !pane) return;
    const many = scope !== "pane", all = targets(l.tabs, l.panes, tab, scope), up = all.filter((p) => !going.current[p.run]);
    if (!all.length) return say(t("No connected terminals"), true);
    const left = (of: Pane[]) => (of.length ? t("Not sent to {names}: a file is on its way there.", { names: of.map((p) => p.title).join(", ") }) : "");
    if (!up.length) return say(left(all), true);
    // What is typed now may be the password itself, so nobody gets it.
    const asked = () => {
      const p = up.filter((x) => x.term.secretPrompt);
      if (p.length) say(t("Nothing was sent, because a password is asked for in: {names}", { names: p.map((x) => x.title).join(", ") }), true);
      return p.length > 0;
    };
    if (many && asked()) return;
    const secret = pane.term.secretPrompt;
    const run = () => {
      if (many && asked()) return; // it may have appeared during the question
      const to = up.filter((p) => !going.current[p.run]), not = left(all.filter((p) => !to.includes(p))); // so may a file
      if (!to.length) return say(not, true);
      sent?.(!secret && !pane.term.secretPrompt);
      if (not) say(not, true);
      void Promise.all(to.map(async (p) => ((await p.term.command(text(p), enter)) ? "" : p.title))).then((done) => {
        const bad = done.filter(Boolean);
        if (bad.length) say(t("Not every line was sent to {name}. It disconnected, asked for a password, or GeekTerm was locked.", { name: bad.join(", ") }), true);
        else if (many) say(to.length === 1 ? t("Sent to {name}", { name: to[0].title }) : t("Sent to {n} terminals", { n: to.length }));
      });
    };
    const risky = up.some((p) => isRisky(text(p)));
    const kinds = new Set(up.map(text)), shown = kinds.size === 1 ? text(up[0]) : up.map((p) => `${p.title}:\n${text(p)}`).join("\n\n");
    if (!many && !ask && !risky && !wrong(up[0])) run();
    else setConfirm({ title: up.length === 1 ? t("Send to {name}?", { name: up[0].title }) : t("Send to {n} terminals?", { n: up.length }), submit: t("Send"), danger: risky, run,
      body: <><Where to={up} />{risky && <p className="error">{t("The command may restart equipment or delete something.")}</p>}{shown && <pre>{showHidden(shown)}</pre>}<p className="note">{enter ? t("Enter is pressed afterwards.") : t("Enter is not pressed afterwards.")}{many && <><br />{up.map((p) => p.title).join(", ")}</>}</p>{up.length < all.length && <p className="note">{left(all.filter((p) => !up.includes(p)))}</p>}</> });
  };
  const sendSaved = (c: Command, scope: Scope) => { if (variables(c.text).length) setDialog({ k: "fill", v: c, scope }); else sendCommand(c.text, c.enter, c.confirm, scope, {}); };
  /** Started with a key, so there may be no panel to show how it goes. */
  const runScript = async (name: string, id: string) => {
    if (isShut()) return;
    if (!has("scripts")) return sayOff("scripts");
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
      const risky = isRiskyScript(x.source);
      if (!risky && !wrong(p)) return await go();
      setConfirm({ title: t("Run “{name}” in {to}?", { name, to: p.title }), submit: t("Run"), danger: risky, body: <><Where to={[p]} />{risky && <p>{t("The command may restart equipment or delete something.")}</p>}</>, run: () => go().catch(fail) });
    } catch (e) { fail(e); }
  };
  const byKey = useRef(new Set<string>()), told = useRef(new Set<string>()), scriptRef = useRef(runScript);
  scriptRef.current = runScript;
  useEffect(() => Events.On("script", (e) => {
    const x = e.data as ScriptEvent;
    if (x.state === "running" || !byKey.current.delete(x.term)) return;
    told.current.add(x.run);
    const text = x.state === "done" ? t("{name} is done", { name: x.name }) : `${x.name}: ${x.error ? terr(x.error) : t("Stopped")}`;
    say(text, x.state !== "done");
    away(`${x.run} ${x.state}`);
  }), [say, away]);
  const receivers = (scope: Scope) => { const x = tabs.find((y) => y.id === current); return x ? targets(tabs, panes, x, scope).length : 0; };
  // What ends while its panel is closed is told, once for all that ran together,
  // and only in the window that has the terminal.
  const mine = (term: string) => Object.values(live.current.panes).some((p) => p.run === term);
  const over = (panel: Dock, one: string, many: (n: number) => string) => (n: number, bad: number, inSight: boolean) => {
    const text = bad ? (n === 1 ? t("{what} did not finish", { what: one }) : t("{what}: {bad} of {n} did not finish", { what: one, bad, n })) : n === 1 ? t("{name} is done", { name: one }) : many(n);
    if (inSight) announce(text);
    else say(text, bad > 0, { label: t("Show"), run: () => setDock(panel) });
    away(text);
  };
  useEnded(reads, mine, configs, over("configs", t("Reading the configuration"), (n) => t("{n} configurations were read", { n })));
  useEnded(changes, mine, configs, over("configs", t("Sending the configuration"), (n) => t("The configuration was sent to {n} devices", { n })));
  useEnded(runs, mine, scripts, over("scripts", t("The script"), (n) => t("{n} scripts are done", { n })), told.current);

  // Keyboard focus follows the active pane.
  const tab = tabs.find((x) => x.id === current);
  // A question is only shown for the pane in use. One that popped up while the
  // user typed elsewhere could receive a password meant for another server. The
  // tab is marked while it waits.
  // For the same reason it waits for a dialog that is open.
  const next = !measuring && tab ? asks.find((a) => a.pane === tab.focus) : undefined;
  const ask = useTurn(next, next && `${next.pane}:${next.id}`, !!dialog || !!confirm);
  const waits = (id: string) => asks.some((a) => a.pane === id);
  const busy = shut || !!dialog || !!confirm || !!ask;
  useEffect(() => {
    if (busy || !waiting.length) return;
    setWaiting([]);
    waiting.forEach(openAsked);
  }, [busy, waiting]);
  const busyRef = useRef(busy);
  busyRef.current = busy;
  const focusTerm = () => { const { pane } = active(); if (!busyRef.current && !document.querySelector(".menu")) pane?.term.focus(); };
  useEffect(() => { if (!find) focusTerm(); }, [current, tab?.focus, find, measuring]);
  useEffect(() => { document.querySelector(".tab.on")?.scrollIntoView({ block: "nearest", inline: "nearest" }); }, [current, measuring, meter?.name, tabs, room, dock, sideShown, dockWidth]);
  // When what had the focus is gone, the terminal gets it.
  useEffect(() => { const el = document.activeElement; if (busyRef.current || !(el === document.body || el?.closest(".side[hidden]"))) return; if (tabs.length) focusTerm(); else document.querySelector<HTMLElement>(".empty .primary")?.focus({ preventScroll: true }); }, [tabs.length, !!meter, sideShown, tab && panes[tab.focus]?.state]);
  // Dialogs give the focus back themselves, unless its owner is gone.
  useEffect(() => { if (!busy && document.activeElement === document.body) focusTerm(); }, [busy]);

  // What the last start has done with the data is told once.
  useEffect(() => { api.data().then((d) => { if (d.restored) setDialog((now) => now ?? { k: "restored", v: d.restored! }); }, () => {}); }, []);

  const exportFolder = (id: string) => setDialog({ k: "export", id });

  const moving = useRef({ on: new Set<string>(), n: 0 });
  // Tells how a transfer ended when its panel is not in sight.
  useEffect(() => Events.On("transfer", (e) => {
    const x = e.data as Transfer, l = live.current, p = Object.values(l.panes).find((y) => y.files === x.term), { pane } = active();
    if (p) {
      // Many files are told of together, when the last one is over.
      const m = moving.current;
      if (x.state === "waiting" || x.state === "running") m.on.add(x.id);
      else if (m.on.delete(x.id) && x.state !== "cancelled") m.n++;
      if (!m.on.size && m.n) {
        away(`${x.id} ${x.state}`);
        moving.current = { on: new Set(), n: 0 };
      }
    }
    if (!p || (l.files && pane === p) || (x.state !== "done" && x.state !== "failed")) return;
    say(x.state === "done" ? t("{file} was transferred ({name})", { file: showHidden(x.name), name: p.title }) : `${showHidden(x.name)}: ${terr(x.error)}`, x.state === "failed", x.state === "done" && !x.up ? { label: t("Show in folder"), run: () => { api.showTransfer(x.id).catch(fail); } } : has("files") ? { label: t("Show files"), run: () => { show(p.id); setDock("files"); } } : undefined);
  }), [say, away]);

  // Files through the terminal itself.
  const moves = useMoves(useCallback((x: Move) => {
    const p = Object.values(live.current.panes).find((y) => y.run === x.term), all = x.saved ?? [], got = all.slice(0, 5).map(showHidden).join(", ") + (all.length > 5 ? ` … (${all.length})` : "");
    if (!p) return;
    if (x.state === "done" || x.state === "failed") away(`${p.id} ${x.name} ${x.state}`);
    const kept = !x.up && got ? t("Saved in {folder}: {names}", { folder: x.folder, names: got }) : "", where = kept ? { label: t("Show in folder"), run: () => { api.showMove(x.id).catch(fail); } } : undefined;
    if (x.state === "done" && x.error) return say(`${p.title}: ${showHidden(x.name)}: ${terr(x.error)}`, false, where);
    if (x.state === "done") return say(x.up ? t("{file} was transferred ({name})", { file: showHidden(x.name), name: p.title }) : kept || t("No files came"), false, where);
    say(`${p.title}: ${x.state === "stopped" ? t("The transfer was stopped") : terr(x.error)}${kept ? `. ${kept}` : ""}`, x.state === "failed", where);
  }, [say, away]));
  going.current = moves;
  const patchPane = (id: string, x: Partial<Pane>) => setPanes((all) => (all[id] ? { ...all, [id]: { ...all[id], ...x } } : all));
  const answerOffer = (p: Pane, yes: boolean) => {
    if (!yes) { patchPane(p.id, { offer: "" }); p.term.focus(); return void api.refuseMove(p.run).catch(fail); }
    (p.offer === "send" ? api.sendMove(p.run, "zmodem") : api.receiveMove(p.run, "zmodem", "")).then((on) => { if (on) { patchPane(p.id, { offer: "" }); p.term.focus(); } }, fail);
  };
  // When the button that was pressed goes with its strip, the terminal gets the focus.
  const strip = !!tab && !!(panes[tab.focus]?.offer || moves[panes[tab.focus]?.run]);
  useEffect(() => { if (!strip && document.activeElement === document.body) focusTerm(); }, [strip]);
  const tftpOn = useTftp();

  const openMeter = (ask: Omit<Asked, "n"> = {}) => { setPeek(false); setMeter((m) => ({ at: 0, full: false, name: "", live: false, ...m, on: true, ask: { ...ask, n: (m?.ask.n ?? 0) + 1 } })); };
  const closeMeter = () => {
    const m = live.current.meter;
    if (!m) return;
    if (m.live) setConfirm({ title: t("Stop measuring?"), submit: t("Close tab"), danger: true, body: <p>{t("{name} is still running. What was measured is gone when the tab is closed.", { name: m.name })}</p>, run: () => setMeter(null) });
    else setMeter(null);
  };
  const fullMeter = (full: boolean) => setMeter((m) => m && { ...m, full });
  // It covers the rest of the window, which the keyboard may not get into then. Before the effects that give a terminal the focus.
  useLayoutEffect(() => { for (const el of document.querySelectorAll<HTMLElement>(".toolbar, .rail, main > .side, main > .grip, main > .dock, .tabrow, .status")) el.inert = wide; for (const el of document.querySelectorAll<HTMLElement>(".work > .panes, .work > .cmdbar")) el.inert = measuring; });
  useEffect(() => {
    if (!wide) return;
    const key = (e: KeyboardEvent) => { if (e.key === "Escape" && !e.defaultPrevented && !(e.target instanceof HTMLSelectElement) && !document.querySelector("dialog[open]")) fullMeter(false); };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  }, [wide]);
  const toggleDock = (d: Dock) => { if (dock === d) { if (live.current.tabs.length) focusTerm(); else document.querySelector<HTMLElement>(".empty .primary")?.focus(); } setDock(dock === d ? "" : d); };
  // The keyboard follows into the panel that was opened.
  useEffect(() => { if (dock) setTimeout(() => { const box = document.querySelector(".dock"); if (box && !box.contains(document.activeElement)) { const at = box.querySelector<HTMLElement>("[data-area]"); at?.focus(); if (at instanceof HTMLInputElement) at.select(); } }); }, [dock]);
  /** After a refusal of old encryption it opens at Advanced, where that can be allowed. */
  const editPane = (p: Pane, page = p.state === "closed" && tooOld(p.term.why) ? 2 : 0) => {
    const spec = p.term.spec;
    if ("sessionId" in spec) return void api.session(spec.sessionId).then((v) => setDialog({ k: "session", v, page, pane: p.id }), fail);
    if (!("quick" in spec)) return say(t("A local terminal has nothing to edit"), true);
    const { host, port } = spec.quick, user = spec.quick.user || p.term.user;
    setDialog({ k: "session", page, v: { ...newSession(""), name: p.title, host, settings: { ...(port ? { port } : {}), ...(user ? { username: user } : {}) } } });
  };
  const closeMany = (ids: string[]) => {
    const n = ids.filter((id) => panes[id]?.state === "connected").length;
    if (!n) return dropAll(ids);
    setConfirm({ title: t("Close {n} terminals?", { n: ids.length }), submit: t("Close"), danger: true, body: <><p>{t("{n} of them are connected.", { n })}</p><p className="note">{ids.map((id) => panes[id]?.title).join(", ")}</p></>, run: () => dropAll(ids) });
  };
  /** All of the tab, also when it is split. */
  const closeTab = (x: Tab) => { const mine = leaves(x.layout); if (mine.length > 1) closeMany(mine); else close(x.focus); };
  /** The key for an item in the menu of a terminal, which may have keys of its own. */
  const keyIn = (p: Pane) => { const mine = chosen(keyList, p.keys); return (a: string) => shortcut(a, undefined, mine); };
  const newMenu = (el: Element) => {
    const r = el.getBoundingClientRect(), item = (a: string, label: string) => ({ label, key: shortcut(a), run: () => run(a) });
    setMenu({ x: r.left, y: r.bottom, items: [item("quick", t("Quick connect")), item("new-session", t("New session")), item("local", t("Local terminal")), item("search", t("Search sessions")), ...(tree.recent.length ? [null, ...tree.recent.slice(0, 6).map((i) => ({ label: i.name, run: () => openItems([i]) }))] : [])] });
  };
  const editText = (p: Pane) => ("sessionId" in p.term.spec ? t("Edit session…") : t("Save as session…"));
  const tabMenu = (at: { clientX: number; clientY: number }, x: Tab) => {
    const p = panes[x.focus], mine = leaves(x.layout), key = (a: string) => (p && x.id === current ? keyIn(p)(a) : ""), others = tabs.filter((y) => y !== x).flatMap((y) => leaves(y.layout));
    if (p) setMenu({ x: at.clientX, y: at.clientY, items: [
      { label: t("Reconnect"), key: key("reconnect"), run: () => reconnect(p) }, { label: t("Disconnect"), key: key("disconnect"), off: p.state === "closed" && !p.again, run: () => disconnect(p) }, { label: t("Open another"), run: () => addTab(create(p.term.spec, p.title, p.detail, p.plain)) },
      { label: editText(p), key: key("edit-session"), off: "local" in p.term.spec, run: () => editPane(p) }, null,
      { label: t("Move tab left"), key: key("tab-left"), off: tabs.indexOf(x) <= 0, run: () => moveTab(x.id, tabs.indexOf(x) - 1) }, { label: t("Move tab right"), key: key("tab-right"), off: tabs.indexOf(x) === tabs.length - 1, run: () => moveTab(x.id, tabs.indexOf(x) + 1) }, { label: t("Join with the tab to the left"), off: tabs.indexOf(x) <= 0, run: () => join(x.id, tabs[tabs.indexOf(x) - 1].id) }, { label: t("Join with the tab to the right"), off: tabs.indexOf(x) === tabs.length - 1, run: () => join(x.id, tabs[tabs.indexOf(x) + 1].id) }, placeItem(x.layout, x.focus, mine.length > 1 ? t("{n} terminals", { n: mine.length }) : p.title), windowItem(at, x.layout, x.focus), null,
      { label: t("Close tab"), run: () => closeTab(x) }, { label: t("Close the other tabs"), off: !others.length, run: () => closeMany(others) }] });
  };

  // What belongs to a function that was turned off goes, here or in another window.
  const offNow = saved.off.join(" ");
  useEffect(() => { if (!has("diagnose")) forgetDiagnosis(); }, [offNow]);
  useEffect(() => Events.On("changed", (e) => { if (e.data === "lock") forgetDiagnosis(); }), []);
  useEffect(() => { if (dock && offFor(dock)) { setDock(""); focusTerm(); } }, [offNow, dock]);
  useEffect(() => { if (meter && !has("network")) setMeter(null); }, [offNow, meter]);
  useEffect(() => {
    if (has("modem")) return;
    // The program at the other end waits for an answer.
    for (const p of Object.values(panes)) if (p.offer) { patchPane(p.id, { offer: "" }); api.refuseMove(p.run).catch(fail); sayOff("modem", p.title); }
  }, [offNow, panes]);
  const sayOff = (f: Fn, where = "") => say(`${where && `${where}: `}${t("{name} is turned off in the settings", { name: t(NAMES[f]) })}`, true, { label: t("Settings"), run: () => runRef.current("functions") });

  // ---- menu commands ----
  const run = (a: string) => {
    if (a.startsWith("open:")) return setWaiting((all) => [...all, JSON.parse(a.slice(5)) as Opening]);
    if (isShut()) return;
    if (a === "copy" || a === "paste") return void clipboard(a).catch(fail);
    const open = !!document.querySelector("dialog[open]");
    if (a === "lock" || a === "lock-setup") return void api.lockState().then((s) => { if (s.set && a === "lock") return api.lockNow(); if (!open) setDialog({ k: "lock", v: s }); }, fail);
    // Before the look at dialogs, as it is done already when it comes from the menu.
    if (a === "forget" || a === "forgot") return void (a === "forget" ? api.forget() : Promise.resolve()).then(() => say(t("Passwords are forgotten and password managers are locked. Terminals stay open.")), fail);
    if (open) return;
    const gone = offFor(a);
    if (gone) return sayOff(gone);
    if (a === "measure") return openMeter();
    const onMeter = !!live.current.meter?.on;
    if (onMeter && a === "close") return closeMeter();
    const { tab, pane } = active();
    if (!/^(next|prev)-tab$/.test(a) && lacksTerminal(a, !!pane)) return say(t("Open a terminal first"), true);
    // The measurements are the last tab.
    const turn = (n: number) => { const l = live.current, all = [...l.tabs.map((x) => x.id), ...(l.meter ? [""] : [])], i = all.indexOf(l.meter?.on ? "" : l.current); if (!all.length) return say(t("Open a terminal first"), true); const to = all[(i + n + all.length) % all.length]; if (to) goTo(to); else openMeter(); };
    const zoom = (n: number) => { const p = live.current.prefs; api.changePreferences({ fontSize: Math.min(72, Math.max(6, p.fontSize + n)) }).catch(fail); };
    switch (a) {
      case "new-folder": return act.editFolder(null, inFolder.current);
      case "edit-session": return pane && editPane(pane);
      case "copy-coloured": return pane?.term.copyColoured();
      case "mark": return pane && (markable(pane) ? mark(pane) : say(t("Select a text in the terminal first"), true));
      case "unmark": return setMarked([]);
      case "next-area": {
        const next = nextArea((s) => document.querySelector<HTMLElement>(s), document.activeElement);
        // Of several panes, the one that was used last.
        return next?.matches(".xterm-helper-textarea") ? pane?.term.focus() : next?.focus();
      }
      case "new-session": return setDialog({ k: "session", v: newSession(inFolder.current) });
      case "quick": case "credentials": case "keys": case "hostkeys": case "proxies": case "inventory": case "schedules": case "startup": case "settings": return setDialog({ k: a });
      case "functions": openAtFunctions(); return setDialog({ k: "settings" });
      case "commands": return void api.commands().then((l) => { setCommands(l); setDialog({ k: a }); }, fail); // never an old or empty list
      case "key-map": return void api.keys().then((l) => { setKeyList(l); setDialog({ k: a }); }, fail);
      case "schemes": return void api.schemes().then((l) => setDialog({ k: a, v: l }), fail);
      case "highlight": case "layouts": case "open-list": case "palette": case "tftp": case "update": case "templates": case "report": case "data": case "sync": case "welcome": case "restore": return setDialog({ k: a });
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
      case "screen-reader": { const screenReader = !live.current.prefs.screenReader; return void api.changePreferences({ screenReader }).then(() => say(screenReader ? t("Screen readers can now read the terminals") : t("Support for screen readers is off")), fail); }
      case "local": return openLocal();
      case "new-window": return void api.newWindow().catch(fail);
      case "show-logs": case "show-scripts": return void api.showFolder(a === "show-logs" ? "logs" : "scripts").catch(fail);
      case "backup": return void api.backup().then(async (p) => { if (p && (await api.data()).encrypted) setDialog({ k: "backup-done", path: p }); if (p) void api.devices().then((d) => say(`${t("Backup saved")}: ${p}${d.length ? `. ${t("The saved configurations in it can only be opened with the key in this computer's keychain.")}` : ""}`), () => say(`${t("Backup saved")}: ${p}`)); }, fail);
      case "import": return setDialog({ k: "import-from" });
      case "import-openssh": case "import-putty": return void api.readImport(a === "import-openssh" ? "openssh" : "putty").then((v) => v && setDialog({ k: "import", v }), fail);
      case "export": return void exportFolder("");
      case "close": return tab ? close(tab.focus) : void Window.Close();
      case "find": return setFind((n) => (pane ? n + 1 : 0));
      case "clear": return pane?.term.xterm.clear();
      case "reconnect": return pane && reconnect(pane);
      case "split-right": return splitPane("row");
      case "split-down": return splitPane("col");
      case "next-pane": if (tab) { const l = leaves(tab.layout), id = l[(l.indexOf(tab.focus) + 1) % l.length]; if (tab.max) show(id); else live.current.panes[id]?.term.focus(); } return;
      case "pane-left": case "pane-right": return tab && step(tab.focus, a === "pane-left" ? "left" : "right");
      case "pane-up": case "pane-down": return tab && step(tab.focus, a === "pane-up" ? "top" : "bottom");
      case "pane-alone": return tab && enlarge(tab.focus);
      case "pane-tab": return tab && ownTab(tab.focus);
      case "pane-window": return tab && void moveOut({ pane: tab.focus }, tab.focus, 0);
      case "wider": case "narrower": case "taller": case "shorter": return tab && reshape(tab.focus, (l) => grow(l, tab.focus, a === "wider" || a === "narrower" ? "row" : "col", a === "wider" || a === "taller" ? 0.05 : -0.05), t("The size was changed"), t("It cannot be changed further"));
      case "arrange-grid": case "arrange-row": case "arrange-col": return tab && reshape(tab.focus, (l) => arrange(leaves(l), a === "arrange-grid" ? "grid" : a === "arrange-row" ? "row" : "col"), t("The terminals were arranged"), t("They are arranged like that already"), false);
      case "undo-move": return undoMove();
      case "panel-side": return moveDock(!dockLeft);
      case "sidebar": {
        const over = live.current.tight;
        into.current = over ? !peek : !side.open;
        if (over) return setPeek(!peek);
        setPeek(!side.open); // where there is no room beside the terminal, it is shown on top of it
        return setSide((s) => ({ ...s, open: !s.open }));
      }
      case "search": setSide((s) => ({ ...s, open: true })); setPeek(true); return void setTimeout(() => search.current?.select(), 0);
      case "next-tab": return turn(1);
      case "prev-tab": return turn(-1);
      case "tab-left": case "tab-right": return tab && moveTab(tab.id, live.current.tabs.indexOf(tab) + (a === "tab-left" ? -1 : 1));
      case "zoom-in": return zoom(1);
      case "zoom-out": return zoom(-1);
    }
  };
  // Copy and Paste in the menu outside macOS: a text field or the terminal.
  const clipboard = async (a: "copy" | "paste") => {
    const el = document.activeElement;
    if ((el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) && !el.closest(".xt")) {
      if (a === "copy") document.execCommand("copy");
      else {
        // As a paste, so that a field that does something of its own with one hears of it.
        const text = await Clipboard.Text(), data = new DataTransfer();
        data.setData("text/plain", text);
        if (el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }))) document.execCommand("insertText", false, text);
      }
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
  // From one dialog to the next. The first must be gone at once, as an action does nothing while a dialog is open.
  const after = (a: string) => { flushSync(() => setDialog(null)); runRef.current(a); };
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

  const openAtRef = useRef(openAt);
  openAtRef.current = openAt;
  const act = useMemo(() => ({
    open: (i: Item[]) => { setPeek(false); openItems(i); },
    show: (id: string) => { const p = Object.values(live.current.panes).find((x) => "sessionId" in x.term.spec && x.term.spec.sessionId === id); if (p) { setPeek(false); show(p.id); } },
    beside: (i: Item, side: "right" | "bottom") => { setPeek(false); openAtRef.current([i], { at: live.current.tabs.find((x) => x.id === live.current.current)?.focus ?? "", side }); },
    say: (text: string) => say(text),
    editSession: (id: string | null, folderId: string) => { if (id) api.session(id).then((v) => setDialog({ k: "session", v }), fail); else setDialog({ k: "session", v: newSession(folderId) }); },
    duplicate: (id: string) => void api.session(id).then((v) => setDialog({ k: "session", v: { ...v, settings: { ...v.settings, promptNames: undefined }, id: "", favorite: false, name: t("{name} (copy)", { name: v.name }) } }), fail),
    moveTo: (what: { items: Item[]; folder?: Folder }, land: (folder: string) => Promise<void>) => setDialog({ k: "move-to", name: what.folder?.name ?? (what.items.length === 1 ? what.items[0].name : t("{n} sessions", { n: what.items.length })), not: what.folder?.id, land }),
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
    const x0 = e.clientX, w0 = side.width;
    drag(e, (ev) => setSide((s) => ({ ...s, width: Math.min(sideMax, clampSide(w0 + ev.clientX - x0)) })));
  };
  const resizeDock = (e: React.PointerEvent) => {
    const x0 = e.clientX, w0 = dockWidth;
    drag(e, (ev) => setDockWidth(clampDock(w0 + (dockLeft ? 1 : -1) * (ev.clientX - x0))));
  };
  const dragDivider = (e: React.PointerEvent, path: string, dir: "row" | "col", start: number, span: number) => {
    forget();
    const box = work.current!.getBoundingClientRect(), id = current;
    drag(e, (p) => {
      const at = dir === "row" ? (p.clientX - box.left) / box.width : (p.clientY - box.top) / box.height;
      setTabs((all) => all.map((x) => (x.id === id ? { ...x, layout: setRatio(x.layout, path, (at - start) / span) } : x)));
    });
  };
  // A program that uses the mouse gets the click, unless Shift is held.
  const middle = (e: React.MouseEvent, p: Pane) => {
    if (e.button !== 1 || !p.term.preferences.middlePaste || (p.term.mouse && !e.shiftKey)) return;
    e.preventDefault();
    if (e.type === "auxclick") p.term.pasteClipboard().catch(fail);
  };
  const markable = (p: Pane) => { const s = p.term.xterm.getSelection().trim(); return s !== "" && s.length <= 200 && !/[\r\n]/.test(s); };
  const mark = (p: Pane) => {
    const colours = ["yellow", "cyan", "magenta", "green", "blue", "red"] as const, pattern = literal(p.term.xterm.getSelection().trim());
    setMarked((all) => (all.some((x) => x.pattern === pattern) ? all : [...all.slice(-20), { pattern, color: colours[all.length % 6], case: false }]));
    p.term.xterm.clearSelection();
    say(t("Highlighted until the window is closed"), false, { label: t("Keep always"), run: () => {
      const { highlight, highlights } = prefsNow.current;
      if (highlights.length >= MAX_RULES) return say(t("There can be at most {n} rules. Delete one first.", { n: MAX_RULES }), true);
      const rule = { pattern, color: colours[marked.length % 6], case: false };
      void api.changePreferences({ highlights: highlights.some((x) => x.pattern === pattern) ? highlights : [...highlights, rule] }).then(() => (highlight ? say(t("The rule was saved under Highlighting")) : say(t("The rule was saved, but highlighting is turned off"), false, { label: t("Highlighting"), run: () => run("highlight") })), fail);
    } });
  };
  const paneMenu = (e: React.MouseEvent, p: Pane) => {
    e.preventDefault();
    if (p.term.preferences.rightClick === "paste" && !e.shiftKey) { if (!p.term.mouse) p.term.pasteClipboard().catch(fail); return; }
    const key = keyIn(p);
    setMenu({ x: e.clientX, y: e.clientY, items: [
      { label: t("Copy"), key: key("copy"), off: !p.term.xterm.hasSelection(), run: () => p.term.copy() }, { label: t("Copy with colours"), key: key("copy-coloured"), off: !p.term.xterm.hasSelection(), run: () => p.term.copyColoured() }, { label: t("Paste"), key: key("paste"), run: () => p.term.pasteClipboard().catch(fail) }, { label: t("Find"), key: key("find"), run: () => { p.term.focus(); run("find"); } },
      { label: t("Highlight the selected text"), key: key("mark"), off: !markable(p), run: () => mark(p) }, ...(marked.length ? [{ label: t("Remove the highlighting again"), key: key("unmark"), run: () => setMarked([]) }] : []), { label: t("Send Break"), key: key("break"), off: p.state !== "connected", run: () => p.term.sendBreak() }, { label: t("Clear screen and history"), key: key("clear"), run: () => p.term.xterm.clear() }, null,
      { label: p.log === "off" ? t("Start log") : t("Stop log"), key: key("log"), off: p.state !== "connected", run: () => p.term.logging(p.log === "off" ? "on" : "off") },
      ...(p.log === "off" ? [] : [{ label: p.log === "on" ? t("Pause log") : t("Resume log"), key: key("log-pause"), run: () => p.term.logging(p.log === "on" ? "pause" : "resume") }]),
      ...(!has("modem") ? [] : [{ label: t("File through the terminal…"), key: key("modem"), off: p.state !== "connected" || !!moves[p.run], run: () => setDialog({ k: "modem", pane: p }) }]),
      ...(!has("files") ? [] : [{ label: t("Files"), key: key("files"), off: !p.files, run: () => { p.term.focus(); setDock("files"); } }]), { label: editText(p), key: key("edit-session"), off: "local" in p.term.spec, run: () => editPane(p) }, null,
      { label: t("Split right"), key: key("split-right"), run: () => splitPane("row") }, { label: t("Split down"), key: key("split-down"), run: () => splitPane("col") }, ...(tab && leaves(tab.layout).length > 1 ? [{ label: t("Move and arrange…"), run: () => placeMenu(e, p) }] : []), null, { label: t("Disconnect"), key: key("disconnect"), off: p.state === "closed" && !p.again, run: () => disconnect(p) }, { label: t("Close terminal"), key: key("close"), run: () => close(p.id) }] });
  };

  const closeMenu = useCallback(() => setMenu(null), []);

  // Nothing about the terminals is to be seen while the windows are locked.
  const count = Object.keys(panes).length, shows = shut || !tab ? "" : `${panes[tab.focus]?.title ?? ""}${count > 1 ? ` +${count - 1}` : ""}`;
  useEffect(() => { api.nameWindow(shows).catch(() => {}); }, [shows]);

  const layouts = useMemo(() => tabs.map((x) => ({ id: x.id, max: x.max, ...measure(x.layout) })), [tabs]);
  const placeItem = (what: Layout, focus: string, name: string) => ({ label: t("Place beside…"), off: Object.keys(panes).length <= leaves(what).length, run: () => setDialog({ k: "place", what, focus, name }) });
  /** What can be done with the place of a terminal. */
  const placeMenu = (at: { clientX: number; clientY: number }, p: Pane) => {
    const key = keyIn(p), item = (a: string, label: string, off = false) => ({ label, key: key(a), off, run: () => runRef.current(a) });
    show(p.id);
    setMenu({ x: at.clientX, y: at.clientY, items: [item("pane-alone", tabs.find((x) => leaves(x.layout).includes(p.id))?.max ? t("Show all") : t("Show alone")), item("pane-tab", t("Move to a tab of its own")), placeItem({ pane: p.id }, p.id, p.title), windowItem(at, { pane: p.id }, p.id), null,
      item("pane-left", t("Move left")), item("pane-right", t("Move right")), item("pane-up", t("Move up")), item("pane-down", t("Move down")), null,
      item("wider", t("Wider")), item("narrower", t("Narrower")), item("taller", t("Taller")), item("shorter", t("Shorter")), null,
      item("arrange-grid", t("Arrange as a grid")), item("arrange-row", t("Arrange side by side")), item("arrange-col", t("Arrange on top of each other")), item("undo-move", t("Undo the move"), !before.current)] });
  };
  const pane = tab && panes[tab.focus];
  setChosen(pane ? chosen(keyList, pane.keys) : {});
  // The commands that suit the equipment come after the user's own.
  const suits = gear.find((k) => k.id === pane?.kind);
  const own = has("commands") ? commands : [];
  const offered: Offer[] = suits ? [...own, ...suits.commands.map((text) => ({ name: text, text, enter: true, confirm: false, folder: suits.name, gear: true }))] : own;
  const online = tabs.flatMap((x) => leaves(x.layout)).flatMap((id) => (panes[id]?.run && panes[id].state === "connected" ? [{ run: panes[id].run, title: panes[id].title, off: !!wrong(panes[id]) }] : []));
  const pct = (n: number) => `${n * 100}%`;
  const status = (p: Pane) => statusOf(p, waits(p.id));
  const bySession: Record<string, Status[]> = {};
  for (const p of Object.values(panes)) if ("sessionId" in p.term.spec) (bySession[p.term.spec.sessionId] ??= []).push(status(p));
  // The same map as before when nothing in it has changed, so the list is left alone.
  const openKey = JSON.stringify(Object.entries(bySession).map(([id, l]) => [id, best(l)]));
  const openIds = useMemo(() => new Map<string, Status>(JSON.parse(openKey)), [openKey]);
  const marks = (ids: string[]) => (["lost", "bell", "output"] as const).find((m) => ids.some((id) => panes[id]?.mark === m)) ?? "";
  const stateText = statusText(), markText = { lost: t("Has been disconnected"), bell: t("The bell rang"), output: t("New output") }, markSign = { lost: "⊘", bell: "!", output: "•" };
  // What the tools may use of the terminal that was shown last.
  const net = { detail: pane ? ("quick" in pane.term.spec ? pane.term.spec.quick.host : pane.detail) : "", term: pane?.state === "connected" ? pane.run : "", ssh: pane?.state === "connected" ? pane.files : "", read: () => pane?.term.plainText() ?? null, title: pane?.title ?? "", deviceKind: pane?.kind ?? "" };
  const waitsNow = Object.keys(panes).filter(waits).length, noFiles = !files && !pane?.files;
  return (
    <div className="app">
      <header className="toolbar">
        <button title={withKey(t("Toggle session list"), "sidebar")} aria-label={t("Toggle session list")} aria-pressed={sideShown} onClick={() => run("sidebar")}><Icon name="sidebar" /></button>
        <button className="soft" title={withKey(t("New session"), "new-session")} onClick={() => run("new-session")}><Icon name="plus" />{t("New session")}</button>
        <button title={withKey(t("Quick connect"), "quick")} onClick={() => run("quick")}><Icon name="bolt" />{t("Quick connect")}</button>
        <button title={withKey(t("Local terminal"), "local")} onClick={openLocal}><Icon name="terminal" />{t("Local terminal")}</button>
        {has("network") && <><i className="bar" />{MEASURES.map((x) => <button key={x.at} title={`${x.name()}: ${x.about()}`} aria-current={(measuring && meter!.at === x.at) || undefined} onClick={() => openMeter({ at: x.at })}><Icon name={x.icon} />{x.name()}</button>)}</>}
        <span className="grow" />
        <button className="anything" data-keys={shortcut("palette") || undefined} title={withKey(t("Command palette"), "palette")} onClick={() => run("palette")}><Icon name="search" /><span>{t("Find anything")}</span></button>
      </header>
      <div className="desk">
      <main ref={whole}>
        <div className={`side${tight ? " over" : ""}`} hidden={!sideShown} style={{ width: side.width }} onKeyDown={(e) => { if (tight && e.key === "Escape" && !e.defaultPrevented && !(e.target as HTMLInputElement).value) setPeek(false); }}
          onBlur={(e) => { if (tight && (e.relatedTarget as Element | null)?.closest(".work, .dock")) setPeek(false); }}><Sidebar lang={language()} tree={tree} version={version} act={act} on={openIds} searchRef={search} place={inFolder} /></div>{sideShown && !tight && <Splitter className="grip" label={t("Width of the session list")} across value={side.width} min={180} max={sideMax} step={20} unit={t("pixels")} onPointerDown={resizeSide} set={(width) => setSide((s) => ({ ...s, width }))} />}
        <section className="work" onPointerDown={() => { if (peek) setPeek(false); }}>
          {(tabs.length > 0 || meter) && <div className="tabrow"><div className="tabbar" role="tablist" aria-label={t("Open terminals")} data-scroll="x" onWheel={(e) => { if (!e.deltaX) e.currentTarget.scrollLeft += e.deltaY; }}>{tabs.map((x) => {
            const p = panes[x.focus], all = leaves(x.layout), on = x.id === current && !measuring, how = worst(all.flatMap((id) => (panes[id] ? [status(panes[id])] : []))), news = marks(all);
            const pick = () => { goTo(x.id); if (on) focusTerm(); };
            const key = (e: React.KeyboardEvent) => {
              if (e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey)) { const r = e.currentTarget.getBoundingClientRect(); e.preventDefault(); return tabMenu({ clientX: r.left, clientY: r.bottom }, x); }
              if (e.key === "Enter" || e.key === " ") { e.preventDefault(); return pick(); }
              if (e.key === "Delete") { e.preventDefault(); return closeTab(x); }
              const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
              const list = [...e.currentTarget.closest(".tabbar")!.querySelectorAll<HTMLElement>("[role=tab]")];
              if (e.key === "Home" || e.key === "End") { e.preventDefault(); return list.at(e.key === "Home" ? 0 : -1)?.focus(); }
              if (!step) return;
              list[(list.indexOf(e.currentTarget as HTMLElement) + step + list.length) % list.length].focus();
            };
            return p && <div key={x.id} role="none" className={`tab${on ? " on" : ""}`} title={`${p.title}${p.detail && p.detail !== p.title ? ` · ${p.detail}` : ""} · ${stateText[how]}`}
              onAnimationEnd={(e) => { if (e.target === e.currentTarget) e.currentTarget.style.animation = "none"; } /* or it plays again when the tab is moved */}
              onPointerDown={(e) => carry(e, { k: "tab", id: x.id }, all.length > 1 ? `${p.title} +${all.length - 1}` : p.title)} onContextMenu={(e) => { e.preventDefault(); tabMenu(e, x); }} onAuxClick={(e) => e.button === 1 && closeTab(x)}>
              <div role="tab" tabIndex={on ? 0 : -1} aria-selected={on} aria-controls="panes" className="name" onClick={pick} onKeyDown={key}>
                <i key={how} onAnimationEnd={(e) => { e.currentTarget.style.animation = "none"; }} className={`dot ${how}`} role="img" aria-label={stateText[how]} />{all.some((id) => panes[id]?.guarded) && <em className="guard" role="img" aria-label={t("Production")} title={t("Production")}><Icon name="guard" /></em>}<span>{p.title}</span>{news && <em key={news} className={`mark ${news}`} role="img" aria-label={markText[news]} title={markText[news]}>{markSign[news]}</em>}{all.length > 1 && <small role="img" aria-label={t("{n} terminals", { n: all.length })}>{all.length}</small>}</div>
              <button tabIndex={-1} title={all.length > 1 ? t("Close tab") : t("Close terminal")} aria-label={`${all.length > 1 ? t("Close tab") : t("Close terminal")}: ${p.title}`} onClick={() => closeTab(x)}><Icon name="close" /></button></div>;
          })}{meter && <div role="none" className={`tab${measuring ? " on" : ""}`} title={meter.name} onAuxClick={(e) => e.button === 1 && closeMeter()}>
              <div role="tab" tabIndex={measuring ? 0 : -1} aria-selected={measuring} aria-controls="measure" className="name" onClick={() => openMeter()} onKeyDown={(e) => {
                const list = [...e.currentTarget.closest(".tabbar")!.querySelectorAll<HTMLElement>("[role=tab]")];
                if (e.key === "Enter" || e.key === " ") openMeter();
                else if (e.key === "Delete") closeMeter();
                else if (e.key === "ArrowLeft") list.at(-2)?.focus();
                else if (e.key === "ArrowRight" || e.key === "Home") list[0].focus();
                else return;
                e.preventDefault();
              }}>{meter.live ? <i className="dot connected" role="img" aria-label={t("Measuring")} /> : <Icon name={MEASURES.find((x) => x.at === meter.at)?.icon ?? "graph"} />}<span>{meter.name}</span></div>
              <button tabIndex={-1} title={t("Close tab")} aria-label={`${t("Close tab")}: ${meter.name}`} onClick={closeMeter}><Icon name="close" /></button></div>}</div><button className="add" title={t("New connection")} aria-label={t("New connection")} aria-haspopup="menu" onClick={(e) => newMenu(e.currentTarget)}><Icon name="plus" /></button><button className="all cut" disabled={!pane || measuring} title={withKey(t("Split right"), "split-right")} aria-label={t("Split right")} onClick={() => run("split-right")}><Icon name="right" /></button><button className="all cut" disabled={!pane || measuring} title={withKey(t("Split down"), "split-down")} aria-label={t("Split down")} onClick={() => run("split-down")}><Icon name="down" /></button>{Object.keys(panes).length > 1 && <button className="all" title={withKey(t("Open terminals"), "open-list")} onClick={() => run("open-list")}><Icon name="list" />{t("{n} open", { n: Object.keys(panes).length })}{waitsNow > 0 && <b> · {t("{n} waiting", { n: waitsNow })}</b>}</button>}</div>}
          <div className={`panes${find > 0 ? " finding" : ""}`} id="panes" role="tabpanel" aria-label={pane?.title ?? "GeekTerm"} ref={work}>
            {/* In the order they were made, so that moving a tab moves no terminal in the page. */}
            {layouts.flatMap((l) => Object.entries(l.rects).map(([id, own]) => ({ l, id, own }))).sort((a, b) => Number(a.id.slice(1)) - Number(b.id.slice(1))).map(({ l, id, own }) => {
              const p = panes[id], count = Object.keys(l.rects).length, many = count > 1, on = !measuring && l.id === current && (!l.max || l.max === id), all = l.max === id, r = all ? { x: 0, y: 0, w: 1, h: 1 } : own, twins = Object.keys(l.rects).filter((x) => panes[x]?.title === p?.title), others = many && all ? Object.keys(l.rects).filter((x) => x !== id && waits(x)) : [];
              const bad = p && wrong(p), name = p && (many ? t("{name}, {i} of {n}", { name: p.title, i: Object.keys(l.rects).indexOf(id) + 1, n: count }) : p.title);
              return p && <div key={id} role="group" aria-label={p.guarded ? `${t("Production")}: ${name}${bad ? `. ${wrongText(bad, p.device.now, usualName(p))}` : ""}` : name} className={`pane${many && tab?.focus === id ? " focus" : ""}${many ? " many" : ""}${p.guarded ? " prod" : ""}${p.state === "closed" && !p.again ? " ending" : ""}${p.state === "connecting" ? " joining" : ""}`} hidden={!on} onContextMenu={(e) => paneMenu(e, p)} onMouseDown={(e) => middle(e, p)} onAuxClick={(e) => middle(e, p)}
                style={{ left: pct(r.x), top: pct(r.y), width: pct(r.w), height: pct(r.h), ...(p.scheme && { "--term": themeOf(prefs, isDark, p.scheme).background }) } as React.CSSProperties}>{bad && p.device.hushed !== p.device.now && <WrongStrip met={bad} now={p.device.now} usual={usualName(p)} back={() => p.term.focus()} hide={() => { p.term.focus(); p.term.settle({ hushed: p.device.now }); }} leave={() => { p.term.focus(); p.term.disconnect(); }}
                  right={() => { p.term.focus(); p.term.settle({ home: p.device.now }); if ("sessionId" in p.term.spec) api.knowPrompt(p.term.spec.sessionId, p.device.now).catch(fail); }} />}<Host term={p.term} visible={on} />
                {(many || p.guarded) && <div className="strip" onMouseDown={(e) => { if (e.button === 0 && !(e.target as Element).closest("button")) { e.preventDefault(); p.term.focus(); } }} onPointerDown={(e) => { if (many) carry(e, { k: "pane", id }, p.title); }} onDoubleClick={(e) => { if (many && !(e.target as Element).closest("button")) enlarge(id); }} onContextMenu={(e) => { if (!many) return; e.preventDefault(); e.stopPropagation(); placeMenu(e, p); }}>
                  <i className={`dot ${status(p)}`} role="img" aria-label={stateText[status(p)]} title={stateText[status(p)]} />{p.guarded && <b className="badge"><Icon name="guard" /><span>{t("Production")}</span></b>}<span>{p.title}{twins.length > 1 && ` (${twins.indexOf(id) + 1})`}{p.detail && p.detail !== p.title && <small className="mono">{p.detail}</small>}</span>{p.guarded && p.state === "connected" && p.device.now && (bad ? p.device.hushed === p.device.now : !named(p.title, p.device.now) && !sameDevice(p.detail, p.device.now)) && <small className={`says${bad ? " off" : ""}`} title={t("The prompt says {name}", { name: p.device.now })}>{bad && <Icon name="alert" />}<span>{t("The prompt says {name}", { name: p.device.now })}</span>{bad && <span aria-hidden="true">{p.device.now}</span>}</small>}{all && <small>{t("{n} hidden", { n: count - 1 })}</small>}{others.length > 0 && <button tabIndex={-1} className="primary" onClick={() => show(others[0])}>{t("{name} is waiting for you", { name: panes[others[0]].title })}</button>}
                  {many && <><button tabIndex={-1} title={t("Move and arrange…")} aria-label={`${t("Move and arrange…")} ${p.title}`} onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); placeMenu({ clientX: r.left, clientY: r.bottom }, p); }}><Icon name="list" /></button>
                  <button tabIndex={-1} title={all ? t("Show all") : t("Show alone")} aria-label={`${all ? t("Show all") : t("Show alone")}: ${p.title}`} onClick={() => enlarge(id)}><Icon name={all ? "less" : "more"} /></button>
                  <button tabIndex={-1} title={t("Close terminal")} aria-label={`${t("Close terminal")}: ${p.title}`} onClick={() => close(id)}><Icon name="close" /></button></>}</div>}
                {waits(id) && tab?.focus !== id && <button className="primary waiting" onClick={() => p.term.focus()}>{t("Waiting for you")}</button>}
                {p.run && moves[p.run] ? <MoveStrip m={moves[p.run]} back={() => p.term.focus()} onError={fail} /> : p.offer && p.state === "connected" && <OfferStrip dir={p.offer} back={() => p.term.focus()} yes={() => answerOffer(p, true)} no={() => answerOffer(p, false)} />}
                {p.state === "closed" && p.again && <RetryStrip next={p.next} now={() => { p.term.focus(); p.term.connect(); }} stop={() => { p.term.focus(); p.term.disconnect(); }} />}
                {p.state === "closed" && !p.again && <div className="ended"><button className="primary" onClick={() => { p.term.focus(); p.term.reconnect(); }}>{t("Connect")}</button>{!("local" in p.term.spec) && <button onClick={() => editPane(p)}>{editText(p)}</button>}<button onClick={() => drop(p.id)}>{t("Close")}</button></div>}</div>;
            })}
            {!measuring && layouts.find((l) => l.id === current && !l.max)?.dividers.map((d) => <Splitter key={d.path || "root"} className={`divider ${d.dir}`} label={t("Dividing line between terminals")} across={d.dir === "row"} value={((d.dir === "row" ? d.x : d.y) - d.start) / d.span * 100} min={10} max={90} step={5} unit="%" set={(v) => { forget(); setTabs((all) => all.map((x) => (x.id === current ? { ...x, layout: setRatio(x.layout, d.path, v / 100) } : x))); }} style={{ left: pct(d.x), top: pct(d.y), width: d.w ? pct(d.w) : undefined, height: d.h ? pct(d.h) : undefined }} onPointerDown={(e) => dragDivider(e, d.path, d.dir, d.start, d.span)} />)}
            {!tabs.length && !measuring && <Start fresh={dialog?.k === "layouts"} tree={tree} run={run} open={openItems} connect={openQuick} layout={(x) => openLayout(x, true)} />}
            {find > 0 && pane && !measuring && <FindBar key={pane.id} term={pane.term} again={find} onClose={() => setFind(0)} />}
          </div>
          {prefs.commandBar && <CommandBar commands={offered} count={receivers} send={(text, ask, scope, sent) => sendCommand(text, true, ask, scope, undefined, sent)} saved={sendSaved} edit={has("commands") ? () => run("commands") : undefined} back={focusTerm} onClose={() => run("command-bar")} />}
          {meter && <div id="measure" role="tabpanel" aria-label={meter.name} className={`measure${meter.full ? " full" : ""}`} hidden={!measuring}><NetPanel {...net} known={[...tree.favorites, ...tree.recent.filter((i) => !tree.favorites.some((f) => f.id === i.id))].filter((i) => i.host && i.protocol !== "serial" && i.protocol !== "local")} onClose={closeMeter} wide={{ ask: meter.ask, full: meter.full, fill: fullMeter, tell: (at, name, on) => setMeter((m) => (m && (m.at !== at || m.name !== name || m.live !== on) ? { ...m, at, name, live: on } : m)) }} /></div>}
        </section>
        {dock && <><Splitter className={`grip${dockLeft ? " left" : ""}`} label={t("Width of the panel")} across flip={!dockLeft} value={dockWidth} min={260} max={800} step={20} unit={t("pixels")} onPointerDown={resizeDock} set={setDockWidth} /><div className={`dock${dockLeft ? " left" : ""}`} style={{ width: dockWidth }} onPointerDown={(e) => { const h = (e.target as Element).closest(".dock > * > header"); if (h) carry(e, { k: "dock" }, h.querySelector("strong")?.textContent ?? ""); }}>
        {files && (pane?.files ? <FilesPanel key={pane.files} term={pane.files} title={pane.title} onClose={() => run("files")} />
          : <aside className="files" aria-label={t("Files")}><header><strong>{t("Files")}</strong><button data-area="" aria-label={t("Close")} onClick={() => run("files")}><Icon name="close" /></button></header><p className="note">{t("Files are shown when the terminal is connected with SSH.")}</p></aside>)}
        {pad && <Scratchpad can={pane?.state === "connected" && !measuring} send={(text) => { pane?.term.paste(text).catch(fail); }} onError={fail} onClose={() => run("scratchpad")} />}
        {scripts && <ScriptsPanel runs={runs} clear={clearRuns} terms={online} where={(to) => <Where to={Object.values(panes).filter((p) => to.includes(p.run))} />} now={pane?.state === "connected" ? pane.run : ""} show={(term) => { const p = Object.values(live.current.panes).find((x) => x.run === term); if (p) show(p.id); }} started={focusTerm} onClose={() => run("scripts")} />}
        {configs && <ConfigPanel changes={changes} clearChanges={clearChanges} reads={reads} clear={clearReads} terms={online} now={pane?.state === "connected" ? pane.run : ""} say={say} plan={() => run("schedules")} onClose={() => run("configs")} />}
        {network && <NetPanel {...net} onClose={() => run("network")} />}
        </div></>}
      </main>
      {/* Beside the rest and not in it, so that what is measured of the window there stays as it was. */}
      <div className="rail" role="group" aria-label={t("Other tools")}>
        {has("files") && <button title={noFiles ? (pane?.state === "connected" ? t("Files can only be moved over SSH") : t("Connect to a server first")) : withKey(t("Files"), "files")} aria-disabled={noFiles || undefined} aria-pressed={files} onClick={() => run("files")}><Icon name="file" /><span>{t("Files")}</span></button>}
        {has("scratchpad") && <button title={t("Scratchpad")} aria-pressed={pad} onClick={() => run("scratchpad")}><Icon name="note" /><span>{t("Scratchpad")}</span></button>}
        {has("scripts") && <button title={t("Scripts")} aria-pressed={scripts} onClick={() => run("scripts")}><Icon name="play" /><span>{t("Scripts")}</span></button>}
        {has("configs") && <button title={t("Configurations")} aria-pressed={configs} onClick={() => run("configs")}><Icon name="diff" /><span>{t("Configs")}</span></button>}
        {has("network") && <button title={t("Network tools")} aria-pressed={network} onClick={() => run("network")}><Icon name="net" /><span>{t("Network")}</span></button>}
        <span className="grow" />
        <button title={withKey(t("Settings"), "settings")} onClick={() => run("settings")}><Icon name="gear" /><span>{t("Settings")}</span></button>
      </div>
      </div>
      <footer className="status"><span>{measuring ? meter!.name : pane ? <><i className={`dot ${status(pane)}`} />{stateText[status(pane)]}</> : "GeekTerm"}</span>{pane && !measuring && <span>{pane.title}{pane.detail && pane.detail !== pane.title ? ` · ${pane.detail}` : ""}</span>}{pane?.plain && !measuring && <span className="error">{t("Not encrypted")}</span>}{pane && !measuring && pane.log !== "off" && <span className={pane.log === "on" ? "rec" : ""}>{pane.log === "on" ? `● ${t("Logging")}` : t("Log paused")}</span>}<span className="grow" />{renewal && ["available", "fetching", "ready"].includes(renewal.state) && <button className="sign" onClick={() => run("update")}>{renewal.state === "ready" ? t("Restart to update") : renewal.state === "fetching" ? t("Fetching {percent} %", { percent: renewal.percent }) : t("Version {version} is out", { version: renewal.version })}</button>}{renewal?.state === "idle" && renewal.error && <button className="sign" onClick={() => run("update")}>{t("The update failed")}</button>}{prefs.updates === "ask" && renewal?.state === "idle" && !renewal.error && <button className="sign" onClick={() => run("update")}>{t("Updates?")}</button>}{tftpOn && <TftpSign open={() => run("tftp")} />}{pane && !measuring && <span>{charsetName(pane?.charset)} · xterm</span>}</footer>
      <div className="hear" role="status">{spoken}</div>
      <Toasts list={toasts} busy={busy || !here} close={unsay} gone={focusTerm} />
      <CarryLayer />
      {menu && <ContextMenu at={menu} onClose={closeMenu} />}
      {dialog?.k === "session" && <SessionDialog initial={dialog.v} from={dialog.from} page={dialog.page} connect={(s) => {
        // One that did not connect is tried again in its place.
        const p = dialog.pane ? live.current.panes[dialog.pane] : undefined;
        if (p?.state !== "closed") return openItems([s]);
        show(p.id);
        p.term.reconnect();
      }} folders={tree.folders} onClose={() => setDialog(null)} />}
      {dialog?.k === "place" && <PlaceDialog name={dialog.name} others={tabs.flatMap((x) => leaves(x.layout)).filter((id) => !leaves(dialog.what).includes(id) && panes[id]).map((id) => { const n = tabs.findIndex((x) => leaves(x.layout).includes(id)) + 1; return { id, title: t("{name}, tab {n}", { name: panes[id].title, n }) }; })} onClose={() => setDialog(null)}
        land={(at, side) => { const l = live.current, to = l.tabs.find((x) => leaves(x.layout).includes(at)), ids = leaves(dialog.what); if (to && ids.every((id) => l.panes[id])) putAt(dialog.what, { at, side }, dialog.focus, to.id); }} />}
      {dialog?.k === "folder" && <FolderDialog initial={dialog.v} folders={tree.folders} onClose={() => setDialog(null)} />}
      {dialog?.k === "move-to" && <MoveToDialog name={dialog.name} not={dialog.not} folders={tree.folders} land={dialog.land} onClose={() => setDialog(null)} />}
      {dialog?.k === "several" && <SeveralDialog items={dialog.v} done={dialog.done} onClose={() => setDialog(null)} />}
      {dialog?.k === "export" && <ExportDialog name={tree.folders.find((f) => f.id === dialog.id)?.name} onClose={() => setDialog(null)} save={async (table) => { const p = await api.export(dialog.id, table); if (p) say(`${t("Sessions exported")}: ${p}`); return p; }} />}
      {dialog?.k === "import-from" && <ImportFrom onClose={() => setDialog(null)} read={(v) => setDialog({ k: "import", v })} />}
      {dialog?.k === "import" && <ImportDialog v={dialog.v} folders={tree.folders} onClose={() => setDialog(null)} done={(n) => say(t("{n} sessions were imported", { n }))} />}
      {dialog?.k === "keys" && <KeysDialog server={pane?.files ? { term: pane.files, title: pane.title, sessionId: "sessionId" in (pane.term.spec) ? pane.term.spec.sessionId : "" } : null} onClose={() => setDialog(null)} />}
      {dialog?.k === "credentials" && <CredentialsDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "hostkeys" && <HostKeysDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "restore" && <RestoreDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "restored" && <RestoredDialog v={dialog.v} onClose={() => setDialog(null)} />}
      {dialog?.k === "backup-done" && <BackupDone path={dialog.path} onClose={() => setDialog(null)} />}
      {dialog?.k === "data" && <DataDialog open={after} onClose={() => setDialog(null)} />}
      {dialog?.k === "sync" && <SyncDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "welcome" && <Welcome fresh={!!fresh} prefs={prefs} save={(p) => api.changePreferences(p).then(() => setPrefs((old) => ({ ...old, ...p })))} run={after} done={() => setDialog(null)} />}
      {dialog?.k === "startup" && <StartupDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "proxies" && <ProxiesDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "inventory" && <InventoryDialog onClose={() => setDialog(null)} done={(n) => say(n === 1 ? t("1 session was saved") : t("{n} sessions were saved", { n }))} />}
      {dialog?.k === "schedules" && <SchedulesDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "settings" && <SettingsDialog prefs={saved} preview={setPreview} open={after} onSaved={(x) => setPrefs((all) => ({ ...all, ...x }))} onClose={() => setDialog(null)} />}
      {dialog?.k === "commands" && <CommandsDialog initial={commands} onClose={() => setDialog(null)} />}
      {dialog?.k === "fill" && <FillDialog command={dialog.v} go={(v) => { const { v: c, scope } = dialog; setDialog(null); sendCommand(c.text, c.enter, c.confirm, scope, v); }} onClose={() => setDialog(null)} />}
      {dialog?.k === "palette" && <Palette idle={!count} recent={tree.recent} folders={tree.folders} commands={receivers("pane") && !measuring ? offered : []} panes={tabs.flatMap((x) => leaves(x.layout)).flatMap((id) => (panes[id] ? [{ id, title: panes[id].title, detail: panes[id].detail }] : []))}
        menu={after} command={(c) => { setDialog(null); sendSaved(c, "pane"); }} show={(id) => { setDialog(null); show(id); }} open={(i) => { setDialog(null); openItems([i]); }} onClose={() => setDialog(null)} />}
      {dialog?.k === "modem" && <MoveDialog term={dialog.pane.run} title={dialog.pane.title} text={(x) => { dialog.pane.term.paste(x).catch(fail); }} onClose={() => setDialog(null)} />}
      {dialog?.k === "report" && <ReportDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "update" && <UpdateDialog x={renewal} ask={prefs.updates === "ask"} open={after} onClose={() => setDialog(null)} />}
      {dialog?.k === "template" && <SaveTemplateDialog from={dialog.v} onClose={() => setDialog(null)} done={() => say(t("The template was saved."))} />}
      {dialog?.k === "templates" && <TemplatesDialog use={(x) => setDialog({ k: "session", v: { ...newSession(inFolder.current), ...x.session, folderId: x.session.folderId || inFolder.current }, from: x.id })} onClose={() => setDialog(null)} />}
      {dialog?.k === "tftp" && <TftpDialog onClose={() => setDialog(null)} />}
      {dialog?.k === "highlight" && <HighlightDialog prefs={saved} onClose={() => setDialog(null)} />}
      {dialog?.k === "layouts" && <LayoutsDialog now={tabs.length ? layoutNow() : ""} open={openLayout} onClose={() => setDialog(null)} />}
      {dialog?.k === "open-list" && <OpenDialog panes={tabs.flatMap((x) => leaves(x.layout)).flatMap((id) => panes[id] ? [{ id, title: panes[id].title, detail: panes[id].detail, state: panes[id].state, again: panes[id].again, status: status(panes[id]) }] : [])} show={(id) => { setDialog(null); show(id); }} act={actOn} onClose={() => setDialog(null)} />}
      {dialog?.k === "lock" && <LockDialog first={dialog.v} onClose={() => setDialog(null)} />}
      {dialog?.k === "schemes" && <SchemesDialog initial={dialog.v} now={isDark ? prefs.darkScheme : prefs.lightScheme} onClose={() => setDialog(null)} />}
      {dialog?.k === "key-map" && <MappingDialog initial={keyList} onClose={() => setDialog(null)} />}
      {dialog?.k === "quick" && <QuickDialog recent={tree.recent} onClose={() => setDialog(null)} onConnect={openQuick} open={(i) => openItems([i])} />}
      {ask && <QuestionDialog key={`${ask.pane}:${ask.id}`} q={ask.q} name={panes[ask.pane]?.title ?? ""} reply={(ok, v, remember) => { panes[ask.pane]?.term.reply(ask.id, ok, v, remember); setAsks((a) => a.filter((x) => x !== ask)); }} />}
      {confirm && <Modal key={confirm.title} describe title={confirm.title} submit={confirm.submit} danger={confirm.danger} onClose={() => { confirm.cancel?.(); setConfirm(null); }} onSubmit={async () => { await confirm.run(); setConfirm(null); }}>{confirm.body}</Modal>}
    </div>
  );
}

function FindBar({ term, again, onClose }: { term: Term; again: number; onClose: () => void }) {
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current!.select(), [again]);
  const [q, setQ] = useState(""), [regex, setRegex] = useState(false), [bad, setBad] = useState(false), [hits, setHits] = useState<Hits | null>(null);
  const [slow, setSlow] = useState(false);
  const show = (ok: boolean, found: Hits | null, late = false) => { setBad(!ok); setHits(found); setSlow(late); };
  const go = (back: boolean, text = q, re = regex) => {
    if (!re || !text) { const ok = term.find(text, back); return show(!text || ok, ok ? term.hits(text) : null); }
    try { new RegExp(text); } catch { term.patterns.stop(); return show(false, null); }
    void findAndShow(term.patterns, text, back, (r) => show(r.ok, r.hits, r.slow));
  };
  useEffect(() => () => { term.patterns.dispose(); term.search.clearDecorations(); }, [term]);
  return (
    <div className="find" role="search" onKeyDown={(e) => { if (e.key === "Escape") onClose(); if (e.key === "Enter" && e.target === input.current) go(!e.shiftKey); }}>
      <input ref={input} value={q} className={bad ? "bad" : ""} aria-invalid={bad} aria-label={t("Find")} placeholder={t("Find")} spellCheck={false} onChange={(e) => { setQ(e.target.value); go(true, e.target.value); }} />
      <small role="status" className={bad ? "error" : ""}>{slow ? t("The pattern is too slow") : bad ? t("No matches") : hits?.n ? t("{i} of {n}", { i: hits.at || "–", n: `${hits.n}${hits.more ? "+" : ""}` }) : ""}</small>
      <button aria-pressed={regex} title={t("Regular expression")} aria-label={t("Regular expression")} onClick={() => { setRegex(!regex); go(true, q, !regex); }}>.*</button>
      <button onClick={() => go(true)}>{t("Previous")}</button><button onClick={() => go(false)}>{t("Next")}</button><button aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button>
    </div>
  );
}
