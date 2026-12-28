// The settings window: categories, a search across all of them, and the look
// of the terminals shown while it is being chosen.
import { useEffect, useId, useState, type ReactNode } from "react";
import { api, message, type Info, type Preferences, type Settings } from "./api";
import { t, terr } from "./i18n";
import { matches } from "./logic";
import { allSchemes, schemeName } from "./schemes";
import { Icon, Modal } from "./ui";

/** What can be seen at once, before it is saved. */
const LOOK = ["theme", "language", "uiSize", "darkScheme", "lightScheme", "fontFamily", "fontSize", "lineHeight", "letterSpacing", "cursorStyle", "cursorBlink", "boldBright", "contrast"] as const;
export const lookOf = (p: Preferences): Partial<Preferences> => Object.fromEntries(LOOK.map((k) => [k, p[k]]));
const FONTS = ["Cascadia Code", "Cascadia Mono", "Consolas", "Courier New", "DejaVu Sans Mono", "Fira Code", "Hack", "IBM Plex Mono", "JetBrains Mono", "Menlo", "Monaco", "SF Mono", "Source Code Pro", "Ubuntu Mono"];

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
  const [p, setP] = useState(prefs), [std, setStd] = useState<Preferences | null>(null), [info, setInfo] = useState<Info | null>(null);
  const [q, setQ] = useState(""), [at, setAt] = useState(0), [err, setErr] = useState("");
  const id = useId();
  useEffect(() => { api.info().then(setInfo, () => {}); api.defaultPreferences().then(setStd, () => {}); }, []);
  useEffect(() => { preview(lookOf(p)); }, [p]);
  useEffect(() => () => preview(null), []);

  const up = (x: Partial<Preferences>) => setP((old) => ({ ...old, ...x }));
  const all = (x: Partial<Settings>) => up({ defaults: { ...p.defaults, ...x } });
  const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
  const save = async () => {
    const x = Object.fromEntries(Object.entries(p).filter(([k, v]) => !same(v, prefs[k as keyof Preferences]))) as Partial<Preferences>;
    if (Object.keys(x).length) { await api.changePreferences(x); onSaved(x); }
  };
  // What is chosen here is kept when another window is opened from here.
  const go = (a: string) => save().then(() => open(a), (e) => setErr(message(e)));

  type Bool = { [K in keyof Preferences]: Preferences[K] extends boolean ? K : never }[keyof Preferences];
  const yes = (k: Bool, label: string, hint?: string): Opt => ({ label, hint, keys: [k], el: <input type="checkbox" checked={p[k]} onChange={(e) => up({ [k]: e.target.checked })} /> });
  const num = (k: "fontSize" | "scrollback" | "lineHeight" | "letterSpacing" | "scrollSpeed" | "fastScroll" | "retries" | "lockMinutes", label: string, min: number, max: number, hint?: string, step?: number): Opt =>
    ({ label, hint, keys: [k], el: <Num value={p[k]} min={min} max={max} step={step} set={(n) => up({ [k]: n })} /> });
  const pick = <K extends keyof Preferences>(k: K, label: string, options: [Preferences[K], string][], hint?: string): Opt =>
    ({ label, hint, more: options.map((o) => o[1]).join(" "), keys: [k], el: <select value={String(p[k])} onChange={(e) => up({ [k]: options.find((o) => String(o[0]) === e.target.value)![0] })}>{options.map(([v, n]) => <option key={String(v)} value={String(v)}>{n}</option>)}</select> });
  const button = (label: string, text: string, action: string, hint?: string): Opt => ({ label, hint, keys: [], plain: true, el: <button type="button" onClick={() => void go(action)}>{text}</button> });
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

  const pages: { name: string; groups: Group[] }[] = [
    { name: t("General"), groups: [
      { name: "GeekTerm", rows: [
        pick("language", t("Language"), [["system", info ? t("Follow the system ({name})", { name: info.language === "da" ? "Dansk" : "English" }) : t("Follow the system")], ["da", "Dansk"], ["en", "English"]], p.language === "system" ? t("Danish or English, whichever comes first in the languages of this computer.") : undefined),
        pick("restore", t("At start"), [["tabs", t("Bring back tabs, connect with Enter")], ["connect", t("Bring back tabs and connect")], ["off", t("Start empty")]]),
        pick("updates", t("New versions of GeekTerm"), [...(p.updates === "ask" ? [["ask", t("Not chosen: only when I ask")] as ["ask", string]] : []), ["tell", t("Look once a day and tell me")], ["fetch", t("Fetch them too, and ask before restarting")], ["off", t("Only when I ask")]], t("Asks GitHub for the newest version. Nothing about you or your sessions is sent.")),
        button(t("Look for a new version"), t("Look now…"), "update"),
        button(t("Something that does not work"), t("Report a bug…"), "report"),
        button(t("The same sessions on several computers"), t("Synchronise…"), "sync", t("Encrypted, through your own iCloud Drive, OneDrive or Google Drive.")),
        button(t("Sessions that open at start"), t("Sessions at start…"), "startup", t("They open and connect each time GeekTerm starts.")),
        pick("reuse", t("When a session is already open"), [[false, t("Open another terminal")], [true, t("Show the one that is open")]]),
        yes("confirmClose", t("Ask before closing a connected terminal"), t("GeekTerm always asks before closing several.")),
        yes("commandBar", t("Show the command line"), t("Sends one command to one or more terminals.")) ] } ] },
    { name: t("Appearance"), groups: [
      { name: t("Window"), rows: [
        pick("theme", t("Theme"), [["system", t("Follow the system")], ["dark", t("Dark")], ["light", t("Light")]]),
        pick("uiSize", t("Size of everything"), [80, 90, 100, 110, 125, 150, 175, 200].map((n) => [n, `${n} %`]), t("Lists, dialogs and terminals.")) ] },
      { name: t("Colours in terminals"), rows: [colours(true, t("With the dark theme")), colours(false, t("With the light theme")),
        button(t("Your own colours"), t("Own colours…"), "schemes", t("Make them here, or import from another terminal.")),
        pick("contrast", t("Contrast"), [[1, t("As the program chose")], [3, t("Normal")], [4.5, t("High")], [7, t("Highest")]], t("Makes text that is hard to read darker or lighter.")),
        yes("boldBright", t("Bold text in bright colours")),
        button(t("Colour words and addresses"), t("Highlighting…"), "highlight") ] },
      { name: t("Text and cursor"), rows: [
        { label: t("Terminal font"), hint: t("Must be installed on this computer."), keys: ["fontFamily"], el: <><input list={`${id}f`} value={p.fontFamily} placeholder="SF Mono / Menlo / Consolas" spellCheck={false} onChange={(e) => up({ fontFamily: e.target.value })} /><datalist id={`${id}f`}>{FONTS.map((f) => <option key={f} value={f} />)}</datalist></> },
        num("fontSize", t("Font size"), 6, 72), num("lineHeight", t("Line height"), 1, 2, undefined, 0.05), num("letterSpacing", t("Space between letters"), 0, 10),
        pick("cursorStyle", t("Cursor"), [["block", t("Block")], ["bar", t("Bar")], ["underline", t("Underline")]]), yes("cursorBlink", t("Blinking cursor")) ] } ] },
    { name: t("Terminal"), groups: [
      { name: t("Scrolling"), rows: [
        num("scrollback", t("Scrollback lines"), 0, 1_000_000, t("For each terminal. A high number uses much memory with many terminals.")),
        yes("typeScrolls", t("Go to the bottom when typing")), yes("keepErased", t("Keep the text when a program clears the screen"), t("It is moved up into the scrollback.")),
        num("scrollSpeed", t("Scroll speed"), 1, 10), num("fastScroll", t("Scroll speed with Alt held down"), 1, 50) ] },
      { name: t("When you are looking at another terminal"), rows: [
        pick("bell", t("Bell"), [["off", t("Ignore")], ["mark", t("Mark the tab")], ["sound", t("Mark the tab and play a sound")]]), yes("activity", t("Mark tabs with new output")) ] },
      { name: t("When you are working in another program"), rows: [
        yes("notices", t("Show on GeekTerm's icon that something happened"), t("When a connection is lost or asks for something, and when scripts, transfers and scheduled readings are done.")) ] },
      { name: t("Accessibility"), rows: [yes("screenReader", t("Support screen readers"), t("Lets a screen reader read the terminal. Uses more power."))] } ] },
    { name: t("Keyboard and mouse"), groups: [
      { name: t("Copy and paste"), rows: [
        yes("copySelect", t("Copy when text is selected")),
        pick("rightClick", t("Right mouse button"), [["menu", t("Shows a menu")], ["paste", t("Pastes")]], p.rightClick === "paste" ? t("Hold Shift to get the menu.") : undefined),
        yes("middlePaste", t("Paste with the middle mouse button")),
        yes("confirmPaste", t("Ask before pasting several lines"), t("GeekTerm always asks when a line may restart or delete something.")),
        { label: t("Characters that end a word"), hint: t("For a double click."), keys: ["separators"], el: <input className="mono" value={p.separators} maxLength={64} spellCheck={false} onChange={(e) => up({ separators: e.target.value })} /> } ] },
      { name: t("Mouse"), rows: [
        pick("linkClick", t("Open links with"), [[false, info?.os === "darwin" ? t("Cmd and a click") : t("Ctrl and a click")], [true, t("A click")]], t("The address is always shown first.")),
        info?.os === "darwin" && yes("forceSelect", t("Select text with Option held down"), t("Also in programs that use the mouse themselves.")) ] },
      { name: t("Keyboard"), rows: [
        button(t("Your own keys"), t("Keys…"), "key-map"),
        info?.os === "darwin" && yes("optionMeta", t("Option key as Meta"), t("Sends Esc before the letter, as Emacs and shells expect. Characters such as @ and { can then not be typed with Option.")) ] } ] },
    { name: t("Connections"), groups: [
      { name: t("When the network is lost"), rows: [yes("reconnect", t("Reconnect by itself"), t("Never after a refused login.")), num("retries", t("Number of attempts"), 1, 1000)] },
      { name: t("For all sessions"), rows: [
        text("username", t("User name"), t("ask when connecting"), t("A folder or a session can always have its own.")),
        { label: t("Keepalive (seconds)"), hint: t("0 turns it off."), keys: ["defaults"], el: <Num value={p.defaults.keepaliveSec} holder="30" min={0} max={3600} set={(n) => all({ keepaliveSec: n })} /> },
        { label: t("Timeout (seconds)"), keys: ["defaults"], el: <Num value={p.defaults.connectTimeoutSec} holder="15" min={1} max={600} set={(n) => all({ connectTimeoutSec: n })} /> },
        text("termType", t("Terminal type"), "xterm-256color") ] } ] },
    { name: t("Security"), groups: [
      { name: t("Data on this computer"), rows: [button(t("Encryption, and where the data is"), t("Move or encrypt…"), "data", t("Protects hosts, user names and notes if somebody gets the files."))] },
      { name: t("When you leave the computer"), rows: [button(t("Lock GeekTerm with a password"), t("Lock…"), "lock-setup", t("Hides all windows until the password is typed. Terminals stay connected."))] },
      { name: t("Passwords and keys"), rows: [
        num("lockMinutes", t("Lock password managers after (minutes)"), 1, 1440, t("Counted from the last use. The passwords are then forgotten.")),
        button(t("Logins used by several sessions"), t("Credential profiles…"), "credentials"), button(t("Your own SSH keys"), t("SSH keys…"), "keys"), button(t("Servers you trust"), t("Host keys…"), "hostkeys"), button(t("Proxies used by several sessions"), t("Proxies…"), "proxies") ] } ] },
    { name: t("Logs"), groups: [
      { name: t("For all sessions"), rows: [
        every("logEnabled", t("Log every session to a file"), t("The log holds what is shown in the terminal, not passwords that are typed blind. A folder or a session can choose otherwise.")),
        text("logName", t("File name"), "{name}_{date}_{time}"), every("logDaily", t("New file each day")), every("logAppend", t("Continue in the file if it exists")), text("logLine", t("Before each line"), "[{time}] ") ] },
      { name: t("Folder"), rows: [{ label: t("Log folder"), hint: p.logDir || info?.logDir, keys: ["logDir"], plain: true, el: <span className="two"><button type="button" onClick={() => api.pickLogDir().then((d) => { if (d) up({ logDir: d }); }, (e) => setErr(message(e)))}>{t("Choose…")}</button>{p.logDir && <button type="button" onClick={() => up({ logDir: "" })}>{t("Standard")}</button>}</span> }] } ] },
    { name: t("About"), groups: [
      { name: "GeekTerm", rows: [
        { label: t("Version"), keys: [], plain: true, el: <span className="mono">{info && `${info.version} · ${info.os}/${info.arch}`}</span> },
        { label: t("Data folder"), hint: info?.dataDir, keys: [], plain: true, el: <button type="button" onClick={() => void go("data")}>{t("Move or encrypt…")}</button> },
        button(t("A copy of sessions, profiles and settings"), t("Back up database…"), "backup") ] },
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
        <nav aria-label={t("Categories")}>{pages.map((x, i) => <button type="button" key={x.name} aria-current={!search && i === at ? "page" : undefined} onClick={() => { setQ(""); setAt(i); }}>{x.name}</button>)}</nav></div>
      <div className="prefs" key={search ? "found" : at}>
        {err && <p className="error" role="alert">{terr(err)}</p>}
        {shown.map((g, i) => <section key={g.name} aria-labelledby={`${id}${i}`}><h3 id={`${id}${i}`}>{g.name}</h3><div className="group">{g.rows.map((r) => {
          const C = r.plain ? "div" : "label";
          return <C className={`opt${r.tall ? " tall" : ""}`} key={r.label}><span>{r.label}{r.hint && <small>{r.hint}</small>}</span>{r.el}</C>;
        })}</div></section>)}
        {!shown.length && <p className="note" role="status">{t("Nothing found")}</p>}
      </div>
    </Modal>
  );
}
