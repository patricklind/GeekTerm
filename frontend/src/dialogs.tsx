import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { api, message, type Effective, type Equipment, type Folder, type Item, type AgentKey, type LoginStep, type OPEntry, type OPField, type Profile, type Proxy, type Serial, type Session, type Settings, type Template, type Uses } from "./api";
import { KeyList } from "./desk";
import { allSchemes, schemeName } from "./schemes";
import { terr, t } from "./i18n";
import { AddressInput, isSaved, LoginRow, proxyName, proxyRef } from "./proxies";
import { credentialUsernameHint, folderPaths, foldersFor, holdsPassword, parseQuick, quickHits, readForward, writeForward, type Forward, showHidden, splitAddress, splitTarget, type Quick, keyText } from "./logic";
import type { Question } from "./term";
import { CopyButton, Icon, Modal, Row, Several, Pages } from "./ui";
import { terminalPreferenceKeys } from "./sessionSettings";
import { typedSecrets } from "./typed";

// ---- inheritable settings ----
type Setter = (p: Partial<Settings>) => void;

function useInherited(folderId: string, fail: (e: unknown) => void) {
  const [e, set] = useState<Effective | null>(null);
  useEffect(() => { let live = true; api.inherited(folderId).then((x) => live && set(x), fail); return () => { live = false; }; }, [folderId]);
  return e;
}
function useProfiles(fail: (e: unknown) => void) {
  const [p, set] = useState<Profile[]>([]);
  useEffect(() => { api.profiles().then(set, fail); }, []);
  return [p, set] as const;
}

// Several sessions can have different folders, so there is no one value to show.
const MIXED = { origin: {} } as Effective;
function inheritedText(e: Effective | null, key: keyof Settings, shown?: string) {
  if (!e) return "";
  if (e === MIXED) return t("As the folder");
  const v = shown ?? String(e[key as keyof Effective] ?? "");
  const o = e.origin[key];
  return o && o !== "default" ? t("Inherited: {v} (from {o})", { v: v || t("none"), o: o === "settings" ? t("Settings") : o }) : t("Normally: {v}", { v: v || t("none") });
}
const num = (v: string) => (v.trim() === "" ? undefined : Number(v));

const AGENT = "agent:";
/** What a person calls a chosen key. */
const keyName = (key: string) => (key.startsWith(AGENT) ? `${key.startsWith("agent:1password:") ? "1Password" : t("SSH agent")}: ${key.slice(key.indexOf("SHA256:"))}` : key);

/** The one key that this session or folder offers. */
function KeyRow({ s, set, inh }: { s: Settings; set: Setter; inh: Effective | null }) {
  const [own, setOwn] = useState(""), [keys, setKeys] = useState<AgentKey[] | null>(null), [err, setErr] = useState("");
  const none = s.key === "?", value = none ? "" : s.key ?? "", of = (v?: string) => (v === undefined ? "$inherit" : v === "" ? "" : v.startsWith("agent:1password:") ? "1password" : v.startsWith(AGENT) ? "system" : "file");
  const at = own || of(s.key), agent = at === "system" || at === "1password" ? at : null;
  // A profile that is chosen here counts instead of a key further out.
  const withProfile = inh === MIXED || !!(s.credentialId ?? inh?.credentialId), profile = withProfile ? t("As the credential profile") : t("Automatic: the keys on this computer"), outer = inh && s.credentialId !== undefined && s.key === undefined ? { ...inh, key: "", origin: {} } : inh;
  const latest = useRef(0);
  const load = (a: "system" | "1password") => { const n = ++latest.current; setKeys(null); setErr(""); api.agentKeys(a).then((l) => { if (n === latest.current) setKeys(l); }, (e) => { if (n === latest.current) setErr(message(e)); }); };
  const pick = (v: string) => {
    setOwn(v === "file" || v === "system" || v === "1password" ? v : ""); setErr("");
    set({ key: v === "$inherit" ? undefined : v && "?" });
    if (v === "system" || v === "1password") load(v);
  };
  const chosen = keys?.find((k) => k.key === s.key);
  return <Row k="key" label={t("SSH key")} hint={at === "file" ? t("Only this key is offered. The passphrase is asked for when you connect.") : agent ? t("Only this key is offered, and it stays in the agent.") : undefined}>
    <select value={at} onChange={(e) => pick(e.target.value)}><option value="$inherit">{!withProfile && outer && !outer.key ? profile : inheritedText(outer, "key", outer?.key ? keyName(outer.key) : profile)}</option><option value="">{withProfile ? profile : t("Automatic, also when the folder has a key")}</option><option value="file">{t("Key file")}</option><option value="system">{t("A key in the SSH agent")}</option><option value="1password">{t("A key in 1Password")}</option></select>
    {at === "file" && <div className="split wideleft"><input required aria-label={t("Private key file")} value={value} placeholder="~/.ssh/id_ed25519" onChange={(e) => { setOwn("file"); set({ key: e.target.value || "?" }); }} spellCheck={false} autoCapitalize="off" /><button type="button" onClick={() => api.pickKeyFile().then((f) => { setErr(""); if (f) set({ key: f }); }, (e) => setErr(message(e)))}>{t("Choose…")}</button></div>}
    {agent && (keys ? <select required aria-label={`${t("SSH key")}: ${t("Select…")}`} value={value} onChange={(e) => { setOwn(agent); set({ key: e.target.value || "?" }); }}><option value="">{keys.length ? t("Select…") : t("The agent has no keys")}</option>{value && !chosen && <option value={value}>{keyName(value)}</option>}{keys.map((k) => <option key={k.key} value={k.key}>{[k.comment, k.type.replace(/^ssh-/, ""), k.fingerprint].filter(Boolean).join(" · ")}</option>)}</select>
      : err ? <small className="error" role="alert">{err} <button type="button" onClick={() => load(agent)}>{t("Try again")}</button></small> : value ? <div className="split wideleft"><small className="mono">{keyName(value)}</small><button type="button" onClick={() => load(agent)}>{t("Change")}</button></div> : <small role="status">{t("Loading…")}</small>)}
    {err && !agent && <small className="error" role="alert">{err}</small>}
  </Row>;
}

