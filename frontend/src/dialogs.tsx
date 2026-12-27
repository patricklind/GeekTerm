import { useEffect, useRef, useState } from "react";
import { api, message, type Effective, type Folder, type HostKey, type Info, type OPEntry, type OPField, type Preferences, type Profile, type Serial, type Session, type Settings } from "./api";
import { t } from "./i18n";
import { folderPaths, parseQuick, type Quick } from "./logic";
import type { Question } from "./term";
import { Modal, Row } from "./ui";

// ---- inheritable settings ----
type Set = (p: Partial<Settings>) => void;

function useInherited(folderId: string, fail: (e: unknown) => void) {
  const [e, set] = useState<Effective | null>(null);
  useEffect(() => { let live = true; api.inherited(folderId).then((x) => live && set(x), fail); return () => { live = false; }; }, [folderId]);
  return e;
}
function useProfiles(fail: (e: unknown) => void) {
  const [p, set] = useState<Profile[]>([]);
  useEffect(() => { api.profiles().then(set, fail); }, []);
  return p;
}

function inheritedText(e: Effective | null, key: keyof Settings, shown?: string) {
  if (!e) return "";
  const v = shown ?? String(e[key as keyof Effective] ?? "");
  const o = e.origin[key];
  return o && o !== "default" ? t("Inherited: {v} (from {o})", { v: v || t("none"), o }) : t("Inherited: {v}", { v: v || t("none") });
}
const num = (v: string) => (v.trim() === "" ? undefined : Number(v));

