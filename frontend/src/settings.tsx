// The settings window: categories, a search across all of them, and the look
// of the terminals shown while it is being chosen.
import { useEffect, useId, useMemo, useState, type ReactNode } from "react";
import { api, message, type Info, type Preferences, type Settings } from "./api";
import { isOff, mergeOff, NAMES, NEEDS, type Fn } from "./features";
import { LANGUAGES, languageName, t, terr } from "./i18n";
import { matches, systemOf, type System } from "./logic";
import { allSchemes, schemeName } from "./schemes";
import { searchWords } from "./networds";
import { Icon, Modal } from "./ui";

/** What can be seen at once, before it is saved. */
const LOOK = ["theme", "language", "uiSize", "darkScheme", "lightScheme", "fontFamily", "fontSize", "lineHeight", "letterSpacing", "cursorStyle", "cursorBlink", "boldBright", "contrast"] as const;
export const lookOf = (p: Preferences): Partial<Preferences> => Object.fromEntries(LOOK.map((k) => [k, p[k]]));
const FONTS = ["Andale Mono", "Cascadia Code", "Cascadia Mono", "Consolas", "Courier New", "DejaVu Sans Mono", "Fira Code", "Fira Mono", "Hack", "IBM Plex Mono", "Inconsolata", "JetBrains Mono", "Liberation Mono", "Lucida Console", "Menlo", "MesloLGS NF", "Monaco", "Noto Sans Mono", "PT Mono", "Roboto Mono", "SF Mono", "Source Code Pro", "Ubuntu Mono"];

/** A font that is not there is drawn as the one after it, so it is as wide as that one. */
function hasFont(name: string): boolean {
  const c = document.createElement("canvas").getContext("2d");
  if (!c) return true;
  const wide = (f: string) => { c.font = `72px ${f}`; return c.measureText("mmMWli10Oo@#").width; };
  return ["monospace", "serif", "sans-serif"].some((f) => wide(`"${name}", ${f}`) !== wide(f));
}

/** What the user calls things on each system. */
const words = (os: System) => ({
  darwin: { system: "macOS", files: t("Show in Finder"), reader: "VoiceOver", store: t("the keychain of macOS"), clouds: "iCloud Drive, OneDrive, Google Drive", font: "SF Mono, Menlo", alt: "Option", notice: t("Show a number on the icon in the Dock") },
  windows: { system: "Windows", files: t("Show in File Explorer"), reader: t("Narrator, NVDA or JAWS"), store: t("the Credential Manager of Windows"), clouds: "OneDrive, iCloud Drive, Google Drive", font: "Cascadia Mono, Consolas", alt: "Alt", notice: t("Flash the button on the taskbar") },
  linux: { system: t("the desktop"), files: t("Show in the file manager"), reader: "Orca", store: t("the keyring of the desktop"), clouds: "Dropbox, OneDrive, Google Drive", font: "DejaVu Sans Mono", alt: "Alt", notice: t("Flash the button on the taskbar") },
})[os];

export const RELEASES = "https://github.com/patricklind/GeekTerm/releases/latest";
const FILLED = "{name} {host} {date} {time} {year} {month} {day} {hour} {minute} {second}"; // as in the dialog of a session
const FUNCTIONS_PAGE = 1;
let lastPage = 0; // the window opens where it was left
export const openAtFunctions = () => { lastPage = FUNCTIONS_PAGE; };

/** Passes on only what can be used; an unfinished number is put back when the field is left. */
function Num({ value, set, min, max, step = 1, holder }: { value: number | undefined; set: (n: number | undefined) => void; min: number; max: number; step?: number; holder?: string }) {
  const show = value === undefined ? "" : String(value), [s, setS] = useState(show);
  useEffect(() => { if (s === "" || Number(s) !== value) setS(show); }, [value]);
  return <input type="number" min={min} max={max} step={step} required={holder === undefined} placeholder={holder} value={s} onBlur={(e) => { if (!e.target.validity.valid) setS(show); }}
    onChange={(e) => { setS(e.target.value); if (e.target.validity.valid && !e.target.validity.badInput) set(e.target.value === "" ? undefined : Number(e.target.value)); }} />;
}