function BasicSettings({ s, set, inh, profiles, jumpName, login = true, onNew, fold }: { login?: boolean; /** Puts what few need out of the way. What it holds is what was set when the window opened. */ fold?: Settings; onNew?: () => void; s: Settings; set: Setter; inh: Effective | null; profiles: Profile[]; jumpName: string }) {
  const [jump, setJump] = useState("");
  const [hits, setHits] = useState<{ id: string; name: string; host: string }[]>([]);
  const [label, setLabel] = useState(jumpName);
  useEffect(() => setLabel(jumpName), [jumpName]);
  useEffect(() => { if (jump) api.search(jump).then((r) => setHits(r.filter((x) => x.protocol === "ssh").slice(0, 8)), () => {}); else setHits([]); }, [jump]);
  const prof = profiles.find((p) => p.id === inh?.credentialId)?.name;
  const credential = profiles.find((p) => p.id === (s.credentialId ?? inh?.credentialId));
  const source = credentialUsernameHint(credential);
  const username = source?.kind === "value" ? source.value : source ? t("From {profile}", { profile: source.name }) : inheritedText(inh, "username", inh?.username || t("ask when connecting"));
  const key = login && <KeyRow s={s} set={set} inh={inh} />;
  const via = <Row k="jumpHostId" label={t("Jump host")} hint={t("Another saved session that GeekTerm connects to first, when the equipment cannot be reached directly.")}>
      <select value={s.jumpHostId === undefined ? "$inherit" : s.jumpHostId === "" ? "" : "$set"} onChange={(e) => { const v = e.target.value; setJump(""); if (v === "$inherit") set({ jumpHostId: undefined }); else if (v === "") set({ jumpHostId: "" }); else setLabel(""), set({ jumpHostId: "?" }); }}>
        <option value="$inherit">{inheritedText(inh, "jumpHostId", inh?.jumpHostId ? "…" : "")}</option><option value="">{t("None")}</option><option value="$set">{label || t("Select…")}</option>
      </select>
      {s.jumpHostId === "?" && <>
        <input value={jump} placeholder={t("Search sessions")} aria-label={t("Search sessions")} onChange={(e) => setJump(e.target.value)} spellCheck={false} />
        {hits.length > 0 && <div className="pick">{hits.map((h) => <button type="button" key={h.id} onClick={() => { setLabel(h.name); setJump(""); set({ jumpHostId: h.id }); }}>{h.name} <em>{h.host}</em></button>)}</div>}
      </>}
    </Row>;
  return <>
    {login && <><Row k="username" label={t("User name")} hint={onNew && !(s.credentialId ?? inh?.credentialId) ? t("You are asked for the password when you connect, unless you save it below.") : undefined}><input value={s.username ?? ""} placeholder={username} onChange={(e) => set({ username: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row>
    <Row k="credentialId" label={t("Credential profile")}>
      <select value={s.credentialId ?? "$inherit"} onChange={(e) => set({ credentialId: e.target.value === "$inherit" ? undefined : e.target.value })}>
        <option value="$inherit">{inheritedText(inh, "credentialId", prof ?? "")}</option><option value="">{t("None")}</option>
        {profiles.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
      </select>
      {onNew && <button type="button" onClick={onNew}>{t("Save a password…")}</button>}
    </Row>
    </>}
    {fold ? <Fold name={login ? t("SSH key and jump host") : t("Jump host")} s={fold} keys={["key", "jumpHostId"]}>{key}{via}</Fold> : <>{key}{via}</>}
  </>;
}

function Tri({ label, hint, k, s, set, inh }: { label: string; k: "production" | "logEnabled" | "agentForwarding" | "logAppend" | "logDaily" | "noPager" | "screenReader" | "cursorBlink" | "boldBright" | "activity" | "typeScrolls" | "keepErased" | "middlePaste" | "confirmPaste" | "copySelect" | "forceSelect" | "reconnect" | "optionMeta"; hint?: string; s: Settings; set: Setter; inh: Effective | null }) {
  const v = s[k];
  return <Row k={k} label={label} hint={hint}><select value={v === undefined ? "" : String(v)} onChange={(e) => set({ [k]: e.target.value === "" ? undefined : e.target.value === "true" })}>
    <option value="">{inheritedText(inh, k, inh?.[k] ? t("On") : t("Off"))}</option><option value="true">{t("On")}</option><option value="false">{t("Off")}</option></select></Row>;
}

const ProductionRow = (p: { s: Settings; set: Setter; inh: Effective | null }) => <Tri k="production" label={t("Production equipment")} hint={t("Gets a red frame, and a warning when the prompt shows the name of another device.")} {...p} />;
/** Names that were accepted once, so that it can be undone. */
function KnownNames({ names, set }: { names: string[]; set: Setter }) {
  const id = useId();
  // Not a Row, whose label would press the first button.
  return <div className="field" role="group" aria-labelledby={id} aria-describedby={`${id}h`}><span id={id}>{t("Known names in the prompt")}</span><div><div className="names">{names.map((n) => <button type="button" key={n} title={t("Forget {name}", { name: n })} aria-label={t("Forget {name}", { name: n })} onClick={() => set({ promptNames: names.filter((x) => x !== n) })}><span className="mono">{n}</span><Icon name="close" /></button>)}</div><small id={`${id}h`}>{t("No warning comes for these.")}</small></div></div>;
}

function AdvancedSettings({ s, set, inh, port, ssh = true, agent = ssh }: { ssh?: boolean; agent?: boolean; s: Settings; set: Setter; inh: Effective | null; port?: boolean }) {
  return <>
    {port && <Row k="port" label={t("Port")}><input type="number" min={1} max={65535} value={s.port ?? ""} placeholder={inheritedText(inh, "port")} onChange={(e) => set({ port: num(e.target.value) })} /></Row>}
    {ssh && <Row k="keepaliveSec" label={t("Keepalive (seconds)")}><input type="number" min={0} max={3600} value={s.keepaliveSec ?? ""} placeholder={inheritedText(inh, "keepaliveSec")} onChange={(e) => set({ keepaliveSec: num(e.target.value) })} /></Row>}
    <Row k="connectTimeoutSec" label={t("Connect timeout (seconds)")}><input type="number" min={1} max={600} value={s.connectTimeoutSec ?? ""} placeholder={inheritedText(inh, "connectTimeoutSec")} onChange={(e) => set({ connectTimeoutSec: num(e.target.value) })} /></Row>
    <Row k="termType" label={t("Terminal type")}><input list="termtypes" value={s.termType ?? ""} placeholder={inheritedText(inh, "termType")} onChange={(e) => set({ termType: e.target.value || undefined })} spellCheck={false} />
      <datalist id="termtypes">{["xterm-256color", "xterm", "vt100", "vt220", "linux"].map((x) => <option key={x} value={x} />)}</datalist></Row>
    {agent && <Tri label={t("Forward SSH agent")} k="agentForwarding" s={s} set={set} inh={inh} />}
  </>;
}

/** What Settings says about terminals, for one folder or session. */
function TerminalSettings({ s, set, inh }: { s: Settings; set: Setter; inh: Effective | null }) {
  const mac = navigator.platform.startsWith("Mac"), of = { s, set, inh };
  const number = (k: "fontSize" | "scrollback" | "letterSpacing" | "lineHeight" | "scrollSpeed" | "fastScroll" | "retries", label: string, min: number, max: number, hint?: string, step = 1) =>
    <Row k={k} label={label} hint={hint}><input type="number" min={min} max={max} step={step} value={s[k] ?? ""} placeholder={inheritedText(inh, k)} onChange={(e) => set({ [k]: num(e.target.value) })} /></Row>;
  const pick = (k: "cursorStyle" | "bell" | "rightClick" | "contrast" | "linkClick", label: string, all: [string | number | boolean, string][], hint?: string) => {
    const own = s[k], shown = (v: unknown) => all.find(([x]) => x === v)?.[1] ?? String(v ?? "");
    return <Row k={k} label={label} hint={hint}><select value={own === undefined ? "$inherit" : String(own)} onChange={(e) => set({ [k]: all.find(([x]) => String(x) === e.target.value)?.[0] ?? (e.target.value === "$inherit" ? undefined : own) })}>
      <option value="$inherit">{inheritedText(inh, k, shown(inh?.[k]))}</option>{own !== undefined && !all.some(([x]) => x === own) && <option value={String(own)}>{String(own)}</option>}{all.map(([x, name]) => <option key={String(x)} value={String(x)}>{name}</option>)}</select></Row>;
  };
  return <>
    <Row k="fontFamily" label={t("Terminal font")} hint={s.fontFamily ? t("Must be installed on this computer.") : undefined}><input value={s.fontFamily ?? ""} placeholder={inheritedText(inh, "fontFamily", inh?.fontFamily || t("Standard"))} maxLength={64} onChange={(e) => set({ fontFamily: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row>
    {number("fontSize", t("Font size"), 6, 72)}{number("lineHeight", t("Line height"), 1, 2, undefined, 0.05)}{number("letterSpacing", t("Space between letters"), 0, 10)}
    {pick("cursorStyle", t("Cursor"), [["block", t("Block")], ["bar", t("Bar")], ["underline", t("Underline")]])}<Tri k="cursorBlink" label={t("Blinking cursor")} {...of} />
    <Tri k="boldBright" label={t("Bold text in bright colours")} {...of} />
    {pick("contrast", t("Contrast"), [[1, t("As the program chose")], [3, t("Normal")], [4.5, t("High")], [7, t("Highest")]], t("Makes text that is hard to read darker or lighter."))}
    <Tri k="screenReader" label={t("Support screen readers")} {...of} />
    <hr />
    {number("scrollback", t("Scrollback lines"), 0, 1_000_000, t("For each terminal. A high number uses much memory with many terminals."))}
    <Tri k="typeScrolls" label={t("Go to the bottom when typing")} {...of} /><Tri k="keepErased" label={t("Keep the text when a program clears the screen")} hint={t("It is moved up into the scrollback.")} {...of} />
    {number("scrollSpeed", t("Scroll speed"), 1, 10)}{number("fastScroll", t("Scroll speed with {key} held down", { key: mac ? "Option" : "Alt" }), 1, 50)}
    <hr />
    <Tri k="copySelect" label={t("Copy when text is selected")} {...of} /><Tri k="confirmPaste" label={t("Ask before pasting several lines")} {...of} />
    {pick("rightClick", t("Right mouse button"), [["menu", t("Shows a menu")], ["paste", t("Pastes")]])}<Tri k="middlePaste" label={t("Paste with the middle mouse button")} {...of} />
    <Row k="separators" label={t("Characters that end a word")} hint={t("For a double click.")}><input className="mono" maxLength={64} value={s.separators ?? ""} placeholder={inheritedText(inh, "separators")} onChange={(e) => set({ separators: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row>
    {pick("linkClick", t("Open links with"), [[false, mac ? t("Cmd and a click") : t("Ctrl and a click")], [true, t("A click")]], t("The address is always shown first."))}
    {mac && <><Tri k="forceSelect" label={t("Select text with Option held down")} hint={t("Also in programs that use the mouse themselves.")} {...of} /><Tri k="optionMeta" label={t("Option key as Meta")} hint={t("Sends Esc before the letter, as Emacs and shells expect. Characters such as @ and { can then not be typed with Option.")} {...of} /></>}
    <hr />
    {pick("bell", t("Bell"), [["off", t("Ignore")], ["mark", t("Mark the tab")], ["sound", t("Mark the tab and play a sound")]])}<Tri k="activity" label={t("Mark tabs with new output")} {...of} />
    <Tri k="reconnect" label={t("Reconnect by itself")} hint={t("Never after a refused login.")} {...of} />{number("retries", t("Number of attempts"), 1, 1000)}
  </>;
}

/** A text that can be inherited, left out or written. */
function Own({ label, hint, k, placeholder, first = "", s, set, inh }: { first?: string; label: string; hint?: string; placeholder?: string; k: "logLine" | "logHeader" | "logFooter" | "pastePrompt"; s: Settings; set: Setter; inh: Effective | null }) {
  const v = s[k], [own, setOwn] = useState(!!v);
  return <Row k={k} label={label} hint={hint}>
    <select value={v ? "$set" : v === undefined ? "$inherit" : own ? "$set" : ""} onChange={(e) => { setOwn(e.target.value === "$set"); set({ [k]: e.target.value === "$inherit" ? undefined : e.target.value === "$set" ? first : "" }); }}>
      <option value="$inherit">{inheritedText(inh, k)}</option><option value="">{t("None")}</option><option value="$set">{t("Own text")}</option></select>
    {(v || (own && v !== undefined)) && <input className="mono" aria-label={label} maxLength={256} value={v} placeholder={placeholder} onChange={(e) => { setOwn(true); set({ [k]: e.target.value }); }} spellCheck={false} autoCapitalize="off" />}
  </Row>;
}

function LogSettings({ s, set, inh }: { s: Settings; set: Setter; inh: Effective | null }) {
  return <>
    <Tri label={t("Log session to file")} k="logEnabled" s={s} set={set} inh={inh} />
    <Row k="logName" label={t("Log file name")} hint={t("Below the log folder; / makes a folder. {names} are filled in: {list}", { names: "{name}", list: "{name} {host} {date} {time} {year} {month} {day} {hour} {minute} {second}" })}><input className="mono" maxLength={256} value={s.logName ?? ""} placeholder={inheritedText(inh, "logName")} onChange={(e) => set({ logName: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row>
    <Tri label={t("Continue in an existing file")} k="logAppend" s={s} set={set} inh={inh} />
    <Tri label={t("New file every day")} k="logDaily" s={s} set={set} inh={inh} />
    <Own label={t("Before each line")} k="logLine" placeholder="{date} {time} " s={s} set={set} inh={inh} />
    <Own label={t("When the log starts")} k="logHeader" placeholder="=== {name} {date} {time}" s={s} set={set} inh={inh} />
    <Own label={t("When the log ends")} k="logFooter" placeholder="=== {date} {time}" s={s} set={set} inh={inh} />
  </>;
}

/** The kinds of equipment that GeekTerm knows, and what suits each. */
function useEquipment() {
  const [kinds, setKinds] = useState<Equipment[]>([]);
  useEffect(() => { api.equipment().then(setKinds, () => {}); }, []);
  return kinds;
}

/** The names are the same in all languages, apart from where they are used. */
const CHARSETS: [string, [string, string][]][] = [
  ["Western Europe", [["iso-8859-1", "ISO 8859-1 (Latin 1)"], ["iso-8859-15", "ISO 8859-15 (Latin 9, €)"], ["windows-1252", "Windows-1252"], ["cp437", "CP437 (IBM PC)"], ["cp850", "CP850 (DOS)"], ["cp865", "CP865 (DOS, Nordic)"]]],
  ["Central Europe", [["iso-8859-2", "ISO 8859-2 (Latin 2)"], ["windows-1250", "Windows-1250"], ["cp852", "CP852 (DOS)"]]],
  ["Cyrillic", [["koi8-r", "KOI8-R"], ["koi8-u", "KOI8-U"], ["windows-1251", "Windows-1251"], ["cp866", "CP866 (DOS)"], ["iso-8859-5", "ISO 8859-5"]]],
  ["Greek and Turkish", [["iso-8859-7", "ISO 8859-7"], ["windows-1253", "Windows-1253"], ["iso-8859-9", "ISO 8859-9"], ["windows-1254", "Windows-1254"]]],
  ["East Asia", [["gb18030", "GB18030 / GBK"], ["big5", "Big5"], ["shift-jis", "Shift JIS"], ["euc-jp", "EUC-JP"], ["euc-kr", "EUC-KR"]]],
];
export const charsetName = (id?: string) => CHARSETS.flatMap(([, l]) => l).find(([x]) => x === id)?.[1] ?? (id || "UTF-8");

/** What the equipment is, for saving its configuration and for what suits it. */
function DeviceSettings({ s, set, inh }: { s: Settings; set: Setter; inh: Effective | null }) {
  const kinds = useEquipment(), kind = kinds.find((k) => k.id === (s.deviceKind ?? inh?.deviceKind));
  const name = (id?: string) => kinds.find((k) => k.id === id)?.name ?? id;
  return <>
    <Row k="deviceKind" label={t("Kind of equipment")} hint={kind ? t("Gives commands for {name} in the command line and the command palette, and its own colours if highlighting is on. Decides also how the configuration is read.", { name: kind.name }) : t("Choose it to get commands and colours that suit it. To read the configuration, GeekTerm otherwise finds out by asking for the version.")}>
      <select value={s.deviceKind ?? "$inherit"} onChange={(e) => set({ deviceKind: e.target.value === "$inherit" ? undefined : e.target.value })}>
        <option value="$inherit">{inheritedText(inh, "deviceKind", inh?.deviceKind ? name(inh.deviceKind) : t("Find out"))}</option><option value="">{t("Find out")}</option>{s.deviceKind && !name(s.deviceKind) && <option value={s.deviceKind}>{s.deviceKind}</option>}{kinds.map((k) => <option key={k.id} value={k.id}>{k.name}</option>)}</select></Row>
    <Tri k="noPager" label={t("Long output without pauses")} hint={kind && !kind.pager ? t("{name} has no command that does this for one login only.", { name: kind.name }) : kind ? t("Sends {command} when the first prompt comes. It only counts for that login.", { command: kind.pager }) : t("Needs the kind of equipment to be chosen.")} s={s} set={set} inh={inh} />
    <Row k="charset" label={t("Character set")} hint={t("Choose another if letters such as æ, ø and å, or lines and frames, are shown wrong. Used from the next time it connects.")}><select value={s.charset ?? "$inherit"} onChange={(e) => set({ charset: e.target.value === "$inherit" ? undefined : e.target.value })}>
      <option value="$inherit">{inheritedText(inh, "charset", charsetName(inh?.charset))}</option><option value="">UTF-8</option>{CHARSETS.map(([g, l]) => <optgroup key={g} label={t(g)}>{l.map(([id, n]) => <option key={id} value={id}>{n}</option>)}</optgroup>)}</select></Row>
    <Row k="configCommand" label={t("Command that shows the configuration")} hint={t("Only if the usual one does not fit. It is sent as it is written.")}><input className="mono" maxLength={256} value={s.configCommand ?? ""} placeholder={inh?.configCommand || "show running-config"} onChange={(e) => set({ configCommand: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row>
  </>;
}

function LookSettings({ s, set, inh }: { s: Settings; set: Setter; inh: Effective | null }) {
  const name = (id?: string) => { const x = id && allSchemes().find((y) => y.id === id); return x ? schemeName(x) : t("As in Settings"); };
  const group = (dark: boolean) => allSchemes().filter((x) => x.id && x.dark === dark).map((x) => <option key={x.id} value={x.id}>{schemeName(x)}</option>);
  return <><Row k="scheme" label={t("Colours")} hint={t("Makes it easy to see which equipment you are on. Used from the next time it connects.")}><select value={s.scheme ?? "$inherit"} onChange={(e) => set({ scheme: e.target.value === "$inherit" ? undefined : e.target.value })}>
    <option value="$inherit">{inheritedText(inh, "scheme", name(inh?.scheme))}</option><option value="">{t("As in Settings")}</option><optgroup label={t("Dark")}>{group(true)}</optgroup><optgroup label={t("Light")}>{group(false)}</optgroup></select></Row>
    <Row k="columns" label={t("Columns")} hint={t("A fixed width, such as 80 or 132, for equipment that needs it. 0 follows the window. Used from the next time it connects.")}><input type="number" min={0} max={500} value={s.columns ?? ""} placeholder={inh?.columns ? inheritedText(inh, "columns") : t("As the window")} onChange={(e) => set({ columns: num(e.target.value) })} /></Row></>;
}

function InputSettings({ s, set, inh, idle = true }: { idle?: boolean; s: Settings; set: Setter; inh: Effective | null }) {
  const kind = useEquipment().find((k) => k.id === (s.deviceKind ?? inh?.deviceKind));
  return <>
    <Row k="lineDelayMs" label={t("Pause after each pasted line (ms)")}><input type="number" min={0} max={60000} value={s.lineDelayMs ?? ""} placeholder={inheritedText(inh, "lineDelayMs")} onChange={(e) => set({ lineDelayMs: num(e.target.value) })} /></Row>
    <Row k="charDelayMs" label={t("Pause after each pasted character (ms)")}><input type="number" min={0} max={1000} value={s.charDelayMs ?? ""} placeholder={inheritedText(inh, "charDelayMs")} onChange={(e) => set({ charDelayMs: num(e.target.value) })} /></Row>
    <Own label={t("Wait for the prompt between pasted lines")} hint={t("The characters a prompt can end with, such as #>. If none comes in 30 seconds, the rest is dropped. Esc stops a slow paste.")} k="pastePrompt" placeholder="#>" first={kind?.prompt} s={s} set={set} inh={inh} />
    {idle && <><Row k="antiIdleSec" label={t("Anti-idle (seconds)")} hint={t("Sends the text when nothing has been typed for this long. 0 is off. Not while a line is half written or a password is asked for.")}><input type="number" min={0} max={86400} value={s.antiIdleSec ?? ""} placeholder={inheritedText(inh, "antiIdleSec")} onChange={(e) => set({ antiIdleSec: num(e.target.value) })} /></Row>
    <Row k="antiIdleText" label={t("Anti-idle text")} hint={String.raw`\r = Enter, \e = Esc, \x00 = NUL`}><input className="mono" maxLength={256} value={s.antiIdleText ?? ""} placeholder={inheritedText(inh, "antiIdleText")} onChange={(e) => set({ antiIdleText: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row></>}
  </>;
}

function ProxySettings({ s, set, inh, profiles, note }: { note?: string; s: Settings; set: Setter; inh: Effective | null; profiles: Profile[] }) {
  const [saved, setSaved] = useState<Proxy[]>([]);
  useEffect(() => { api.proxies().then(setSaved, () => {}); }, []);
  const known = isSaved(s.proxy), mode = s.proxy === undefined ? "$inherit" : s.proxy === "" || known ? s.proxy : "$set";
  return <>
    <Row k="proxy" label={t("Proxy")} hint={mode !== "$inherit" && mode !== "" ? note : undefined}>
      <select value={mode} onChange={(e) => { const v = e.target.value; set({ proxy: v === "$inherit" ? undefined : v === "$set" ? "socks5://" : v, proxyCredentialId: undefined }); }}>
        <option value="$inherit">{inheritedText(inh, "proxy", inh?.proxy ? proxyName(inh.proxy, saved) : "")}</option><option value="">{t("None")}</option>
        {known && !saved.some((p) => proxyRef(p.id) === s.proxy) && <option value={s.proxy}>{proxyName(s.proxy!, saved)}</option>}
        {saved.map((p) => <option key={p.id} value={proxyRef(p.id)}>{p.name} ({p.address})</option>)}<option value="$set">{t("Another address…")}</option>
      </select>
      {mode === "$set" && <AddressInput value={s.proxy!} set={(v) => set({ proxy: v || "socks5://" })} />}
    </Row>
    {mode === "$set" && <LoginRow address={s.proxy!} value={s.proxyCredentialId ?? ""} set={(v) => set({ proxyCredentialId: v || undefined })} profiles={profiles} />}
  </>;
}

const BAUDS = [300, 1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600];
function SerialSettings({ x, up, set }: { x: Session; up: (p: Partial<Session>) => void; set: Setter }) {
  const [ports, setPorts] = useState<string[] | null>(null), [err, setErr] = useState("");
  const look = () => api.serialPorts().then((p) => { setErr(""); setPorts(p); }, (e) => setErr(message(e)));
  useEffect(() => { void look(); }, []);
  const v = x.settings.serial ?? {}, line = (p: Partial<Serial>) => set({ serial: { ...v, ...p } });
  return <>
    <div className="field"><span>{t("Serial port")}</span><div>
      <div className="split wideleft"><input data-first="" required aria-label={t("Serial port")} list="serialports" value={x.host} placeholder={ports?.[0] ?? "COM3, /dev/cu.usbserial-1"} onChange={(e) => up({ host: e.target.value })} spellCheck={false} autoCapitalize="off" /><button type="button" onClick={look}>{t("Search again")}</button></div>
      <datalist id="serialports">{ports?.map((p) => <option key={p} value={p} />)}</datalist>
      {err ? <small className="error" role="alert">{err}</small> : <small role="status">{!ports ? "" : ports.length ? t("Found: {v}", { v: ports.join(", ") }) : t("No serial ports found")}</small>}
    </div></div>
    <Row label={t("Speed (baud)")}><input type="number" min={50} max={4000000} list="bauds" value={v.baud ?? ""} placeholder="9600" onChange={(e) => line({ baud: num(e.target.value) })} /><datalist id="bauds">{BAUDS.map((b) => <option key={b} value={b} />)}</datalist></Row>
    <Row label={t("Data bits")}><select value={v.dataBits ?? 8} onChange={(e) => line({ dataBits: Number(e.target.value) })}>{[8, 7, 6, 5].map((n) => <option key={n}>{n}</option>)}</select></Row>
    <Row label={t("Parity")}><select value={v.parity || "none"} onChange={(e) => line({ parity: e.target.value })}>{["none", "odd", "even", "mark", "space"].map((p) => <option key={p} value={p}>{t(PARITY[p])}</option>)}</select></Row>
    <Row label={t("Stop bits")}><select value={v.stopBits || "1"} onChange={(e) => line({ stopBits: e.target.value })}>{["1", "1.5", "2"].map((n) => <option key={n}>{n}</option>)}</select></Row>
    <Row label={t("Flow control")} hint={v.flow === "hardware" ? t("Needs a cable with RTS and CTS connected. Without them nothing can be sent.") : v.flow === "software" ? t("Ctrl+S and Ctrl+Q then stop and start the output. It is off while a file is transferred.") : undefined}><select value={v.flow || "none"} onChange={(e) => line({ flow: e.target.value === "none" ? undefined : e.target.value })}><option value="none">{t("None")}</option><option value="hardware">RTS/CTS</option><option value="software">XON/XOFF</option></select></Row>
  </>;
}
const PARITY: Record<string, string> = { none: "No parity", odd: "Odd", even: "Even", mark: "Mark", space: "Space" };

const LOGIN: LoginStep[] = [{ wait: "username:", send: "username" }, { wait: "password:", send: "password" }];
function LoginSteps({ s, set, inh, profiles }: { s: Settings; set: Setter; inh: Effective | null; profiles: Profile[] }) {
  const steps = s.loginSteps ?? [], put = (l: LoginStep[]) => set({ loginSteps: l.length ? l : undefined });
  const up = (i: number, p: Partial<LoginStep>) => put(steps.map((x, k) => (k === i ? { ...x, ...p } : x)));
  const swap = (i: number) => put(steps.map((x, k) => (k === i ? steps[i - 1] : k === i - 1 ? steps[i] : x)));
  const own = profiles.find((p) => p.id === (s.credentialId ?? inh?.credentialId))?.name;
  return <>
    <p className="note">{t("After connecting, GeekTerm waits for each text and answers it. It stops if a text does not come in 30 seconds, or when you type.")}</p>
    <ol className="steps">{steps.map((x, i) => (
      <li key={i}>
        <label>{t("Wait for")}<input value={x.wait} maxLength={256} required={x.send !== "text"} placeholder={t("nothing")} onChange={(e) => up(i, { wait: e.target.value })} spellCheck={false} autoCapitalize="off" /></label>
        <label>{t("Send")}<select value={x.send} onChange={(e) => up(i, { send: e.target.value as LoginStep["send"], text: undefined, credentialId: undefined })}><option value="text">{t("Text")}</option><option value="username">{t("User name")}</option><option value="password">{t("Password")}</option><option value="otp">{t("One-time code")}</option></select></label>
        {x.send === "text"
          ? <label>{t("Text")}<input className="mono" value={x.text ?? ""} maxLength={1024} placeholder="enable\r" onChange={(e) => up(i, { text: e.target.value })} spellCheck={false} autoCapitalize="off" /></label>
          : <label>{t("From")}<select value={x.credentialId ?? ""} onChange={(e) => up(i, { credentialId: e.target.value || undefined })}><option value="">{own ? t("This session's login ({name})", { name: own }) : t("Ask when connecting")}</option>{profiles.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>}
        <span><button type="button" disabled={!i} title={t("Move up")} aria-label={`${t("Move up")}: ${i + 1}`} onClick={() => swap(i)}><Icon name="up" /></button><button type="button" title={t("Remove")} aria-label={`${t("Remove")}: ${i + 1}`} onClick={() => put(steps.filter((_, k) => k !== i))}><Icon name="close" /></button></span>
      </li>))}</ol>
    <p><button type="button" disabled={steps.length >= 20} onClick={() => put([...steps, { wait: "", send: "text", text: "" }])}>{t("Add a step")}</button> {!steps.length && <button type="button" onClick={() => put(LOGIN)}>{t("Add user name and password")}</button>}</p>
    <p className="note">{t("Text is stored as it is, so never write a password in it. Names and passwords come from a credential profile when they are asked for, and Enter follows them.")} {String.raw`\r = Enter`}</p>
  </>;
}

function useJumpName(id?: string) {
  const [n, set] = useState("");
  useEffect(() => { if (id && id !== "?") api.session(id).then((s) => set(s.name), () => set("?")); else set(""); }, [id]);
  return n;
}
/** Port forwards in fields. What the fields cannot show is kept as it is written. */
function Forwards({ list, set }: { list: string[]; set: (l: string[] | undefined) => void }) {
  const [hand, setHand] = useState(() => new Set(list.flatMap((x, i) => (readForward(x) ? [] : [i])))); // these are written by hand
  const put = (l: string[]) => set(l.length ? l : undefined), at = (i: number, x: string) => put(list.map((y, k) => (k === i ? x : y)));
  const drop = (i: number) => { setHand(new Set([...hand].filter((k) => k !== i).map((k) => (k > i ? k - 1 : k)))); put(list.filter((_, k) => k !== i)); };
  const kind = (i: number, k: string, f: Forward | null) => {
    const n = new Set(hand);
    if (k === "") n.add(i); else { n.delete(i); at(i, writeForward({ port: "", host: "localhost", to: "", ...f, kind: k as Forward["kind"], ...(k !== "D" && !f?.host && { host: "localhost" }) })); }
    setHand(n);
  };
  const port = (label: string, value: string, change: (v: string) => void) => <label>{label}<input required inputMode="numeric" pattern="0*[1-9][0-9]{0,4}" title={t("A number from 1 to 65535")} value={value} onChange={(e) => change(e.target.value.replace(/\D/g, ""))} /></label>;
  return <div className="field" role="group" aria-label={t("Port forwards")}><span>{t("Port forwards")}</span><div>
    <small>{t("Lets a program reach something through the server, such as a web page that only the server can see.")}</small>
    {list.length > 0 && <ol className="steps">{list.map((x, i) => {
      const f = hand.has(i) ? null : readForward(x), up = (p: Partial<Forward>) => at(i, writeForward({ ...f!, ...p }));
      return <li key={i} style={{ gridTemplateColumns: "1fr 1.3fr 90px" }}>
        <label style={{ gridColumn: "1 / 3" }}>{t("What it does")}<select value={f?.kind ?? ""} onChange={(e) => kind(i, e.target.value, readForward(x))}><option value="L">{t("From this computer to the server's side")}</option><option value="R">{t("From the server to this computer's side")}</option><option value="D">{t("A browser through the server (SOCKS)")}</option><option value="">{t("Written by hand")}</option></select></label>
        <span style={{ justifySelf: "end" }}><button type="button" title={t("Remove")} aria-label={`${t("Remove")}: ${i + 1}`} onClick={() => drop(i)}><Icon name="close" /></button></span>
        {!f ? <label style={{ gridColumn: "1 / 4" }}>{t("Written by hand")}<input className="mono" required value={x} onChange={(e) => at(i, e.target.value)} spellCheck={false} autoCapitalize="off" /><small>{t("L port:host:port, R port:host:port or D port. An address before the first port is the one to listen on.")}</small></label>
          : <>{port(f.kind === "R" ? t("Port on the server") : t("Port on this computer"), f.port, (v) => up({ port: v }))}
            {f.kind !== "D" && <><label>{f.kind === "R" ? t("Address, seen from this computer") : t("Address, seen from the server")}<input className="mono" required value={f.host} onChange={(e) => up({ host: e.target.value.replace(/[\s[\]]/g, "") })} onBlur={() => { const p = splitTarget(f.host); if (p) up(p); }} spellCheck={false} autoCapitalize="off" /></label>{port(t("Port there"), f.to, (v) => up({ to: v }))}</>}</>}
      </li>;
    })}</ol>}
    <button type="button" onClick={(e) => { const box = e.currentTarget.parentElement!; put([...list, writeForward({ kind: "L", port: "", host: "localhost", to: "" })]); setTimeout(() => box.querySelector<HTMLElement>("ol > li:last-child input")?.focus()); }}>{t("Add a port forward")}</button>
  </div></div>;
}

const checkChosen = (s: Settings) => { if (s.jumpHostId === "?") throw new Error(`${t("Jump host")}: ${t("Select…")}`); if (s.key === "?") throw new Error(t("Choose a key first.")); };

const META = ["platform", "site", "environment", "rack", "vrf"] as const;
const META_LABEL = { platform: "Platform", site: "Site", environment: "Environment", rack: "Rack", vrf: "VRF" };

export function SessionDialog({ initial, from = "", page = 0, folders, connect, onClose }: { initial: Session; from?: string; page?: number; connect: (s: Session) => void; folders: Folder[]; onClose: () => void }) {
  const [x, setX] = useState(initial);
  const [tab, setTab] = useState(page), [making, setMaking] = useState(false);
  const [tags, setTags] = useState(initial.tags.join(", "));
  const [err, setErr] = useState(""), fail = (e: unknown) => setErr(message(e));
  const inh = useInherited(x.folderId, fail), [profiles, setProfiles] = useProfiles(fail), jump = useJumpName(x.settings.jumpHostId);
  // From what is there when it happens: a file is chosen while the rest can change.
  const up = (p: Partial<Session>) => setX((o) => ({ ...o, ...p }));
  const set: Setter = (p) => setX((o) => ({ ...o, settings: { ...o.settings, ...p } }));
  const ssh = x.protocol === "ssh", plain = x.protocol === "telnet" || x.protocol === "tcp", tls = x.protocol === "telnets", net = ssh || plain || tls, serial = x.protocol === "serial";
  // admin@sw1:2222 is written in one go, and belongs in three fields.
  const apart = (o: Session): Session => {
    const q = o.protocol === "serial" || o.protocol === "local" ? null : splitAddress(o.host);
    return !q || (q.user && o.protocol !== "ssh") ? o : { ...o, host: q.host, settings: { ...o.settings, ...(q.port && { port: q.port }), ...(q.user && { username: q.user }) } };
  };
  const [templates, setTemplates] = useState<Template[]>([]), [template, setTemplate] = useState(from);
  useEffect(() => { if (!initial.id) api.templates().then(setTemplates, fail); }, []);
  // Each kind keeps its own address, so passing "Serial" in the list loses nothing.
  const otherHost = useRef("");
  const setProtocol = (protocol: string) => {
    // Permission for old algorithms is given to one protocol, not to the next.
    const settings = { ...x.settings, legacyAlgorithms: undefined };
    if ((protocol === "serial") === serial) return up({ protocol, settings });
    up({ protocol, settings, host: otherHost.current });
    otherHost.current = x.host;
  };
  // What was typed since the last choice stays; only what came from a template goes.
  const base = useRef(initial);
  const begin = (id: string) => {
    const y = templates.find((z) => z.id === id)?.session, was = base.current, next = { ...x, protocol: "ssh", host: "", description: "", tags: [], meta: {}, settings: {}, ...y };
    const typed = <T extends object>(now: T, then: T) => Object.fromEntries(Object.entries(now).filter(([k, v]) => v !== "?" && k !== "allowPlaintext" && k !== "legacyAlgorithms" && JSON.stringify(v) !== JSON.stringify(then[k as keyof T])));
    const protocol = y || x.protocol === was.protocol ? next.protocol : x.protocol, same = (protocol === "serial") === serial;
    const mine = x.host !== was.host ? x.host : "", other = otherHost.current;
    if (!same) otherHost.current = mine;
    base.current = next; setTemplate(id);
    setX({ ...x, protocol, host: (same ? mine : other) || next.host, description: x.description !== was.description ? x.description : next.description, meta: { ...next.meta, ...typed(x.meta, was.meta) }, settings: { ...next.settings, ...typed(x.settings, was.settings) } });
    if (tags === was.tags.join(", ")) setTags(next.tags.join(", "));
  };
  const viaJump = net && (x.settings.jumpHostId ?? inh?.jumpHostId) ? t("This session also uses a jump host. Set the proxy on the first jump host instead.") : undefined;
  // A new session is most often wanted at once, one that is changed is not.
  const save = async (also: boolean) => {
    const y = apart(x), settings = { ...y.settings };
    if (!ssh && settings.key === "?") delete settings.key; // the row is not shown
    if (net) checkChosen(settings);
    // The key assistant may have chosen a key after this window was opened.
    if (x.id && settings.key === initial.settings.key) settings.key = (await api.session(x.id).catch(() => initial)).settings.key;
    // A name may have been learnt in the meantime.
    if (x.id && settings.promptNames === initial.settings.promptNames) settings.promptNames = (await api.session(x.id).catch(() => initial)).settings.promptNames;
    const made = await api.saveSession({ ...y, tags: tags.split(",").map((s) => s.trim()).filter(Boolean), meta: Object.fromEntries(Object.entries(x.meta).filter(([, v]) => v)),
      settings: { ...settings, forwards: settings.forwards?.map((f) => f.trim()).filter(Boolean) } });
    onClose();
    if (!x.id !== also) connect(made);
  };
  const c = x.settings, has = (...v: unknown[]) => v.some((y) => y !== undefined && y !== "" && y !== false && !(Array.isArray(y) && !y.length));
  const tabs: [number, string, boolean?][] = [[0, t("Connection")], [1, t("Details"), has(x.description, tags, c.deviceKind, c.noPager, c.configCommand, c.charset, c.scheme, c.columns, ...Object.values(x.meta))], [6, t("Terminal settings"), terminalPreferenceKeys.some((k) => c[k] !== undefined)], ...(net || serial ? [[4, t("Automatic login"), has(c.loginSteps)] as [number, string, boolean]] : []),
    [3, t("Log and input"), has(c.logEnabled, c.logName, c.logAppend, c.logDaily, c.logLine, c.logHeader, c.logFooter, c.lineDelayMs, c.charDelayMs, c.pastePrompt, c.antiIdleSec, c.antiIdleText)],
    [5, t("Own keys"), has(c.maps)],
    ...(net ? [[2, t("Advanced"), has(c.proxy, c.proxyCommand, c.keepaliveSec, c.connectTimeoutSec, c.termType, c.agentForwarding, c.remoteCommand, c.forwards, c.legacyAlgorithms)] as [number, string, boolean]] : [])];
  const named = (n: number) => tabs.find(([i]) => i === n)?.[1];
  return <>
    <Modal title={x.id ? t("Edit session") : t("New session")} className="steady" submit={x.id ? t("Save") : t("Save and connect")} also={x.id ? t("Save and connect") : t("Save")} guard onPage={setTab} onClose={onClose} onSubmit={save} wide>
      {err && <p className="error" role="alert">{err}</p>}
      <Pages tabs={tabs} at={tab} set={setTab} />
      <div data-page={0} role="tabpanel" aria-label={named(0)} hidden={tab !== 0}>
        {!x.id && templates.length > 0 && <Row label={t("Template")}><select value={template} onChange={(e) => begin(e.target.value)}><option value="">{t("(none)")}</option>{templates.map((y) => <option key={y.id} value={y.id}>{y.name}</option>)}</select></Row>}
        {net && <Row label={t("Address")}><div className="split"><input data-first="" required value={x.host} placeholder={t("Name or IP address, such as 10.0.0.5")} onChange={(e) => up({ host: e.target.value })} onBlur={() => setX(apart)} spellCheck={false} autoCapitalize="off" />
          <label className="port"><span>{t("Port")}</span><input type="number" min={1} max={65535} value={x.settings.port ?? ""} required={x.protocol === "tcp"} placeholder={tls ? "992" : plain ? (x.protocol === "telnet" ? "23" : "") : String(inh?.port ?? 22)} onChange={(e) => set({ port: num(e.target.value) })} /></label></div></Row>}
        <Row label={t("Protocol")} hint={ssh ? t("SSH is the usual choice, and is encrypted.") : undefined}><select value={x.protocol} onChange={(e) => setProtocol(e.target.value)}><option value="ssh">SSH</option><option value="telnet">Telnet</option><option value="telnets">Telnet over TLS</option><option value="tcp">{t("Raw TCP")}</option><option value="serial">{t("Serial console")}</option><option value="local">{t("Local terminal")}</option></select></Row>
        {plain && <Row label={t("Allow without encryption")} hint={t("Everything, passwords included, can be read and changed by others on the network. Use SSH if the equipment has it.")}><input type="checkbox" required checked={!!x.settings.allowPlaintext} onChange={(e) => set({ allowPlaintext: e.target.checked })} /></Row>}
        {serial && <SerialSettings key={`serial${template}`} x={x} up={up} set={set} />}
        <Row label={t("Name")}><input value={x.name} placeholder={x.host} required={!net && !serial} onChange={(e) => up({ name: e.target.value })} spellCheck={false} /></Row>
        <Row label={t("Folder")}><select value={x.folderId} onChange={(e) => up({ folderId: e.target.value })}><option value="">{t("(top level)")}</option>{folderPaths(folders).map((f) => <option key={f.id} value={f.id}>{f.path}</option>)}</select></Row>
        <ProductionRow s={x.settings} set={set} inh={inh} />
        {(x.settings.production ?? inh?.production) && !!x.settings.promptNames?.length && <KnownNames names={x.settings.promptNames} set={set} />}
        {net && <BasicSettings key={`basic${template}`} fold={base.current.settings} login={ssh} s={x.settings} set={set} inh={inh} profiles={profiles} jumpName={jump} onNew={() => setMaking(true)} />}
      </div>
      <div key={`1${template}`} data-page={1} role="tabpanel" aria-label={named(1)} hidden={tab !== 1}>
        <Row label={t("Description")}><textarea rows={3} value={x.description} onChange={(e) => up({ description: e.target.value })} /></Row>
        <Row label={t("Tags")}><input value={tags} placeholder={t("comma separated")} onChange={(e) => setTags(e.target.value)} /></Row>
        {META.map((k) => <Row key={k} label={t(META_LABEL[k])}><input value={x.meta[k] ?? ""} onChange={(e) => up({ meta: { ...x.meta, [k]: e.target.value } })} /></Row>)}
        <hr /><LookSettings s={x.settings} set={set} inh={inh} />
        {(net || serial) && <><hr /><DeviceSettings s={x.settings} set={set} inh={inh} /></>}
      </div>
      <div key={`6${template}`} data-page={6} role="tabpanel" aria-label={named(6)} hidden={tab !== 6}><TerminalSettings s={x.settings} set={set} inh={inh} /></div>
      <div key={`4${template}`} data-page={4} role="tabpanel" aria-label={named(4)} hidden={tab !== 4}>{(net || serial) && <LoginSteps s={x.settings} set={set} inh={inh} profiles={profiles} />}</div>
      <div key={`3${template}`} data-page={3} role="tabpanel" aria-label={named(3)} hidden={tab !== 3}><LogSettings s={x.settings} set={set} inh={inh} /><hr /><InputSettings idle={net || serial} s={x.settings} set={set} inh={inh} /></div>
      <div key={`5${template}`} data-page={5} role="tabpanel" aria-label={named(5)} hidden={tab !== 5}><KeySettings s={x.settings} set={set} inh={inh} /></div>
      <div key={`2${template}`} data-page={2} role="tabpanel" aria-label={named(2)} hidden={tab !== 2}>
      {net && <>
        {!x.settings.proxyCommand && <ProxySettings s={x.settings} set={set} inh={inh} profiles={profiles} note={viaJump} />}
        {!x.settings.proxy && <Row label={t("Proxy command")} hint={(x.settings.proxyCommand && viaJump) || t("A program on this computer that makes the connection. %h is the host and %p the port. It runs without a shell. Do not write passwords here.")}><input className="mono" value={x.settings.proxyCommand ?? ""} placeholder="cloudflared access ssh --hostname %h" onChange={(e) => set({ proxyCommand: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row>}
      </>}
      {(plain || tls) && <AdvancedSettings ssh={false} s={x.settings} set={set} inh={inh} />}
      {tls && <Row label={t("Allow old TLS versions")} hint={t("Allows TLS 1.0 and 1.1 and broken ciphers for this session only. Use it for equipment that cannot be upgraded.")}><input type="checkbox" checked={!!x.settings.legacyAlgorithms} onChange={(e) => set({ legacyAlgorithms: e.target.checked })} /></Row>}
      {ssh && <>
        <AdvancedSettings s={x.settings} set={set} inh={inh} />
        <Row label={t("Command instead of a shell")} hint={t("Runs on the server. The connection ends when it is done.")}><input className="mono" value={x.settings.remoteCommand ?? ""} onChange={(e) => set({ remoteCommand: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row>
        <Forwards list={x.settings.forwards ?? []} set={(forwards) => set({ forwards })} />
        <Row label={t("Allow legacy algorithms")} hint={t("Enables SHA-1 and other broken cryptography for this session only. Use it for equipment that cannot be upgraded.")}><input type="checkbox" checked={!!x.settings.legacyAlgorithms} onChange={(e) => set({ legacyAlgorithms: e.target.checked })} /></Row>
      </>}
      </div>
    </Modal>
    {making && <ProfileDialog initial={{ ...blank, name: x.name.trim() || x.host.trim(), username: x.settings.username ?? "" }} keychain onClose={() => setMaking(false)} done={(p) => { setProfiles((all) => [...all.filter((y) => y.id !== p.id), p]); set({ credentialId: p.id }); setMaking(false); }} />}
  </>;
}

/** Keys of the session or folder itself, and which come from further out. */
function KeySettings({ s, set, inh }: { s: Settings; set: Setter; inh: Effective | null }) {
  const own = s.maps ?? [], more = (inh?.maps ?? []).filter((x) => !own.some((y) => y.key === x.key));
  return <>
    <p className="note">{t("Keys that do something else here than in other terminals. They count from the next time it connects.")}</p>
    <KeyList own list={own} set={(l) => set({ maps: l.length ? l : undefined })} />
    {more.length > 0 && <p className="note">{t("From the folder: {keys}", { keys: more.map((x) => keyText(x.key)).join(", ") })}</p>}
  </>;
}

const LOG = ["logEnabled", "logName", "logAppend", "logDaily", "logLine", "logHeader", "logFooter"] as const, INPUT = ["lineDelayMs", "charDelayMs", "pastePrompt", "antiIdleSec", "antiIdleText"] as const, EQUIPMENT = ["deviceKind", "noPager", "charset", "configCommand"] as const;
/** Settings that are out of the way until they are wanted; open when some are set. */
function Fold({ name, s, keys, open, children }: { name: string; s?: Settings; keys?: readonly (keyof Settings)[]; open?: boolean; children: ReactNode }) {
  const n = s && keys ? keys.filter((k) => s[k] !== undefined).length : 0;
  return <details className="fold" open={open || n > 0}><summary>{name}{n > 0 && <small>{t("{n} set", { n })}</small>}</summary>{children}</details>;
}

export function FolderDialog({ initial, folders, onClose }: { initial: Folder; folders: Folder[]; onClose: () => void }) {
  const [f, setF] = useState(initial);
  const [err, setErr] = useState(""), fail = (e: unknown) => setErr(message(e));
  const inh = useInherited(f.parentId, fail), [profiles] = useProfiles(fail), jump = useJumpName(f.settings.jumpHostId);
  const set: Setter = (p) => setF((o) => ({ ...o, settings: { ...o.settings, ...p } }));
  return (
    <Modal title={f.id ? t("Edit folder") : t("New folder")} onClose={onClose} onSubmit={async () => { checkChosen(f.settings); await api.saveFolder(f); onClose(); }} wide guard>
      {err && <p className="error" role="alert">{err}</p>}
      <Row label={t("Name")}><input data-first="" required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></Row>
      <Row label={t("Folder")}><select value={f.parentId} onChange={(e) => setF({ ...f, parentId: e.target.value })}><option value="">{t("(top level)")}</option>{foldersFor(folders, f.id).map((x) => <option key={x.id} value={x.id}>{x.path}</option>)}</select></Row>
      <p className="note">{t("Sessions in this folder inherit these settings.")}</p>
      <ProductionRow s={f.settings} set={set} inh={inh} />
      <Fold name={t("Login and jump host")} s={initial.settings} keys={["username", "credentialId", "key", "jumpHostId"]}><BasicSettings s={f.settings} set={set} inh={inh} profiles={profiles} jumpName={jump} /></Fold>
      <Fold name={t("Connection")} s={initial.settings} keys={["proxy", "port", "keepaliveSec", "connectTimeoutSec", "termType", "agentForwarding"]}><ProxySettings s={f.settings} set={set} inh={inh} profiles={profiles} /><AdvancedSettings s={f.settings} set={set} inh={inh} port /></Fold>
      <Fold name={t("Log")} s={initial.settings} keys={LOG}><LogSettings s={f.settings} set={set} inh={inh} /></Fold>
      <Fold name={t("Appearance")} s={initial.settings} keys={["scheme", "columns"]}><LookSettings s={f.settings} set={set} inh={inh} /></Fold>
      <Fold name={t("Terminal settings")} s={initial.settings} keys={terminalPreferenceKeys}><TerminalSettings s={f.settings} set={set} inh={inh} /></Fold>
      <Fold name={t("Equipment")} s={initial.settings} keys={EQUIPMENT}><DeviceSettings s={f.settings} set={set} inh={inh} /></Fold>
      <Fold name={t("Pasting and anti-idle")} s={initial.settings} keys={INPUT}><InputSettings s={f.settings} set={set} inh={inh} /></Fold>
      <Fold name={t("Own keys")} s={initial.settings} keys={["maps"]}><KeySettings s={f.settings} set={set} inh={inh} /></Fold>
    </Modal>
  );
}

/** Puts sessions or a folder in another folder, for those who do not drag. */
export function MoveToDialog({ name, not, folders, land, onClose }: { name: string; /** The folder that is moved. */ not?: string; folders: Folder[]; land: (folder: string) => Promise<void>; onClose: () => void }) {
  const [to, setTo] = useState("");
  return <Modal title={t("Move {name}", { name: showHidden(name) })} submit={t("Move")} onClose={onClose} onSubmit={async () => { await land(to === "$top" ? "" : to); onClose(); }}>
    <Row label={t("Folder")}><select data-first="" required value={to} onChange={(e) => setTo(e.target.value)}><option value="">{t("Select…")}</option><option value="$top">{t("(top level)")}</option>{foldersFor(folders, not).map((x) => <option key={x.id} value={x.id}>{x.path}</option>)}</select></Row>
  </Modal>;
}

const words = (s: string) => s.split(",").map((x) => x.trim()).filter(Boolean);
export function SeveralDialog({ items, onClose, done }: { items: Item[]; onClose: () => void; done: () => void }) {
  const [s, setS] = useState<Settings>({}), [keys, setKeys] = useState(() => new Set<string>()), [add, setAdd] = useState(""), [drop, setDrop] = useState("");
  const [err, setErr] = useState(""), [profiles] = useProfiles((e) => setErr(message(e))), jump = useJumpName(s.jumpHostId);
  const set: Setter = (p) => setS((o) => ({ ...o, ...p }));
  const toggle = (k: string) => { const n = new Set(keys); if (!n.delete(k)) n.add(k); setKeys(n); };
  const tags = words(add).length + words(drop).length > 0;
  const save = async () => {
    checkChosen({ jumpHostId: keys.has("jumpHostId") ? s.jumpHostId : undefined, key: keys.has("key") ? s.key : undefined });
    await api.editSessions({ ids: items.map((x) => x.id), keys: [...keys], settings: s, addTags: words(add), removeTags: words(drop) });
    done();
    onClose();
  };
  return (
    <Modal title={t("Edit {n} sessions", { n: items.length })} submit={t("Change {n} sessions", { n: items.length })} disabled={!keys.size && !tags} guard onClose={onClose} onSubmit={save} wide>
      {err && <p className="error" role="alert">{err}</p>}
      <p className="note">{t("Only what you tick is changed. A field left empty follows the folder. What weakens security is changed in each session.")}</p>
      <Row label={t("Add tags")}><input value={add} placeholder={t("comma separated")} onChange={(e) => setAdd(e.target.value)} /></Row>
      <Row label={t("Remove tags")}><input value={drop} placeholder={t("comma separated")} onChange={(e) => setDrop(e.target.value)} /></Row>
      <Several.Provider value={{ keys, toggle }}>
        <ProductionRow s={s} set={set} inh={MIXED} />
        <Fold name={t("Login and jump host")} open><BasicSettings s={s} set={set} inh={MIXED} profiles={profiles} jumpName={jump} /></Fold>
        <Fold name={t("Connection")}><ProxySettings s={s} set={set} inh={MIXED} profiles={profiles} /><AdvancedSettings s={s} set={set} inh={MIXED} agent={false} port /></Fold>
        <Fold name={t("Log")}><LogSettings s={s} set={set} inh={MIXED} /></Fold>
        <Fold name={t("Appearance")}><LookSettings s={s} set={set} inh={MIXED} /></Fold>
        <Fold name={t("Equipment")}><DeviceSettings s={s} set={set} inh={MIXED} /></Fold>
        <Fold name={t("Pasting and anti-idle")}><InputSettings s={s} set={set} inh={MIXED} /></Fold>
      </Several.Provider>
    </Modal>
  );
}

// ---- credentials ----
/** What to do about a program that is missing, for somebody who has only seen the app. */
export function Trouble({ err }: { err: string }) {
  const program = (text: string, url: string) => <><p>{text}</p><p><button type="button" onClick={() => void api.openURL(url).catch(() => {})}>{t("Open the page with the program")}</button> <small className="mono">{url}</small></p></>;
  const help = err === t("the 1Password CLI (op) is not installed") ? program(t("GeekTerm needs an extra program from 1Password, named “op”, besides the app. Install it, and turn on the connection to it in 1Password under Settings > Developer. Then try again, or choose “In the system keychain”."), "https://developer.1password.com/docs/cli/get-started/")
    : err === t("the Bitwarden CLI (bw) is not installed") ? program(t("GeekTerm needs an extra program from Bitwarden, named “bw”, besides the app. Install it and try again, or choose “In the system keychain”."), "https://bitwarden.com/help/cli/")
    : err === t("KeePassXC (keepassxc-cli) is not installed") ? program(t("GeekTerm reads the database with a program that comes with KeePassXC. Install KeePassXC and try again."), "https://keepassxc.org/download/")
    : err === t(BW_LOGIN) ? <><p>{t("Bitwarden must be told who you are once on this computer. Copy the line, paste it in a terminal, press Enter and answer the questions. Then search again.")}</p><p><code className="finger">bw login</code> <CopyButton text="bw login" /></p></> : null;
  return <div role="alert"><small className="error">{err}</small>{help && <div className="note">{help}</div>}</div>;
}
const BW_LOGIN = "Bitwarden is not logged in. Run “bw login” in a terminal first.";

function OPPicker({ onPick }: { onPick: (ref: string, label: string) => void }) {
  const [vaults, setVaults] = useState<OPEntry[] | null>(null), [items, setItems] = useState<OPEntry[] | null>(null), [fields, setFields] = useState<OPField[] | null>(null);
  const [vault, setVault] = useState(""), [item, setItem] = useState(""), [err, setErr] = useState("");
  // Answers can arrive late. Only the one to the latest choice counts, or the
  // fields of one item could be shown, and saved, under the name of another.
  const latest = useRef(0);
  const ask = <T,>(p: Promise<T>, done: (v: T) => void) => {
    const n = ++latest.current;
    p.then((v) => { if (n === latest.current) done(v); }, (e) => { if (n === latest.current) setErr(message(e)); });
  };
  const start = () => {
    setErr(""); setVaults(null); setItems(null); setFields(null); setVault(""); setItem("");
    ask(api.opInstalled().then((ok) => { if (!ok) throw new Error("the 1Password CLI (op) is not installed"); return api.opVaults(); }), setVaults);
  };
  useEffect(() => { start(); return () => { latest.current++; }; }, []);
  if (err) return <><Trouble err={err} /><button type="button" onClick={start}>{t("Try again")}</button></>;
  if (!vaults) return <small>{t("Loading…")}</small>;
  const opt = (l: OPEntry[]) => [...l].sort((a, b) => a.label.localeCompare(b.label)).map((x) => <option key={x.id} value={x.id}>{x.label}</option>);
  return <>
    <select aria-label={t("Vault")} value={vault} onChange={(e) => { setVault(e.target.value); setItem(""); setFields(null); setItems(null); latest.current++; if (e.target.value) ask(api.opItems(e.target.value), setItems); }}><option value="">{t("Vault")}…</option>{opt(vaults)}</select>
    {vault && <select aria-label={t("Item")} value={item} disabled={!items} onChange={(e) => { setItem(e.target.value); setFields(null); latest.current++; if (e.target.value) ask(api.opFields(vault, e.target.value), setFields); }}><option value="">{items ? `${t("Item")}…` : t("Loading…")}</option>{items && opt(items)}</select>}
    {item && <select aria-label={t("Field")} value="" disabled={!fields} onChange={(e) => { const f = fields![Number(e.target.value)]; onPick(f.ref, `${items?.find((x) => x.id === item)?.label} › ${f.label}`); }}><option value="">{fields ? `${t("Field")}…` : t("Loading…")}</option>{fields?.map((f, i) => <option key={f.ref} value={i}>{f.label}</option>)}</select>}
  </>;
}

const LOCKED = "the password manager is locked";
let lastDatabase = ""; // so that the name and the password can come from the same file

/** Finds an entry in Bitwarden or in a KeePassXC database, and one of its fields. */
function ManagerPicker({ scheme, onPick }: { scheme: "bw" | "keepassxc"; onPick: (ref: string, label: string) => void }) {
  const kp = scheme === "keepassxc";
  const [place, setPlace] = useState(kp ? lastDatabase : ""), [locked, setLocked] = useState(false), [pw, setPw] = useState("");
  const [q, setQ] = useState(""), [items, setItems] = useState<OPEntry[] | null>(null), [item, setItem] = useState<OPEntry | null>(null), [fields, setFields] = useState<OPField[] | null>(null);
  const [busy, setBusy] = useState(false), [err, setErr] = useState("");
  const latest = useRef(0); // as in OPPicker
  useEffect(() => () => { latest.current++; }, []);
  const ask = async <T,>(p: Promise<T>, done: (v: T) => void) => {
    const n = ++latest.current;
    setBusy(true); setErr("");
    try { const v = await p; if (n === latest.current) done(v); } catch (e) {
      if (n !== latest.current) return;
      if (message(e) === t(LOCKED)) setLocked(true); else setErr(message(e));
    } finally { if (n === latest.current) setBusy(false); }
  };
  const search = (where = place) => { setItem(null); setFields(null); setItems(null); void ask(api.secretSearch(scheme, where, q), (l) => { setLocked(false); setItems(l); }); };
  const unlock = () => { const p = pw; setPw(""); void ask(api.unlock(scheme, place, p), () => { setLocked(false); search(); }); };
  const choose = (key: boolean) => ask(api.pickKeePass(place, key), (p) => { if (!p) return; lastDatabase = p; setPlace(p); setItems(null); setItem(null); setFields(null); setPw(""); search(p); });
  const enter = (run: () => void) => (e: React.KeyboardEvent) => { if (e.key === "Enter") { e.preventDefault(); if (!busy) run(); } };
  const [file, options] = place.split("?");
  return <div className="picker">
    {kp && <div className="split wideleft"><small className="mono">{file ? decodeURIComponent(file.split("/").pop()!) + (options ? ` + ${t("key file")}` : "") : t("No database chosen")}</small><span><button type="button" disabled={busy} onClick={() => void choose(false)}>{t("Choose database…")}</button>{place && <button type="button" disabled={busy} onClick={() => void choose(true)}>{t("Key file…")}</button>}</span></div>}
    {(!kp || place) && (locked
      ? <div className="split wideleft"><input type="password" aria-label={t("Master password")} placeholder={t("Master password")} autoComplete="off" autoFocus value={pw} onChange={(e) => setPw(e.target.value)} onKeyDown={enter(unlock)} /><button type="button" disabled={busy || (!pw && !options)} onClick={unlock}>{t("Unlock")}</button></div>
      : <div className="split wideleft"><input type="search" aria-label={t("Search")} placeholder={t("Name of the entry")} value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={enter(search)} spellCheck={false} /><button type="button" disabled={busy} onClick={() => search()}>{t("Search")}</button></div>)}
    {locked && <small>{t("It locks itself again when it has not been used for a while; see Settings. The password is not saved.")}</small>}
    {items && (items.length ? <select aria-label={t("Item")} value={item?.id ?? ""} onChange={(e) => { const x = items.find((y) => y.id === e.target.value) ?? null; setItem(x); setFields(null); if (x) void ask(api.secretFields(scheme, place, x.id), setFields); }}><option value="">{t("Item")}… ({items.length === 200 ? "200+" : items.length})</option>{items.map((x) => <option key={x.id} value={x.id}>{x.label}{x.info && ` (${x.info})`}</option>)}</select> : <small>{t("Nothing found")}</small>)}
    {item && fields && <select aria-label={t("Field")} value="" onChange={(e) => { const f = fields[Number(e.target.value)]; onPick(f.ref, `${item.label} › ${t(f.label)}`); }}><option value="">{t("Field")}…</option>{fields.map((f, i) => <option key={f.ref} value={i}>{t(f.label)}</option>)}</select>}
    {busy && <small role="status">{t("Loading…")}</small>}
    {err && <Trouble err={err} />}
  </div>;
}

const managers: Record<string, { name: string; form: string }> = {
  op: { name: "1Password", form: "op://vault/item/field" },
  bw: { name: "Bitwarden", form: "bw://item/password" },
  keepassxc: { name: "KeePassXC", form: "keepassxc:///file.kdbx?entry=/Group/Entry&field=Password" },
  vault: { name: "HashiCorp Vault", form: "vault://server:8200/mount/path#field" },
};
const modeOf = (ref: string) => (managerOf(ref) ? ref.split("://")[0] : ref.startsWith("keychain://") ? "kc" : "");
const managerOf = (ref: string) => managers[ref.split("://")[0]]?.name;

/** Edits a reference. A typed secret goes straight to the keychain and is never kept here. */
export function RefField({ label, quiet, value, onChange, keychain, start = "", none, stored }: { /** What is chosen before anything is. */ start?: "" | "kc"; label: string; quiet?: boolean; value: string; onChange: (v: string) => void; keychain?: boolean; none: string; /** Told what was put in the keychain. */ stored?: (ref: string) => void }) {
  const [mode, setMode] = useState(modeOf(value) || start);
  // What was chosen in each place, so that looking at another one loses nothing.
  const was = useRef<Record<string, string>>({ [modeOf(value)]: value });
  const back = was.current[mode];
  const change = (v: string) => { if (v) was.current[mode] = v; onChange(v); };
  const turn = (to: string) => { const v = was.current[to] ?? ""; setMode(to); onChange(v); setPick(!v && to in managers && to !== "vault"); setShown(""); setErr(""); };
  const [pick, setPick] = useState(false), [secret, setSecret] = useState(""), [shown, setShown] = useState(""), [err, setErr] = useState("");
  const store = () => api.storeInKeychain(secret).then((ref) => { stored?.(ref); setSecret(""); setErr(""); change(ref); }, (e) => setErr(message(e)));
  return (
    <div className="field"><span>{!quiet && label}</span><div>
      <select aria-label={label} value={mode} onChange={(e) => turn(e.target.value)}>
        <option value="">{none}</option>{Object.entries(managers).map(([k, m]) => <option key={k} value={k}>{t("From {name}", { name: m.name })}</option>)}{keychain && <option value="kc">{t("In the system keychain")}</option>}
      </select>
      {managers[mode] && <>
        {mode === "vault" ? <small>{t("Write where it is. GeekTerm uses the login of the “vault” program.")}</small> : pick && !value ? (mode === "op" ? <OPPicker onPick={(r, l) => { change(r); setShown(l); setPick(false); }} /> : <ManagerPicker key={mode} scheme={mode as "bw" | "keepassxc"} onPick={(r, l) => { change(r); setShown(l); setPick(false); }} />) : <button type="button" onClick={() => { onChange(""); setPick(true); }}>{t("Change")}</button>}
        {shown && <small>{shown}</small>}
        {!value && back && <button type="button" onClick={() => { onChange(back); setPick(false); }}>{t("Keep the one that was chosen")}</button>}
        <input className="mono" aria-label={`${label}: ${mode}://`} placeholder={managers[mode].form} value={value} onChange={(e) => change(e.target.value)} spellCheck={false}
          // Saved without one, the profile would ask for it, and nothing would tell why.
          ref={(el) => el?.setCustomValidity(value ? "" : t("Choose an entry first, or choose “{none}”.", { none }))} />
      </>}
      {mode === "kc" && (value ? <small>{t("Saved in the keychain")} <button type="button" onClick={() => onChange("")}>{t("Change")}</button></small>
        : <div className="split wideleft"><input type="password" aria-label={label} autoComplete="off" value={secret} onChange={(e) => setSecret(e.target.value)}
          // The profile cannot be saved while this shows, or the password typed here would be lost.
          ref={(el) => el?.setCustomValidity(t("Choose “Save in keychain” first."))}
          onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); if (secret) void store(); } }} /><button type="button" disabled={!secret} onClick={store}>{t("Save in keychain")}</button>{back && <button type="button" onClick={() => { setSecret(""); onChange(back); }}>{t("Keep the one that was saved")}</button>}</div>)}
      {err && <small className="error" role="alert">{err}</small>}
    </div></div>
  );
}

const blank: Profile = { id: "", name: "", username: "", usernameRef: "", passwordRef: "", otpRef: "", keyPath: "", certPath: "", passphraseRef: "", agentSocket: "system" };

export function ProfileDialog({ initial, keychain, done, onClose }: { initial?: Profile; /** It was opened to save a password. */ keychain?: boolean; done: (p: Profile) => void; onClose: () => void }) {
  const [p, setP] = useState(initial ?? blank), [err, setErr] = useState("");
  const up = (x: Partial<Profile>) => setP({ ...p, ...x });
  const [typed] = useState(() => typedSecrets(api.discardFromKeychain));
  useEffect(() => typed.close, []);
  return (
    <Modal title={p.id ? t("Edit profile") : t("New profile")} wide guard onClose={onClose} onSubmit={async () => done(await typed.save(api.saveProfile(p)))}>
      {err && <p className="error" role="alert">{err}</p>}
      <Row label={t("Name")}><input data-first="" required value={p.name} onChange={(e) => up({ name: e.target.value })} /></Row>
      <Row label={t("User name")}><input value={p.username} disabled={!!p.usernameRef} onChange={(e) => up({ username: e.target.value })} spellCheck={false} autoCapitalize="off" /></Row>
      {!p.username && <RefField label={t("User name")} quiet none={t("Ask when connecting")} value={p.usernameRef} onChange={(usernameRef) => up({ usernameRef })} />}
      <RefField label={t("Password")} none={t("Ask when connecting")} keychain start={keychain ? "kc" : ""} stored={typed.add} value={p.passwordRef} onChange={(passwordRef) => up({ passwordRef })} />
      <RefField label={t("One-time code")} none={t("Ask when connecting")} value={p.otpRef} onChange={(otpRef) => up({ otpRef })} />
      <Row label={t("SSH agent")}><select value={p.agentSocket} onChange={(e) => up({ agentSocket: e.target.value })}><option value="system">{t("System agent")}</option><option value="1password">{t("1Password agent")}</option><option value="none">{t("Do not use an agent")}</option>{!["system", "1password", "none"].includes(p.agentSocket) && <option>{p.agentSocket}</option>}</select></Row>
      <div className="field"><span>{t("Private key file")}</span><div className="split wideleft"><input aria-label={t("Private key file")} value={p.keyPath} placeholder="~/.ssh/id_ed25519" onChange={(e) => up({ keyPath: e.target.value })} spellCheck={false} /><button type="button" onClick={() => api.pickKeyFile().then((f) => { setErr(""); if (f) up({ keyPath: f }); }, (e) => setErr(message(e)))}>{t("Choose…")}</button></div></div>
      <Row label={t("Certificate file")} hint={t("Only needed when it is not beside the key, as key-cert.pub. Its key may also be in the agent.")}><input value={p.certPath ?? ""} onChange={(e) => up({ certPath: e.target.value })} spellCheck={false} autoCapitalize="off" /></Row>
      {p.keyPath && <RefField label={t("Passphrase")} none={t("Ask when connecting")} keychain stored={typed.add} value={p.passphraseRef} onChange={(passphraseRef) => up({ passphraseRef })} />}
      <p className="note">{t("Only references are stored. The password is fetched when you connect.")}</p>
    </Modal>
  );
}

/** Says what must be changed before a profile can be deleted. */
export function UsedDialog({ name, uses, onClose }: { name: string; uses: Uses; onClose: () => void }) {
  const kind = { session: t("Session"), folder: t("Folder"), proxy: t("Proxy"), source: t("Server with equipment") };
  return <Modal key="used" describe title={t("“{name}” is in use", { name })} onClose={onClose}>
    <p>{t("It can only be deleted when nothing uses it. Choose another profile here first:")}</p>
    <ul>{uses.items.map((x, i) => <li key={i}>{kind[x.kind]}: <b>{x.name}</b></li>)}{uses.count > uses.items.length && <li>{t("and {n} more", { n: uses.count - uses.items.length })}</li>}</ul>
  </Modal>;
}

export function CredentialsDialog({ onClose }: { onClose: () => void }) {
  const [list, setList] = useState<Profile[]>([]), [p, setP] = useState<Profile | null>(null), [drop, setDrop] = useState<Profile | null>(null), [err, setErr] = useState("");
  const [uses, setUses] = useState<Uses | null>(null);
  const load = () => api.profiles().then(setList, (e) => setErr(message(e)));
  useEffect(() => { void load(); }, []);
  // Looked up first, so that nobody is asked about something that cannot be done.
  const remove = (x: Profile) => { setErr(""); api.profileUses(x.id).then((u) => { setUses(u); setDrop(x); }, (e) => setErr(message(e))); };
  if (p) return <ProfileDialog key="edit" initial={p} onClose={() => { setErr(""); setP(null); }} done={() => { setP(null); void load(); }} />;
  if (drop && uses?.count) return <UsedDialog name={drop.name} uses={uses} onClose={() => setDrop(null)} />;
  if (drop) return (
    <Modal key="drop" title={t("Delete the profile “{name}”?", { name: drop.name })} submit={t("Delete")} danger describe onClose={() => setDrop(null)} onSubmit={async () => { await api.deleteProfile(drop.id); setDrop(null); await load(); }}>
      <p>{t("Nothing uses it. This cannot be undone.")}</p>
    </Modal>
  );
  return (
    <Modal key="list" title={t("Credential profiles")} onClose={onClose} wide>
      {err && <p className="error" role="alert">{err}</p>}
      {!list.length && <p className="note">{t("No profiles yet")}. {t("A profile can be used by any number of sessions.")}</p>}
      <ul className="list">{list.map((x) => <li key={x.id}><span><b>{x.name}</b><small>{x.username || (managerOf(x.usernameRef) ?? t("ask when connecting"))}</small></span>
        <button type="button" aria-label={`${t("Edit…")}: ${x.name}`} onClick={() => { setErr(""); setP(x); }}>{t("Edit…")}</button><button type="button" aria-label={`${t("Delete")}: ${x.name}`} onClick={() => remove(x)}>{t("Delete")}</button></li>)}</ul>
      <button type="button" onClick={() => { setErr(""); setP(blank); }}>{t("New profile")}</button>
    </Modal>
  );
}

// ---- the rest ----
/** The address is typed; what is saved already is offered while typing. idle: what is offered before that. */
function useQuick(idle: Item[], connect: (q: Quick) => void, open: (i: Item) => void) {
  const [v, setV] = useState(""), [at, setAt] = useState<string | null>(null), [found, setFound] = useState<{ want: string; list: Item[] }>({ want: "", list: [] });
  const id = useId(), ul = useRef<HTMLUListElement>(null), q = parseQuick(v), want = q?.host ?? (holdsPassword(v) ? "" : v.trim());
  useEffect(() => {
    if (!want) return;
    let on = true;
    // An address can be connected to without them, so a search that fails says nothing.
    const wait = setTimeout(() => api.search(want).then((list) => { if (on) setFound({ want, list }); }, () => {}), 120);
    return () => { on = false; clearTimeout(wait); };
  }, [want]);
  // Until the search has answered, those of the last one that still fit are shown, so that the list does not blink.
  const ready = found.want === want, fits = (i: Item) => `${i.name}\n${i.host}`.toLowerCase().includes(want.toLowerCase());
  const { list, at: hit } = quickHits(want ? (ready ? found.list : found.list.filter(fits)) : idle, v), named = want && !ready ? -1 : hit, now = at === null ? named : list.findIndex((i) => i.id === at);
  const secret = holdsPassword(v), odd = !q && !secret && !!want && ready && !list.length;
  const go = async () => {
    if (now >= 0) return open(list[now]);
    // Enter may come before the search has answered, and a session with that name comes first.
    if (at === null && want && !ready) {
      const all = await api.search(want).catch(() => []), hit = quickHits(all, v);
      if (hit.at >= 0) return open(hit.list[0]);
      if (hit.several || !q) return setFound({ want, list: all });
    }
    if (q) connect(q);
  };
  useEffect(() => { ul.current?.querySelector("[aria-selected=true]")?.scrollIntoView({ block: "nearest" }); }, [now]);
  const key = (e: React.KeyboardEvent) => {
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    if (!step || !list.length || e.nativeEvent.isComposing) return;
    e.preventDefault();
    // Above the first one is what was typed. The session is kept, not its place, as the list can change under the mark.
    setAt(list[(now + 1 + step + list.length + 1) % (list.length + 1) - 1]?.id ?? "");
  };
  const write = (x: string) => { setV(x); setAt(null); };
  const help = !q && secret ? t("Leave the password out of the address. You are asked for it when you connect.") : odd ? t("Quick connect uses SSH. Write an address such as 10.0.0.5 or admin@10.0.0.5:22. For Telnet or a serial cable, make a new session.") : !want && now < 0 && t("Connects with SSH.");
  const field = { role: "combobox", "aria-expanded": !!q || list.length > 0, "aria-controls": id, "aria-autocomplete": "list" as const, "aria-activedescendant": now >= 0 ? `${id}-${now}` : q ? `${id}-typed` : undefined, autoComplete: "off", value: v, "aria-label": t("Address, or the name of a session"), onKeyDown: key, onChange: (e: React.ChangeEvent<HTMLInputElement>) => write(e.target.value), spellCheck: false, autoCapitalize: "off" };
  const hits = <ul ref={ul} id={id} role="listbox" aria-label={t("Saved sessions")} className="palette quick" hidden={!q && !list.length}>
    {/* What Enter does is always the marked row. */}
    {q && <li id={`${id}-typed`} role="option" aria-selected={now < 0} className="typed" onClick={() => connect(q)}><span>{t("Connect to {host} with SSH", { host: `${q.user && `${q.user}@`}${!q.port || q.port === 22 ? q.host : `${q.host.includes(":") ? `[${q.host}]` : q.host}:${q.port}`}` })}</span></li>}
    {list.map((x, i) => <li key={x.id} id={`${id}-${i}`} role="option" aria-selected={i === now} onClick={() => open(x)}><span>{x.name}</span>{x.host !== x.name && <small className="clip">{x.host}</small>}</li>)}</ul>;
  return { v, write, want, list, go, help, field, hits, ready: !!q || now >= 0 };
}

export function QuickDialog({ recent, onClose, onConnect, open }: { recent: Item[]; onClose: () => void; onConnect: (q: Quick) => void; open: (i: Item) => void }) {
  const x = useQuick(recent, (q) => { onClose(); onConnect(q); }, (i) => { onClose(); open(i); });
  return (
    <Modal title={t("Quick connect")} submit={t("Connect")} disabled={!x.ready} onClose={onClose} onSubmit={x.go}>
      <input data-first="" className="big" {...x.field} placeholder={t("10.0.0.5 or admin@10.0.0.5")} />
      <p className="note" role="status">{x.help}</p>
      {x.list.length > 0 && <p className="note">{x.want ? t("Saved sessions. Use the arrow keys to choose one.") : t("Used last. Use the arrow keys to choose one.")}</p>}
      {x.hits}
    </Modal>
  );
}

const NONE: Item[] = [];
/** The same on the start page: one line to write in, as in a terminal. */
export function Prompt({ onConnect, open }: { onConnect: (q: Quick) => void; open: (i: Item) => void }) {
  const x = useQuick(NONE, onConnect, open), box = useRef<HTMLInputElement>(null), [used, setUsed] = useState(false), shown = used && !!x.want;
  // Ready to write in, but never taken from something else that is used.
  useEffect(() => { if (!document.activeElement || document.activeElement === document.body) box.current?.focus({ preventScroll: true }); }, []);
  return (
    <form className="prompt" onFocus={() => setUsed(true)} onBlur={(e) => setUsed(e.currentTarget.contains(e.relatedTarget))} onSubmit={(e) => { e.preventDefault(); void x.go(); }}>
      <div className="line"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 6l6 6-6 6M13 18h7" /></svg><input ref={box} data-area="" {...x.field} aria-expanded={shown && x.field["aria-expanded"]} placeholder={t("Name or address")} onKeyDown={(e) => { if (e.key === "Escape" && x.v) { e.stopPropagation(); x.write(""); } else x.field.onKeyDown(e); }} /><button type="submit" className="primary" disabled={!x.ready}>{t("Connect")}</button></div>
      {shown && <div onMouseDown={(e) => e.preventDefault()}>{x.hits}</div>}
      <p className="note" role="status">{x.v.trim() ? x.help : t("Write the name of a saved session, or an address such as {example}.", { example: "admin@10.0.0.5" })}</p>
    </form>
  );
}

export function QuestionDialog({ q, name, reply }: { q: Question; /** What the terminal is called. */ name: string; reply: (ok: boolean, values?: string[], remember?: boolean) => void }) {
  const [keep, setKeep] = useState(false);
  const [v, setV] = useState<string[]>(() => (q.fields ?? [{}]).map(() => ""));
  const no = () => reply(false);
  // The question may come from a jump host, so the address is not left out.
  const whose = name && !q.host.includes(name) && <p className="note">{t("For the terminal {name}", { name: showHidden(name) })}</p>;
  if (q.kind === "auth") return (
    <Modal title={q.host ? t("Log in to {host}", { host: q.host }) : t("Log in")} submit={t("Log in")} onClose={no} onSubmit={() => reply(true, v, keep)}>
      {whose}
      {q.text && q.text !== q.fields?.[0]?.label && <p className="note pre">{q.text.split("\n").map(terr).join("\n")}</p>}
      {q.said && q.said !== q.fields?.[0]?.label && <p className="note pre">{t("The server says:")}{"\n"}{q.said}</p>}
      {q.fields?.map((f, i) => <Row key={i} label={t(f.label.replace(/:$/, ""))}><input data-first={i === 0 ? "" : undefined} required={f.required} type={f.echo ? "text" : "password"} autoComplete="off" value={v[i]} onChange={(e) => setV(v.map((x, k) => (k === i ? e.target.value : x)))} spellCheck={false} autoCapitalize="off" /></Row>)}
      {q.remember && <Row label={t("Remember until GeekTerm quits")} hint={t("Kept in memory only.")}><input type="checkbox" checked={keep} onChange={(e) => setKeep(e.target.checked)} /></Row>}
    </Modal>
  );
  if (q.kind === "unlock") return (
    <Modal title={t("Unlock {name}", { name: q.host })} submit={t("Unlock")} onClose={no} onSubmit={() => reply(true, v)}>
      <p className="note">{t("GeekTerm needs a password from it to log in. The master password goes to {name} on this computer, and never to a server.", { name: q.host.split(":")[0] })}</p>
      {q.text && <p className="error pre" role="alert">{q.text}</p>}
      <Row label={t("Master password")} hint={t("It locks itself again when it has not been used for a while; see Settings. The password is not saved.")}><input data-first="" type="password" autoComplete="off" value={v[0]} onChange={(e) => setV([e.target.value])} /></Row>
    </Modal>
  );
  const cert = q.certificate && <><p>{t("The server identifies itself with a certificate:")}</p>
    <dl><dt>{t("Issued to")}</dt><dd>{q.certificate.subject || "–"}</dd><dt>{t("Issued by")}</dt><dd>{q.certificate.issuer || "–"}</dd><dt>{t("Valid until")}</dt><dd>{q.certificate.until}</dd><dt>SHA-256</dt><dd className="mono">{q.certificate.sha256.replace(/(..)(?=.)/g, "$1:")}</dd></dl>
    {q.certificate.why && <p className="note">{t("This computer does not trust it by itself: {why}", { why: terr(q.certificate.why) })}</p>}</>;
  if (q.kind === "hostkey") return (
    <Modal title={t("Unknown host key")} submit={t("Trust and connect")} describe cancel={t("Disconnect")} onClose={no} onSubmit={() => reply(true)} wide>
      {whose}
      <p>{t("GeekTerm does not know {host} yet. The line below is the server's fingerprint. Ask whoever runs the server for it, or read it on the equipment itself, and check that they are the same. GeekTerm remembers it, and warns you if it changes.", { host: q.host })}</p>
      {cert}
      <p className="mono finger">{q.fingerprint}</p>
    </Modal>
  );
  return (
    <Modal title={t("The host key has changed")} submit={t("Replace key and connect")} describe danger disabled={v[0].trim() !== q.host} cancel={t("Disconnect")} onClose={no} onSubmit={() => reply(true, v)} wide>
      {whose}
      <p>{t("{host} presented a different key than last time. Someone may be intercepting the connection, or the device was replaced or reinstalled. Do not continue until you know which.", { host: q.host })}</p>
      <dl><dt>{t("Recorded")}</dt>{q.recorded?.map((r) => <dd key={r} className="mono">{r}</dd>)}<dt>{t("Presented")}</dt><dd className="mono">{q.fingerprint}</dd></dl>
      {cert}
      <Row label={t("Type {host} to replace the recorded key", { host: q.host })}><input value={v[0]} onChange={(e) => setV([e.target.value])} spellCheck={false} /></Row>
    </Modal>
  );
}