function BasicSettings({ s, set, inh, profiles, jumpName, login = true }: { login?: boolean; s: Settings; set: Set; inh: Effective | null; profiles: Profile[]; jumpName: string }) {
  const [jump, setJump] = useState("");
  const [hits, setHits] = useState<{ id: string; name: string; host: string }[]>([]);
  const [label, setLabel] = useState(jumpName);
  useEffect(() => setLabel(jumpName), [jumpName]);
  useEffect(() => { if (jump) api.search(jump).then((r) => setHits(r.filter((x) => x.protocol === "ssh").slice(0, 8)), () => {}); else setHits([]); }, [jump]);
  const prof = profiles.find((p) => p.id === inh?.credentialId)?.name;
  return <>
    {login && <><Row label={t("User name")}><input value={s.username ?? ""} placeholder={inheritedText(inh, "username", inh?.username || t("ask when connecting"))} onChange={(e) => set({ username: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row>
    <Row label={t("Credential profile")}>
      <select value={s.credentialId ?? "$inherit"} onChange={(e) => set({ credentialId: e.target.value === "$inherit" ? undefined : e.target.value })}>
        <option value="$inherit">{inheritedText(inh, "credentialId", prof ?? "")}</option><option value="">{t("None")}</option>
        {profiles.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
      </select>
    </Row></>}
    <Row label={t("Jump host")}>
      <select value={s.jumpHostId === undefined ? "$inherit" : s.jumpHostId === "" ? "" : "$set"} onChange={(e) => { const v = e.target.value; setJump(""); if (v === "$inherit") set({ jumpHostId: undefined }); else if (v === "") set({ jumpHostId: "" }); else setLabel(""), set({ jumpHostId: "?" }); }}>
        <option value="$inherit">{inh?.jumpHostId ? inheritedText(inh, "jumpHostId", "…") : t("Inherited: {v}", { v: t("none") })}</option><option value="">{t("None")}</option><option value="$set">{label || t("Select…")}</option>
      </select>
      {s.jumpHostId === "?" && <>
        <input value={jump} placeholder={t("Search sessions")} aria-label={t("Search sessions")} onChange={(e) => setJump(e.target.value)} spellCheck={false} />
        {hits.length > 0 && <div className="pick">{hits.map((h) => <button type="button" key={h.id} onClick={() => { setLabel(h.name); setJump(""); set({ jumpHostId: h.id }); }}>{h.name} <em>{h.host}</em></button>)}</div>}
      </>}
    </Row>
  </>;
}

function Tri({ label, k, s, set, inh }: { label: string; k: "logEnabled" | "agentForwarding"; s: Settings; set: Set; inh: Effective | null }) {
  const v = s[k];
  return <Row label={label}><select value={v === undefined ? "" : String(v)} onChange={(e) => set({ [k]: e.target.value === "" ? undefined : e.target.value === "true" })}>
    <option value="">{inheritedText(inh, k, inh?.[k] ? t("On") : t("Off"))}</option><option value="true">{t("On")}</option><option value="false">{t("Off")}</option></select></Row>;
}

function AdvancedSettings({ s, set, inh, port, ssh = true }: { ssh?: boolean; s: Settings; set: Set; inh: Effective | null; port?: boolean }) {
  return <>
    {port && <Row label={t("Port")}><input type="number" min={1} max={65535} value={s.port ?? ""} placeholder={inheritedText(inh, "port")} onChange={(e) => set({ port: num(e.target.value) })} /></Row>}
    {ssh && <Row label={t("Keepalive (seconds)")}><input type="number" min={0} max={3600} value={s.keepaliveSec ?? ""} placeholder={inheritedText(inh, "keepaliveSec")} onChange={(e) => set({ keepaliveSec: num(e.target.value) })} /></Row>}
    <Row label={t("Connect timeout (seconds)")}><input type="number" min={1} max={600} value={s.connectTimeoutSec ?? ""} placeholder={inheritedText(inh, "connectTimeoutSec")} onChange={(e) => set({ connectTimeoutSec: num(e.target.value) })} /></Row>
    <Row label={t("Terminal type")}><input list="termtypes" value={s.termType ?? ""} placeholder={inheritedText(inh, "termType")} onChange={(e) => set({ termType: e.target.value || undefined })} spellCheck={false} />
      <datalist id="termtypes">{["xterm-256color", "xterm", "vt100", "vt220", "linux"].map((x) => <option key={x} value={x} />)}</datalist></Row>
    <Tri label={t("Log session to file")} k="logEnabled" s={s} set={set} inh={inh} />
    {ssh && <Tri label={t("Forward SSH agent")} k="agentForwarding" s={s} set={set} inh={inh} />}
  </>;
}

const PROXY = String.raw`(socks5|socks4|https?)://[^\s\/@?#]+/?`;
function ProxySettings({ s, set, inh, profiles, note }: { note?: string; s: Settings; set: Set; inh: Effective | null; profiles: Profile[] }) {
  const mode = s.proxy === undefined ? "$inherit" : s.proxy === "" ? "" : "$set";
  return <>
    <Row label={t("Proxy")} hint={mode === "$set" ? note : undefined}>
      <select value={mode} onChange={(e) => { const v = e.target.value; set(v === "$inherit" ? { proxy: undefined, proxyCredentialId: undefined } : v === "" ? { proxy: "", proxyCredentialId: undefined } : { proxy: "socks5://" }); }}>
        <option value="$inherit">{inheritedText(inh, "proxy")}</option><option value="">{t("None")}</option><option value="$set">{t("Use a proxy")}</option>
      </select>
      {mode === "$set" && <input className="mono" required pattern={PROXY} title="socks5://, socks4://, http://, https://" aria-label={t("Proxy address")} value={s.proxy} placeholder="socks5://proxy.example:1080" onChange={(e) => set({ proxy: e.target.value.trim().replace(/^\w+:/, (x) => x.toLowerCase()) || "socks5://" })} spellCheck={false} autoCapitalize="off" />}
    </Row>
    {mode === "$set" && <Row label={t("Login to the proxy")} hint={/^https:/.test(s.proxy!) ? undefined : t("Only an https:// proxy encrypts the login.")}>
      <select value={s.proxyCredentialId ?? ""} onChange={(e) => set({ proxyCredentialId: e.target.value || undefined })}><option value="">{t("Ask if needed")}</option>{profiles.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select>
    </Row>}
  </>;
}

const BAUDS = [300, 1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600];
function SerialSettings({ x, up, set }: { x: Session; up: (p: Partial<Session>) => void; set: Set }) {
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
  </>;
}
const PARITY: Record<string, string> = { none: "No parity", odd: "Odd", even: "Even", mark: "Mark", space: "Space" };

function useJumpName(id?: string) {
  const [n, set] = useState("");
  useEffect(() => { if (id && id !== "?") api.session(id).then((s) => set(s.name), () => set("?")); else set(""); }, [id]);
  return n;
}
const checkJump = (s: Settings) => { if (s.jumpHostId === "?") throw new Error(`${t("Jump host")}: ${t("Select…")}`); };

const META = ["platform", "site", "environment", "rack", "vrf"] as const;
const META_LABEL = { platform: "Platform", site: "Site", environment: "Environment", rack: "Rack", vrf: "VRF" };

export function SessionDialog({ initial, folders, onClose }: { initial: Session; folders: Folder[]; onClose: () => void }) {
  const [x, setX] = useState(initial);
  const [tab, setTab] = useState(0);
  const [tags, setTags] = useState(initial.tags.join(", "));
  const [err, setErr] = useState(""), fail = (e: unknown) => setErr(message(e));
  const inh = useInherited(x.folderId, fail), profiles = useProfiles(fail), jump = useJumpName(x.settings.jumpHostId);
  const up = (p: Partial<Session>) => setX({ ...x, ...p });
  const set: Set = (p) => up({ settings: { ...x.settings, ...p } });
  const ssh = x.protocol === "ssh", plain = x.protocol === "telnet" || x.protocol === "tcp", net = ssh || plain, serial = x.protocol === "serial";
  // Each kind keeps its own address, so passing "Serial" in the list loses nothing.
  const otherHost = useRef("");
  const setProtocol = (protocol: string) => {
    if ((protocol === "serial") === serial) return up({ protocol });
    up({ protocol, host: otherHost.current });
    otherHost.current = x.host;
  };
  const viaJump = net && (x.settings.jumpHostId ?? inh?.jumpHostId) ? t("This session also uses a jump host. Set the proxy on the first jump host instead.") : undefined;
  const save = async () => {
    if (net) checkJump(x.settings);
    await api.saveSession({ ...x, tags: tags.split(",").map((s) => s.trim()).filter(Boolean), meta: Object.fromEntries(Object.entries(x.meta).filter(([, v]) => v)),
      settings: { ...x.settings, forwards: x.settings.forwards?.map((f) => f.trim()).filter(Boolean) } });
    onClose();
  };
  const tabs = [t("Connection"), t("Details"), ...(net || serial ? [t("Advanced")] : [])];
  return (
    <Modal title={x.id ? t("Edit session") : t("New session")} onClose={onClose} onSubmit={save} wide>
      {err && <p className="error" role="alert">{err}</p>}
      <div className="tabs" role="tablist">{tabs.map((n, i) => <button type="button" role="tab" aria-selected={tab === i} key={n} onClick={() => setTab(i)}>{n}</button>)}</div>
      {tab === 0 && <>
        <Row label={t("Protocol")}><select value={x.protocol} onChange={(e) => setProtocol(e.target.value)}><option value="ssh">SSH2</option><option value="telnet">Telnet</option><option value="tcp">{t("Raw TCP")}</option><option value="serial">{t("Serial console")}</option><option value="local">{t("Local terminal")}</option></select></Row>
        {plain && <Row label={t("Allow without encryption")} hint={t("Everything, passwords included, can be read and changed by others on the network. Use SSH if the equipment has it.")}><input type="checkbox" required checked={!!x.settings.allowPlaintext} onChange={(e) => set({ allowPlaintext: e.target.checked })} /></Row>}
        {net && <Row label={t("Host")}><div className="split"><input data-first="" required value={x.host} onChange={(e) => up({ host: e.target.value })} spellCheck={false} autoCapitalize="off" />
          <input type="number" min={1} max={65535} aria-label={t("Port")} value={x.settings.port ?? ""} required={x.protocol === "tcp"} placeholder={plain ? (x.protocol === "telnet" ? "23" : "") : String(inh?.port ?? 22)} onChange={(e) => set({ port: num(e.target.value) })} /></div></Row>}
        {serial && <SerialSettings x={x} up={up} set={set} />}
        <Row label={t("Name")}><input value={x.name} placeholder={x.host} required={!net && !serial} onChange={(e) => up({ name: e.target.value })} spellCheck={false} /></Row>
        <Row label={t("Folder")}><select value={x.folderId} onChange={(e) => up({ folderId: e.target.value })}><option value="">{t("(top level)")}</option>{folderPaths(folders).map((f) => <option key={f.id} value={f.id}>{f.path}</option>)}</select></Row>
        {net && <BasicSettings login={ssh} s={x.settings} set={set} inh={inh} profiles={profiles} jumpName={jump} />}
      </>}
      {tab === 1 && <>
        <Row label={t("Description")}><textarea rows={3} value={x.description} onChange={(e) => up({ description: e.target.value })} /></Row>
        <Row label={t("Tags")}><input value={tags} placeholder={t("comma separated")} onChange={(e) => setTags(e.target.value)} /></Row>
        {META.map((k) => <Row key={k} label={t(META_LABEL[k])}><input value={x.meta[k] ?? ""} onChange={(e) => up({ meta: { ...x.meta, [k]: e.target.value } })} /></Row>)}
      </>}
      {tab === 2 && serial && <Tri label={t("Log session to file")} k="logEnabled" s={x.settings} set={set} inh={inh} />}
      {tab === 2 && net && <>
        {!x.settings.proxyCommand && <ProxySettings s={x.settings} set={set} inh={inh} profiles={profiles} note={viaJump} />}
        {!x.settings.proxy && <Row label={t("Proxy command")} hint={(x.settings.proxyCommand && viaJump) || t("A program on this computer that makes the connection. %h is the host and %p the port. It runs without a shell. Do not write passwords here.")}><input className="mono" value={x.settings.proxyCommand ?? ""} placeholder="cloudflared access ssh --hostname %h" onChange={(e) => set({ proxyCommand: e.target.value || undefined })} spellCheck={false} autoCapitalize="off" /></Row>}
      </>}
      {tab === 2 && plain && <AdvancedSettings ssh={false} s={x.settings} set={set} inh={inh} />}
      {tab === 2 && ssh && <>
        <AdvancedSettings s={x.settings} set={set} inh={inh} />
        <Row label={t("Port forwards")} hint={t("One per line: L port:host:port, R port:host:port or D port")}><textarea rows={3} className="mono" value={(x.settings.forwards ?? []).join("\n")} onChange={(e) => set({ forwards: e.target.value ? e.target.value.split("\n") : undefined })} spellCheck={false} /></Row>
        <Row label={t("Allow legacy algorithms")} hint={t("Enables SHA-1 and other broken cryptography for this session only. Use it for equipment that cannot be upgraded.")}><input type="checkbox" checked={!!x.settings.legacyAlgorithms} onChange={(e) => set({ legacyAlgorithms: e.target.checked })} /></Row>
      </>}
    </Modal>
  );
}

export function FolderDialog({ initial, folders, onClose }: { initial: Folder; folders: Folder[]; onClose: () => void }) {
  const [f, setF] = useState(initial);
  const [err, setErr] = useState(""), fail = (e: unknown) => setErr(message(e));
  const inh = useInherited(f.parentId, fail), profiles = useProfiles(fail), jump = useJumpName(f.settings.jumpHostId);
  const set: Set = (p) => setF({ ...f, settings: { ...f.settings, ...p } });
  return (
    <Modal title={f.id ? t("Edit folder") : t("New folder")} onClose={onClose} onSubmit={async () => { checkJump(f.settings); await api.saveFolder(f); onClose(); }} wide>
      {err && <p className="error" role="alert">{err}</p>}
      <Row label={t("Name")}><input data-first="" required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></Row>
      <Row label={t("Folder")}><select value={f.parentId} onChange={(e) => setF({ ...f, parentId: e.target.value })}><option value="">{t("(top level)")}</option>{folderPaths(folders).filter((x) => x.id !== f.id).map((x) => <option key={x.id} value={x.id}>{x.path}</option>)}</select></Row>
      <p className="note">{t("Sessions in this folder inherit these settings.")}</p>
      <BasicSettings s={f.settings} set={set} inh={inh} profiles={profiles} jumpName={jump} />
      <ProxySettings s={f.settings} set={set} inh={inh} profiles={profiles} />
      <AdvancedSettings s={f.settings} set={set} inh={inh} port />
    </Modal>
  );
}

// ---- credentials ----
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
  if (err) return <small className="error" role="alert">{err} <button type="button" onClick={start}>{t("Try again")}</button></small>;
  if (!vaults) return <small>{t("Loading…")}</small>;
  const opt = (l: OPEntry[]) => [...l].sort((a, b) => a.label.localeCompare(b.label)).map((x) => <option key={x.id} value={x.id}>{x.label}</option>);
  return <>
    <select aria-label={t("Vault")} value={vault} onChange={(e) => { setVault(e.target.value); setItem(""); setFields(null); setItems(null); latest.current++; if (e.target.value) ask(api.opItems(e.target.value), setItems); }}><option value="">{t("Vault")}…</option>{opt(vaults)}</select>
    {vault && <select aria-label={t("Item")} value={item} disabled={!items} onChange={(e) => { setItem(e.target.value); setFields(null); latest.current++; if (e.target.value) ask(api.opFields(vault, e.target.value), setFields); }}><option value="">{items ? `${t("Item")}…` : t("Loading…")}</option>{items && opt(items)}</select>}
    {item && <select aria-label={t("Field")} value="" disabled={!fields} onChange={(e) => { const f = fields![Number(e.target.value)]; onPick(f.ref, `${items?.find((x) => x.id === item)?.label} › ${f.label}`); }}><option value="">{fields ? `${t("Field")}…` : t("Loading…")}</option>{fields?.map((f, i) => <option key={f.ref} value={i}>{f.label}</option>)}</select>}
  </>;
}

/** Edits a reference. A typed secret goes straight to the keychain and is never kept here. */
function RefField({ label, quiet, value, onChange, keychain, none }: { label: string; quiet?: boolean; value: string; onChange: (v: string) => void; keychain?: boolean; none: string }) {
  const [mode, setMode] = useState(value.startsWith("op://") ? "op" : value.startsWith("keychain://") ? "kc" : "");
  const [pick, setPick] = useState(false), [secret, setSecret] = useState(""), [shown, setShown] = useState(""), [err, setErr] = useState("");
  const store = () => api.storeInKeychain(secret).then((ref) => { setSecret(""); setErr(""); onChange(ref); }, (e) => setErr(message(e)));
  return (
    <div className="field"><span>{!quiet && label}</span><div>
      <select aria-label={label} value={mode} onChange={(e) => { setMode(e.target.value); onChange(""); setPick(e.target.value === "op"); setShown(""); }}>
        <option value="">{none}</option><option value="op">{t("From 1Password")}</option>{keychain && <option value="kc">{t("In the system keychain")}</option>}
      </select>
      {mode === "op" && <>
        {pick && !value ? <OPPicker onPick={(r, l) => { onChange(r); setShown(l); setPick(false); }} /> : <button type="button" onClick={() => { onChange(""); setPick(true); }}>{t("Change")}</button>}
        {shown && <small>{shown}</small>}
        <input className="mono" aria-label={`${label}: op://`} placeholder="op://vault/item/field" value={value} onChange={(e) => onChange(e.target.value)} spellCheck={false} />
      </>}
      {mode === "kc" && (value ? <small>{t("Saved in the keychain")} <button type="button" onClick={() => onChange("")}>{t("Change")}</button></small>
        : <div className="split wideleft"><input type="password" aria-label={label} autoComplete="off" value={secret} onChange={(e) => setSecret(e.target.value)}
          // The profile cannot be saved while this shows, or the password typed here would be lost.
          ref={(el) => el?.setCustomValidity(t("Choose “Save in keychain” first."))}
          onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); if (secret) void store(); } }} /><button type="button" disabled={!secret} onClick={store}>{t("Save in keychain")}</button></div>)}
      {err && <small className="error" role="alert">{err}</small>}
    </div></div>
  );
}