interface Opt { label: string; hint?: string; more?: string; keys: (keyof Preferences)[]; tall?: boolean; plain?: boolean; el: ReactNode }
interface Group { name: string; rows: (Opt | false | undefined)[] }

export function SettingsDialog({ prefs, preview, open, onSaved, onClose }: { prefs: Preferences; preview: (p: Partial<Preferences> | null) => void; open: (action: string) => void; onSaved: (p: Partial<Preferences>) => void; onClose: () => void }) {
  const [p, setP] = useState(prefs), [first] = useState(prefs), [std, setStd] = useState<Preferences | null>(null), [info, setInfo] = useState<Info | null>(null);
  const [q, setQ] = useState(""), [at, setAt] = useState(lastPage), [err, setErr] = useState("");
  const id = useId();
  useEffect(() => { api.info().then(setInfo, () => {}); api.defaultPreferences().then(setStd, () => {}); }, []);
  useEffect(() => { preview(lookOf(p)); }, [p]);
  useEffect(() => () => preview(null), []);
  lastPage = at;
  const os = info ? (["darwin", "windows"].includes(info.os) ? (info.os as System) : "linux") : systemOf(navigator.platform), mac = os === "darwin", w = words(os);
  const fonts = useMemo(() => FONTS.filter(hasFont), []), [other, setOther] = useState(false);

  const up = (x: Partial<Preferences>) => setP((old) => ({ ...old, ...x }));
  const all = (x: Partial<Settings>) => up({ defaults: { ...p.defaults, ...x } });
  const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
  const save = async () => {
    const x = Object.fromEntries(Object.entries(p).filter(([k, v]) => !same(v, prefs[k as keyof Preferences]))) as Partial<Preferences>;
    if (same(p.off, first.off)) delete x.off;
    else x.off = mergeOff(prefs.off, first.off, p.off); // another window may have turned others off
    if (Object.keys(x).length) { await api.changePreferences(x); onSaved(x); }
  };
  // What is chosen here is kept when another window is opened from here.
  const go = (a: string) => save().then(() => open(a), (e) => setErr(message(e)));

  type Bool = { [K in keyof Preferences]: Preferences[K] extends boolean ? K : never }[keyof Preferences];
  const yes = (k: Bool, label: string, hint?: string): Opt => ({ label, hint, keys: [k], el: <input type="checkbox" checked={p[k]} onChange={(e) => up({ [k]: e.target.checked })} /> });
  const num = (k: "fontSize" | "scrollback" | "lineHeight" | "letterSpacing" | "scrollSpeed" | "fastScroll" | "retries" | "lockMinutes", label: string, min: number, max: number, hint?: string, step?: number): Opt =>
    ({ label, hint, keys: [k], el: <Num value={p[k]} min={min} max={max} step={step} set={(n) => up({ [k]: n })} /> });
  const pick = <K extends keyof Preferences>(k: K, label: string, options: [Preferences[K], string][], hint?: string): Opt =>
    ({ label, hint, more: `${options.map((o) => o[1]).join(" ")} ${searchWords()[k] ?? ""}`, keys: [k], el: <select value={String(p[k])} onChange={(e) => up({ [k]: options.find((o) => String(o[0]) === e.target.value)![0] })}>{options.map(([v, n]) => <option key={String(v)} value={String(v)}>{n}</option>)}</select> });
  const button = (label: string, text: string, action: string, hint?: string): Opt => ({ label, hint, more: `${text} ${searchWords()[action] ?? ""}`, keys: [], plain: true, el: <button type="button" onClick={() => void go(action)}>{text}</button> });
  const text = (k: "username" | "termType" | "logName" | "logLine", label: string, holder: string, hint?: string): Opt =>
    ({ label, hint, keys: ["defaults"], el: <input value={p.defaults[k] ?? ""} placeholder={holder} maxLength={256} spellCheck={false} autoCapitalize="off" onChange={(e) => all({ [k]: e.target.value || undefined })} /> });
  const every = (k: "logEnabled" | "logDaily" | "logAppend", label: string, hint?: string): Opt => ({ label, hint, keys: ["defaults"], el: <input type="checkbox" checked={!!p.defaults[k]} onChange={(e) => all({ [k]: e.target.checked || undefined })} /> });
  const colours = (dark: boolean, label: string): Opt => {
    const k = dark ? "darkScheme" : "lightScheme", list = allSchemes().filter((s) => s.dark === dark), now = list.some((s) => s.id === p[k]) ? p[k] : "";
    return { label, keys: [k], tall: true, plain: true, more: list.map(schemeName).join(" "), el: <div className="schemes" role="radiogroup" aria-label={label}>{list.map((s) => <label className="scheme" key={s.id}>
      <input type="radio" name={k} checked={s.id === now} onChange={() => up({ [k]: s.id })} />
      <span className="swatch" aria-hidden="true" style={{ background: s.theme.background, color: s.theme.foreground }}>sw1# show ip<br />{[s.theme.red, s.theme.green, s.theme.yellow, s.theme.blue, s.theme.magenta, s.theme.cyan].map((c) => <i key={c} style={{ background: c }} />)}</span>
      <span>{schemeName(s)}</span></label>)}</div> };
  };

  const fn = (f: Fn, hint: string): Opt => {
    const needs = NEEDS[f], stuck = !!needs && isOff(p.off, needs);
    return { label: t(NAMES[f]), hint: stuck ? t("Needs {name}.", { name: t(NAMES[needs]) }) : hint, keys: ["off"],
      el: <input type="checkbox" disabled={stuck} checked={!isOff(p.off, f)} onChange={(e) => up({ off: e.target.checked ? p.off.filter((x) => x !== f) : [...p.off, f] })} /> };
  };

  const folder = (what: "logs" | "data") => <button type="button" onClick={() => api.showFolder(what).catch((e) => setErr(message(e)))}>{w.files}</button>;
  const gone = !!p.fontFamily && !hasFont(p.fontFamily), typed = other || (!!p.fontFamily && !fonts.includes(p.fontFamily));
  const lostShell = !!info && !!p.shell && !info.shells.some((s) => s.id === p.shell);

  const pages: { name: string; icon: string; intro?: string; groups: Group[] }[] = [
    { name: t("General"), icon: "gear", groups: [
      { name: t("When GeekTerm starts"), rows: [
        pick("restore", t("At start"), [["tabs", t("Bring back tabs, connect with Enter")], ["connect", t("Bring back tabs and connect")], ["off", t("Start empty")]]),
        button(t("Sessions that open at start"), t("Sessions at start…"), "startup", t("They open and connect each time GeekTerm starts.")) ] },
      { name: t("Windows and tabs"), rows: [
        pick("language", t("Language"), [["system", info ? t("Follow the system ({name})", { name: languageName(info.language) }) : t("Follow the system")], ...LANGUAGES], p.language === "system" ? t("The first of the languages of this computer that GeekTerm has, and otherwise English.") : undefined),
        pick("reuse", t("When a session is already open"), [[false, t("Open another terminal")], [true, t("Show the one that is open")]]),
        yes("confirmClose", t("Ask before closing a connected terminal"), t("GeekTerm always asks before closing several.")),
        yes("commandBar", t("Show the command line"), t("Sends one command to one or more terminals.")),
        yes("notices", w.notice, t("When a connection is lost or asks for something, and when scripts, transfers and scheduled readings are done. Only while you work in another program.")) ] },
      { name: t("Several computers"), rows: [
        button(t("The same sessions on several computers"), t("Synchronise…"), "sync", t("Encrypted, directly between them or through your own cloud folder: {list}.", { list: w.clouds })) ] } ] },
    // At FUNCTIONS_PAGE.
    { name: t("Functions"), icon: "list", intro: t("Turn off what you do not use. It disappears from menus, toolbar and keys on this computer. Nothing you have saved is deleted."), groups: [
      { name: t("Commands and configurations"), rows: [
        fn("commands", t("Commands you send often.")), fn("scripts", t("Several steps that run by themselves.")),
        fn("configs", t("Save, compare and send configurations.")), fn("schedules", t("Reads configurations at fixed times.")) ] },
      { name: t("Files"), rows: [
        fn("files", t("Move files over SSH.")), fn("modem", t("For equipment without SFTP, such as over a serial cable.")), fn("tftp", t("Lets equipment fetch files from this computer.")) ] },
      { name: t("Other tools"), rows: [
        fn("network", t("Ping, route, ports, DNS and more.")), fn("diagnose", t("Looks for faults in what the equipment has written.")),
        fn("inventory", t("Makes sessions from NetBox, LibreNMS and labs.")), fn("scratchpad", t("Notes beside the terminal.")) ] } ] },
    { name: t("Appearance"), icon: "look", groups: [
      { name: t("Window"), rows: [
        pick("theme", t("Theme"), [["system", t("Follow {system}", { system: w.system })], ["dark", t("Dark")], ["light", t("Light")]]),
        pick("uiSize", t("Size of everything"), [80, 90, 100, 110, 125, 150, 175, 200].map((n) => [n, `${n} %`]), t("Lists, dialogs and terminals.")) ] },
      { name: t("Colours in terminals"), rows: [colours(true, t("With the dark theme")), colours(false, t("With the light theme")),
        button(t("Your own colours"), t("Own colours…"), "schemes", t("Make them here, or import from another terminal.")),
        pick("contrast", t("Contrast"), [[1, t("As the program chose")], [3, t("Normal")], [4.5, t("High")], [7, t("Highest")]], t("Makes text that is hard to read darker or lighter.")),
        yes("boldBright", t("Bold text in bright colours")),
        button(t("Colour words and addresses"), t("Highlighting…"), "highlight") ] },
      { name: t("Text and cursor"), rows: [
        { label: t("Terminal font"), hint: gone ? t("Not found on this computer, so the standard font is used.") : typed ? t("Must be installed on this computer.") : undefined, more: fonts.join(" "), keys: ["fontFamily"], el: <span className="font">
          <select aria-label={t("Terminal font")} value={typed ? "?" : p.fontFamily} onChange={(e) => { const v = e.target.value; setOther(v === "?"); if (v !== "?") up({ fontFamily: v }); }}><option value="">{t("Standard ({name})", { name: w.font })}</option>{fonts.map((f) => <option key={f}>{f}</option>)}<option value="?">{t("Another…")}</option></select>
          {typed && <input aria-label={t("Name of the font")} value={p.fontFamily} placeholder={t("Name of the font")} maxLength={64} spellCheck={false} onChange={(e) => { setOther(true); up({ fontFamily: e.target.value }); }} />}</span> },
        num("fontSize", t("Font size"), 6, 72), num("lineHeight", t("Line height"), 1, 2, undefined, 0.05), num("letterSpacing", t("Space between letters"), 0, 10),
        pick("cursorStyle", t("Cursor"), [["block", t("Block")], ["bar", t("Bar")], ["underline", t("Underline")]]), yes("cursorBlink", t("Blinking cursor")) ] } ] },
    { name: t("Terminal"), icon: "terminal", groups: [
      { name: t("Local terminals"), rows: [
        !!info && (info.shells.length > 1 || !!p.shell) && pick("shell", t("Shell"), [["", os === "windows" ? t("Standard ({name})", { name: "Windows PowerShell" }) : t("The one of your user account")], ...info.shells.map((x) => [x.id, x.id === "cmd" ? t("Command Prompt") : x.name] as [string, string]), ...(lostShell ? [[p.shell, t("{name} (not found)", { name: p.shell })] as [string, string]] : [])], lostShell ? t("It is not on this computer, so the standard one is used.") : t("Used from the next local terminal you open.")) ] },
      { name: t("Scrolling"), rows: [
        num("scrollback", t("Scrollback lines"), 0, 1_000_000, t("For each terminal. A high number uses much memory with many terminals.")),
        yes("typeScrolls", t("Go to the bottom when typing")), yes("keepErased", t("Keep the text when a program clears the screen"), t("It is moved up into the scrollback.")),
        num("scrollSpeed", t("Scroll speed"), 1, 10), num("fastScroll", t("Scroll speed with {key} held down", { key: w.alt }), 1, 50) ] },
      { name: t("When you are looking at another terminal"), rows: [
        pick("bell", t("Bell"), [["off", t("Ignore")], ["mark", t("Mark the tab")], ["sound", t("Mark the tab and play a sound")]]), yes("activity", t("Mark tabs with new output")) ] },
      { name: t("Accessibility"), rows: [yes("screenReader", t("Support screen readers"), t("Lets a screen reader such as {name} read the terminal. Uses more power.", { name: w.reader }))] } ] },
    { name: t("Keyboard and mouse"), icon: "keyboard", groups: [
      { name: t("Copy and paste"), rows: [
        yes("copySelect", t("Copy when text is selected"), t("Copying selected terminal text replaces the current system clipboard.")),
        pick("rightClick", t("Right mouse button"), [["menu", t("Shows a menu")], ["paste", t("Pastes")]], p.rightClick === "paste" ? t("Hold Shift to get the menu.") : undefined),
        yes("middlePaste", t("Paste with the middle mouse button")),
        yes("confirmPaste", t("Ask before pasting several lines"), t("GeekTerm always asks when a line may restart or delete something.")),
        { label: t("Characters that end a word"), hint: t("For a double click."), keys: ["separators"], el: <input className="mono" value={p.separators} maxLength={64} spellCheck={false} onChange={(e) => up({ separators: e.target.value })} /> } ] },
      { name: t("Mouse"), rows: [
        pick("linkClick", t("Open links with"), [[false, mac ? t("Cmd and a click") : t("Ctrl and a click")], [true, t("A click")]], t("The address is always shown first.")),
        mac && yes("forceSelect", t("Select text with Option held down"), t("Also in programs that use the mouse themselves.")) ] },
      { name: t("Keyboard"), rows: [
        button(t("Your own keys"), t("Keys…"), "key-map"),
        mac && yes("optionMeta", t("Option key as Meta"), t("Sends Esc before the letter, as Emacs and shells expect. Characters such as @ and { can then not be typed with Option.")) ] } ] },
    { name: t("Connections"), icon: "net", groups: [
      { name: t("When the network is lost"), rows: [yes("reconnect", t("Reconnect by itself"), t("Never after a refused login.")), num("retries", t("Number of attempts"), 1, 1000)] },
      { name: t("For all sessions"), rows: [
        text("username", t("User name"), t("ask when connecting"), t("A folder or a session can always have its own.")),
        { label: t("Keepalive (seconds)"), hint: t("Sends a small sign of life so that a quiet connection is not cut. 0 turns it off."), keys: ["defaults"], el: <Num value={p.defaults.keepaliveSec} holder="30" min={0} max={3600} set={(n) => all({ keepaliveSec: n })} /> },
        { label: t("Timeout (seconds)"), hint: t("How long to wait for a server before giving up."), keys: ["defaults"], el: <Num value={p.defaults.connectTimeoutSec} holder="15" min={1} max={600} set={(n) => all({ connectTimeoutSec: n })} /> },
        text("termType", t("Terminal type"), "xterm-256color", t("Leave it unless the equipment shows strange characters.")) ] } ] },
    { name: t("Security"), icon: "lock", groups: [
      { name: t("Data on this computer"), rows: [button(t("Encryption, and where the data is"), t("Move or encrypt…"), "data", t("Protects hosts, user names and notes if somebody gets the files."))] },
      { name: t("When you leave the computer"), rows: [button(t("Lock GeekTerm with a password"), t("Lock…"), "lock-setup", t("Hides all windows until the password is typed. Terminals stay connected."))] },
      { name: t("Passwords and keys"), rows: [
        num("lockMinutes", t("Lock password managers after (minutes)"), 1, 1440, t("Counted from the last use. The passwords are then forgotten.")),
        button(t("Logins used by several sessions"), t("Credential profiles…"), "credentials", t("Passwords that GeekTerm keeps for you are in {store}.", { store: w.store })), button(t("Your own SSH keys"), t("SSH keys…"), "keys"), button(t("Servers you trust"), t("Host keys…"), "hostkeys"), button(t("Proxies used by several sessions"), t("Proxies…"), "proxies") ] } ] },
    { name: t("Logs"), icon: "note", groups: [
      { name: t("For all sessions"), rows: [
        every("logEnabled", t("Log every session to a file"), t("The log holds what is shown in the terminal, not passwords that are typed blind. A folder or a session can choose otherwise.")),
        text("logName", t("File name"), "{name}_{date}_{time}", t("Below the log folder; / makes a folder. {names} are filled in: {list}", { names: "{name}", list: FILLED })), every("logDaily", t("New file each day")), every("logAppend", t("Continue in the file if it exists")), text("logLine", t("Before each line"), "[{time}] ", t("Leave it empty for nothing. {list} are filled in.", { list: FILLED })) ] },
      { name: t("Folder"), rows: [{ label: t("Log folder"), more: w.files, hint: p.logDir || info?.logDir, keys: ["logDir"], plain: true, el: <span className="two">{!p.logDir || p.logDir === prefs.logDir ? folder("logs") : null}<button type="button" onClick={() => api.pickLogDir().then((d) => { if (d) up({ logDir: d }); }, (e) => setErr(message(e)))}>{t("Choose…")}</button>{p.logDir && <button type="button" onClick={() => up({ logDir: "" })}>{t("Standard")}</button>}</span> }] } ] },
    { name: t("Updates"), icon: "refresh", groups: [
      { name: t("New versions of GeekTerm"), rows: [
        { label: t("Version"), keys: [], plain: true, el: <span className="mono">{info?.version}</span> },
        // Without being allowed to replace itself it can only tell.
        pick("updates", t("Look for new versions"), [...(p.updates === "ask" ? [["ask", t("Not chosen: only when I ask")] as ["ask", string]] : []), ["tell", t("Look once a day and tell me")], ...(!info?.noUpdate || p.updates === "fetch" ? [["fetch", t("Fetch them too, and ask before restarting")] as ["fetch", string]] : []), ["off", t("Only when I ask")]],
          `${p.updates === "ask" ? t("GeekTerm does not look by itself until you choose it here.") + " " : ""}${t("Asks GitHub for the newest version. Nothing about you or your sessions is sent.")}`),
        button(t("Look for a new version"), t("Look now…"), "update"),
        !!info?.noUpdate && { label: t("This copy cannot update itself"), hint: terr(info.noUpdate), keys: [], plain: true, el: <button type="button" onClick={() => api.openURL(RELEASES).catch((e) => setErr(message(e)))}>{t("Open the page…")}</button> } ] } ] },
    { name: t("About"), icon: "info", groups: [
      { name: "GeekTerm", rows: [
        { label: t("Version"), keys: [], plain: true, el: <span className="mono">{info && `${info.version} · ${{ darwin: "macOS", windows: "Windows", linux: "Linux" }[os]} · ${info.arch === "arm64" ? "ARM64" : "x64"}`}</span> },
        { label: t("Data folder"), more: w.files, hint: info?.dataDir, keys: [], plain: true, el: <span className="two">{folder("data")}<button type="button" onClick={() => void go("data")}>{t("Move or encrypt…")}</button></span> },
        button(t("A copy of sessions, profiles and settings"), t("Back up database…"), "backup"),
        button(t("Something that does not work"), t("Report a bug…"), "report") ] },
      { name: t("Start over"), rows: [{ label: t("All settings as they were from the start"), hint: t("Sessions, profiles, commands and highlighting are kept. Nothing changes until you save."), keys: [], plain: true,
        el: <button type="button" disabled={!std} onClick={() => std && setP({ ...std, highlight: p.highlight, highlights: p.highlights, language: p.language })}>{t("Restore")}</button> }] } ] },
  ];

  const search = q.trim();
  const shown = (search ? pages : [pages[at]]).flatMap((x) => x.groups.map((g) => ({ ...g, name: search ? `${x.name} · ${g.name}` : g.name,
    rows: g.rows.filter((r): r is Opt => !!r && (!search || matches(search, `${r.label} ${r.hint ?? ""} ${r.more ?? ""} ${g.name} ${x.name}`))) }))).filter((g) => g.rows.length);
  // Those on this page that are not as they were from the start.
  const mine = search || !std ? [] : [...new Set(pages[at].groups.flatMap((g) => g.rows).flatMap((r) => (r ? r.keys : [])))];
  const fresh = (): Partial<Preferences> => {
    const x = Object.fromEntries(mine.map((k) => [k, std![k]])) as Partial<Preferences>;
    if (!("defaults" in x)) return x;
    const logs = ["logEnabled", "logName", "logDaily", "logAppend", "logLine"] as const, onLogs = mine.includes("logDir");
    return { ...x, defaults: Object.fromEntries(Object.entries(p.defaults).filter(([k]) => (logs as readonly string[]).includes(k) !== onLogs)) };
  };
  const changed = mine.length > 0 && Object.entries(fresh()).some(([k, v]) => !same(v, p[k as keyof Preferences]));
  return (
    <Modal title={t("Settings")} className="settings" onClose={onClose} onSubmit={async () => { await save(); onClose(); }}
      extra={changed && <button type="button" onClick={() => up(fresh())}>{t("Standard values for this page")}</button>}>
      <div className="cats"><div className="search"><Icon name="search" /><input data-first="" type="search" value={q} aria-label={t("Search settings")} placeholder={t("Search settings")} spellCheck={false}
        onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") e.preventDefault(); if (e.key === "Escape" && q) { e.preventDefault(); e.stopPropagation(); setQ(""); } }} /></div>
        <nav aria-label={t("Categories")}>{pages.map((x, i) => <button type="button" key={x.name} aria-current={!search && i === at ? "page" : undefined} onClick={() => { setQ(""); setAt(i); }}><Icon name={x.icon} />{x.name}</button>)}</nav></div>
      <div className="prefs" key={search ? "found" : at}>
        {err && <p className="error" role="alert">{terr(err)}</p>}
        {!search && pages[at].intro && <p className="note">{pages[at].intro}</p>}
        {shown.map((g, i) => <section key={g.name} aria-labelledby={`${id}${i}`}><h3 id={`${id}${i}`}>{g.name}</h3><div className="group">{g.rows.map((r) => {
          const C = r.plain ? "div" : "label";
          // Settings for all sessions share one key, and so do the functions, so they are only put back together.
          const back = std && r.keys.length && !r.keys.includes("defaults") && !r.keys.includes("off") && r.keys.some((k) => !same(p[k], std[k])) ? Object.fromEntries(r.keys.map((k) => [k, std[k]])) as Partial<Preferences> : null;
          return <div className="line" key={r.label}><C className={`opt${r.tall ? " tall" : ""}`}><span>{r.label}{r.hint && <small>{r.hint}</small>}</span>{r.el}</C>
            {back && <button type="button" className="back" title={t("Put back the standard value")} aria-label={`${t("Put back the standard value")}: ${r.label}`} onClick={() => { setOther(false); up(back); }}><Icon name="undo" /></button>}</div>;
        })}</div></section>)}
        {!shown.length && <p className="note" role="status">{t("Nothing found")}</p>}
      </div>
    </Modal>
  );
}