const blank: Profile = { id: "", name: "", username: "", usernameRef: "", passwordRef: "", otpRef: "", keyPath: "", passphraseRef: "", agentSocket: "system" };

export function CredentialsDialog({ onClose }: { onClose: () => void }) {
  const [list, setList] = useState<Profile[]>([]), [p, setP] = useState<Profile | null>(null), [err, setErr] = useState("");
  const load = () => api.profiles().then(setList, (e) => setErr(message(e)));
  useEffect(() => { void load(); }, []);
  if (p) {
    const up = (x: Partial<Profile>) => setP({ ...p, ...x });
    return (
      <Modal key="edit" title={p.id ? t("Edit profile") : t("New profile")} wide onClose={() => { setErr(""); setP(null); }} onSubmit={async () => { await api.saveProfile(p); setP(null); await load(); }}>
        {err && <p className="error" role="alert">{err}</p>}
        <Row label={t("Name")}><input data-first="" required value={p.name} onChange={(e) => up({ name: e.target.value })} /></Row>
        <Row label={t("User name")}><input value={p.username} disabled={!!p.usernameRef} onChange={(e) => up({ username: e.target.value })} spellCheck={false} autoCapitalize="off" /></Row>
        {!p.username && <RefField label={t("User name")} quiet none={t("Ask when connecting")} value={p.usernameRef} onChange={(usernameRef) => up({ usernameRef })} />}
        <RefField label={t("Password")} none={t("Ask when connecting")} keychain value={p.passwordRef} onChange={(passwordRef) => up({ passwordRef })} />
        <RefField label={t("One-time code")} none={t("Ask when connecting")} value={p.otpRef} onChange={(otpRef) => up({ otpRef })} />
        <Row label={t("SSH agent")}><select value={p.agentSocket} onChange={(e) => up({ agentSocket: e.target.value })}><option value="system">{t("System agent")}</option><option value="1password">{t("1Password agent")}</option><option value="none">{t("Do not use an agent")}</option>{!["system", "1password", "none"].includes(p.agentSocket) && <option>{p.agentSocket}</option>}</select></Row>
        <div className="field"><span>{t("Private key file")}</span><div className="split wideleft"><input aria-label={t("Private key file")} value={p.keyPath} placeholder="~/.ssh/id_ed25519" onChange={(e) => up({ keyPath: e.target.value })} spellCheck={false} /><button type="button" onClick={() => api.pickKeyFile().then((f) => { setErr(""); if (f) up({ keyPath: f }); }, (e) => setErr(message(e)))}>{t("Choose…")}</button></div></div>
        {p.keyPath && <RefField label={t("Passphrase")} none={t("Ask when connecting")} keychain value={p.passphraseRef} onChange={(passphraseRef) => up({ passphraseRef })} />}
        <p className="note">{t("Only references are stored. The password is fetched when you connect.")}</p>
      </Modal>
    );
  }
  return (
    <Modal key="list" title={t("Credential profiles")} onClose={onClose} wide>
      {err && <p className="error" role="alert">{err}</p>}
      {!list.length && <p className="note">{t("No profiles yet")}. {t("A profile can be used by any number of sessions.")}</p>}
      <ul className="list">{list.map((x) => <li key={x.id}><span><b>{x.name}</b><small>{x.username || (x.usernameRef ? "1Password" : t("ask when connecting"))}</small></span>
        <button type="button" onClick={() => { setErr(""); setP(x); }}>{t("Edit…")}</button><button type="button" onClick={() => api.deleteProfile(x.id).then(() => { setErr(""); return load(); }, (e) => setErr(message(e)))}>{t("Delete")}</button></li>)}</ul>
      <button type="button" onClick={() => { setErr(""); setP(blank); }}>{t("New profile")}</button>
    </Modal>
  );
}

// ---- the rest ----
export function HostKeysDialog({ onClose }: { onClose: () => void }) {
  const [list, setList] = useState<HostKey[] | null>(null), [err, setErr] = useState("");
  const load = () => api.hostKeys().then(setList, (e) => setErr(message(e)));
  useEffect(() => { void load(); }, []);
  return (
    <Modal title={t("Host keys")} onClose={onClose} wide>
      {err && <p className="error" role="alert">{err}</p>}
      {list?.length === 0 && <p className="note">{t("No host keys saved")}</p>}
      <ul className="list">{list?.map((k) => <li key={k.host + k.type}><span><b>{k.host}</b><small className="mono">{k.type} {k.fingerprint}</small></span><button type="button" onClick={() => api.forgetHostKey(k.host).then(load, (e) => setErr(message(e)))}>{t("Forget")}</button></li>)}</ul>
      <p className="note">{t("Keys in ~/.ssh/known_hosts are also used, but are not shown or changed here.")}</p>
    </Modal>
  );
}

export function SettingsDialog({ prefs, onClose }: { prefs: Preferences; onClose: () => void }) {
  const [p, setP] = useState(prefs), [info, setInfo] = useState<Info | null>(null);
  useEffect(() => { api.info().then(setInfo, () => {}); }, []);
  const up = (x: Partial<Preferences>) => setP({ ...p, ...x });
  return (
    <Modal title={t("Settings")} onClose={onClose} onSubmit={async () => { await api.savePreferences(p); onClose(); }}>
      <Row label={t("Theme")}><select value={p.theme} onChange={(e) => up({ theme: e.target.value as Preferences["theme"] })}><option value="system">{t("Follow the system")}</option><option value="dark">{t("Dark")}</option><option value="light">{t("Light")}</option></select></Row>
      <Row label={t("Language")}><select value={p.language} onChange={(e) => up({ language: e.target.value as Preferences["language"] })}><option value="da">Dansk</option><option value="en">English</option></select></Row>
      <Row label={t("Terminal font")}><input value={p.fontFamily} placeholder="SF Mono / Menlo / Consolas" onChange={(e) => up({ fontFamily: e.target.value })} spellCheck={false} /></Row>
      <Row label={t("Font size")}><input type="number" min={6} max={72} value={p.fontSize} onChange={(e) => up({ fontSize: Number(e.target.value) })} /></Row>
      <Row label={t("Scrollback lines")}><input type="number" min={0} max={1000000} value={p.scrollback} onChange={(e) => up({ scrollback: Number(e.target.value) })} /></Row>
      <Row label={t("At start")}><select value={p.restore} onChange={(e) => up({ restore: e.target.value as Preferences["restore"] })}><option value="tabs">{t("Bring back tabs, connect with Enter")}</option><option value="connect">{t("Bring back tabs and connect")}</option><option value="off">{t("Start empty")}</option></select></Row>
      <Row label={t("Reconnect by itself")} hint={t("When the network was lost. Never after a refused login.")}><input type="checkbox" checked={p.reconnect} onChange={(e) => up({ reconnect: e.target.checked })} /></Row>
      <Row label={t("Copy when text is selected")}><input type="checkbox" checked={p.copySelect} onChange={(e) => up({ copySelect: e.target.checked })} /></Row>
      <Row label={t("Support screen readers")} hint={t("Lets a screen reader read the terminal. Uses more power.")}><input type="checkbox" checked={p.screenReader} onChange={(e) => up({ screenReader: e.target.checked })} /></Row>
      {info && <p className="note">GeekTerm {info.version} · {info.os}/{info.arch}<br />{t("Data folder")}: <span className="mono">{info.dataDir}</span></p>}
    </Modal>
  );
}

export function QuickDialog({ onClose, onConnect }: { onClose: () => void; onConnect: (q: Quick) => void }) {
  const [v, setV] = useState("");
  const q = parseQuick(v);
  return (
    <Modal title={t("Quick connect")} submit={t("Connect")} disabled={!q} onClose={onClose} onSubmit={() => { onClose(); onConnect(q!); }}>
      <input data-first="" className="big" value={v} aria-label={t("Host, user@host or host:port")} placeholder={t("Host, user@host or host:port")} onChange={(e) => setV(e.target.value)} spellCheck={false} autoCapitalize="off" />
    </Modal>
  );
}

export function QuestionDialog({ q, reply }: { q: Question; reply: (ok: boolean, values?: string[]) => void }) {
  const [v, setV] = useState<string[]>(() => (q.fields ?? [{}]).map(() => ""));
  const no = () => reply(false);
  if (q.kind === "auth") return (
    <Modal title={t("Log in to {host}", { host: q.host })} submit={t("Log in")} onClose={no} onSubmit={() => reply(true, v)}>
      {q.text && q.text !== q.fields?.[0]?.label && <p className="note pre">{q.text}</p>}
      {q.fields?.map((f, i) => <Row key={i} label={t(f.label.replace(/:$/, ""))}><input data-first={i === 0 ? "" : undefined} type={f.echo ? "text" : "password"} autoComplete="off" value={v[i]} onChange={(e) => setV(v.map((x, k) => (k === i ? e.target.value : x)))} spellCheck={false} autoCapitalize="off" /></Row>)}
    </Modal>
  );
  if (q.kind === "hostkey") return (
    <Modal title={t("Unknown host key")} submit={t("Trust and connect")} cancel={t("Disconnect")} onClose={no} onSubmit={() => reply(true)} wide>
      <p>{t("You are connecting to {host} for the first time. Compare the fingerprint with one you trust.", { host: q.host })}</p>
      <p className="mono finger">{q.fingerprint}</p>
    </Modal>
  );
  return (
    <Modal title={t("The host key has changed")} submit={t("Replace key and connect")} danger disabled={v[0].trim() !== q.host} cancel={t("Disconnect")} onClose={no} onSubmit={() => reply(true, v)} wide>
      <p>{t("{host} presented a different key than last time. Someone may be intercepting the connection, or the device was replaced or reinstalled. Do not continue until you know which.", { host: q.host })}</p>
      <dl><dt>{t("Recorded")}</dt>{q.recorded?.map((r) => <dd key={r} className="mono">{r}</dd>)}<dt>{t("Presented")}</dt><dd className="mono">{q.fingerprint}</dd></dl>
      <Row label={t("Type {host} to replace the recorded key", { host: q.host })}><input value={v[0]} onChange={(e) => setV([e.target.value])} spellCheck={false} /></Row>
    </Modal>
  );
}
