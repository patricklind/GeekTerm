// Equipment from NetBox and LibreNMS, and consoles from GNS3, EVE-NG and Cisco
// Modeling Labs, as sessions. GeekTerm only reads there.
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, message, type Inventory, type InventoryPreview, type LabRefresh, type Profile } from "./api";
import { RefField } from "./dialogs";
import { locale, t, terr } from "./i18n";
import { Modal, Row } from "./ui";

const NONE: Inventory = { id: "", kind: "", name: "NetBox", url: "https://", tokenRef: "", pin: "", filter: "status=active", machines: false, group: "site", byName: false, credentialId: "", folderId: "", user: "", plain: false };
const SHOWN = 300; // rows drawn at once

export function InventoryDialog({ onClose, done }: { onClose: () => void; done: (n: number) => void }) {
  const [list, setList] = useState<Inventory[] | null>(null), [edit, setEdit] = useState<Inventory | null>(null), [drop, setDrop] = useState<Inventory | null>(null), [get, setGet] = useState<Inventory | null>(null), [err, setErr] = useState("");
  const load = async () => { setList(await api.inventories()); setErr(""); };
  const fail = (e: unknown) => setErr(message(e));
  useEffect(() => { load().catch(fail); }, []);
  if (drop) return (
    <Modal key="drop" title={t("Delete the source “{name}”?", { name: drop.name })} submit={t("Delete")} danger describe onClose={() => setDrop(null)} onSubmit={async () => { await api.deleteInventory(drop.id); await load(); setDrop(null); }}>
      <p>{t("The sessions that were made from it stay.")}</p>
    </Modal>
  );
  if (edit) return <Editor first={edit} onClose={() => setEdit(null)} done={async (x) => { await load(); setEdit(null); if (!edit.id) setGet(x); }} />;
  if (get) return <Fetched x={get} onClose={() => { setGet(null); load().catch(fail); }} done={(n) => { onClose(); done(n); }} />;
  return (
    <Modal key="list" title={t("Equipment from servers and labs")} onClose={onClose} wide>
      {err && <p className="error" role="alert">{err}</p>}
      <p className="note">{t("GeekTerm asks the server which equipment there is, and makes sessions of what you choose. It only reads, and only when you ask it to.")}</p>
      <ul className="list">{list?.map((x) => <li key={x.id}><span><b>{x.name}</b><small className="mono">{brand(x)} · {x.url}{x.filter && ` · ${x.filter}`}</small></span>
        <button type="button" className="primary" aria-label={`${t("Fetch…")}: ${x.name}`} onClick={() => { setErr(""); setGet(x); }}>{t("Fetch…")}</button><button type="button" aria-label={`${t("Edit…")}: ${x.name}`} onClick={() => { setErr(""); setEdit(x); }}>{t("Edit…")}</button><button type="button" aria-label={`${t("Delete")}: ${x.name}`} onClick={() => { setErr(""); setDrop(x); }}>{t("Delete")}</button></li>)}</ul>
      <button type="button" data-first="" onClick={() => { setErr(""); setEdit(NONE); }}>{t("Add a server")}</button>
    </Modal>
  );
}

const BRANDS: Record<Inventory["kind"], string> = { "": "NetBox", librenms: "LibreNMS", gns3: "GNS3", eveng: "EVE-NG", cml: "Cisco Modeling Labs" };
const EXAMPLES: Record<Inventory["kind"], string> = { "": "https://netbox.example.com", librenms: "https://librenms.example.com", gns3: "http" + "://gns3.example.com:3080", eveng: "https://eve.example.com", cml: "https://cml.example.com" };
const brand = (x: { kind: Inventory["kind"] }) => BRANDS[x.kind];
const isLab = (x: { kind: Inventory["kind"] }) => x.kind === "gns3" || x.kind === "eveng" || x.kind === "cml";
// The server decides; this is only to ask at the right time.
const open = (u: string) => { try { const a = new URL(u.trim()); return a.protocol === "http:" && !/^(localhost|127\.\d+\.\d+\.\d+|\[::1\])$/.test(a.hostname); } catch { return false; } };
const server = (u: string) => { try { return new URL(u.trim()).origin; } catch { return ""; } };

const labNote = (kind: Inventory["kind"]) => kind === "gns3" ? t("GeekTerm reads the projects that are open and makes a session for each text console. It changes nothing. The consoles use Telnet.")
  : kind === "eveng" ? t("GeekTerm makes a session for each text console that runs. EVE-NG lets a user be logged in at one place only, so its page in the browser is logged out. Make a user for GeekTerm to avoid that. The consoles use Telnet.")
  : t("GeekTerm makes a session for each console. They go through the server with SSH, so choose a credential profile with the same user name and password below.");

function Editor({ first, done, onClose }: { first: Inventory; done: (x: Inventory) => Promise<void>; onClose: () => void }) {
  const [x, setX] = useState(first), [profiles, setProfiles] = useState<Profile[]>([]), [err, setErr] = useState("");
  const [follow, setFollow] = useState(false), moved = !!x.id && !!x.tokenRef && x.tokenRef === first.tokenRef && !!server(x.url) && server(x.url) !== server(first.url);
  const nms = x.kind === "librenms", lab = isLab(x), plain = lab && open(x.url), pass = x.kind === "eveng" || (lab && !!x.user), up = (p: Partial<Inventory>) => setX((o) => ({ ...o, ...p }));
  useEffect(() => { api.profiles().then(setProfiles, (e) => setErr(message(e))); }, []);
  return (
    <Modal key="edit" title={x.id ? t("Edit the source") : t("Add a server")} submit={x.id ? t("Save") : t("Save and fetch")} guard wide onClose={onClose} onSubmit={async () => done(await api.saveInventory(x, first, moved && follow))}>
      {err && <p className="error" role="alert">{err}</p>}
      <Row label={t("Kind of server")}><select data-first="" disabled={!!x.id} value={x.kind} onChange={(e) => { const kind = e.target.value as Inventory["kind"]; up({ kind, name: x.name === brand(x) ? brand({ kind }) : x.name, filter: isLab({ kind }) ? "" : "status=active", plain: false }); }}>{(Object.keys(BRANDS) as Inventory["kind"][]).map((k) => <option key={k} value={k}>{BRANDS[k]}</option>)}</select></Row>
      <Row label={t("Name")} hint={x.folderId ? undefined : t("The folder with the sessions gets this name.")}><input required maxLength={64} value={x.name} onChange={(e) => up({ name: e.target.value })} /></Row>
      <Row label={t("Address")}><input className="mono" required value={x.url} placeholder={EXAMPLES[x.kind]} onChange={(e) => { up({ url: e.target.value, plain: x.plain && server(e.target.value) === server(x.url) }); setFollow(false); }} spellCheck={false} autoCapitalize="off" /></Row>
      {plain && <Row label={t("Allow without encryption")} hint={t("The login and all that is read can be seen by others on the network. Use https:// if the server has it.")}><input type="checkbox" required checked={x.plain} onChange={(e) => up({ plain: e.target.checked })} /></Row>}
      {lab && <Row label={t("User name")} hint={x.kind === "eveng" ? undefined : t("Leave it empty to use a token instead of a password.")}><input required={x.kind === "eveng"} value={x.user} maxLength={256} onChange={(e) => up({ user: e.target.value })} spellCheck={false} autoCapitalize="off" autoComplete="off" /></Row>}
      {moved && <Row label={t("Send the token to {host}, which is another server than before", { host: server(x.url) })}><input type="checkbox" required checked={follow} onChange={(e) => setFollow(e.target.checked)} /></Row>}
      <RefField label={pass ? t("Password") : t("API token")} none={pass ? t("No password") : t("No token")} keychain value={x.tokenRef} onChange={(tokenRef) => up({ tokenRef })} />
      <p className="note">{lab ? labNote(x.kind) : nms ? t("Make the token in LibreNMS for a user that may only read. GeekTerm saves only where the token is.") : t("Make the token in NetBox, without permission to write. GeekTerm saves only where the token is.")}</p>
      <Row label={lab ? t("Only labs with") : t("Only equipment with")} hint={lab ? t("A part of the name of the lab. Empty fetches all of them.") : nms ? t("Such as status=active&location=Copenhagen. It can use {list}. Empty fetches everything.", { list: "status, location, hostname, display, sysName, os, type, hardware, version, features" }) : t("As in the address of the list in NetBox, such as status=active&site=cph. Empty fetches everything.")}><input className="mono" value={x.filter} maxLength={1000} onChange={(e) => up({ filter: e.target.value })} spellCheck={false} autoCapitalize="off" /></Row>
      {!nms && !lab && <Row label={t("Virtual machines too")}><input type="checkbox" checked={x.machines} onChange={(e) => up({ machines: e.target.checked })} /></Row>}
      <Row label={t("Folders")}><select value={x.group} onChange={(e) => up({ group: e.target.value as Inventory["group"] })}><option value="site">{lab ? t("One for each lab") : nms ? t("One for each location") : t("One for each site")}</option><option value="role">{nms || lab ? t("One for each type") : t("One for each role")}</option><option value="">{t("All in one folder")}</option></select></Row>
      {!lab && <Row label={t("Connect to")}><select value={x.byName ? "name" : "address"} onChange={(e) => up({ byName: e.target.value === "name" })}><option value="address">{t("The primary address")}</option><option value="name">{t("The name of the equipment")}</option></select></Row>}
      <Row label={t("Credential profile")} hint={x.folderId ? t("Used if the folder has to be made again. Change it on the folder instead.") : t("Set on the folder, so that every session in it uses it.")}><select value={x.credentialId} onChange={(e) => up({ credentialId: e.target.value })}><option value="">{t("None")}</option>{x.credentialId && !profiles.some((p) => p.id === x.credentialId) && <option value={x.credentialId}>?</option>}{profiles.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></Row>
      {x.pin && <Row label={t("Trusted certificate")}><small className="mono finger">{x.pin}</small><button type="button" onClick={() => up({ pin: "" })}>{t("Do not trust it any more")}</button></Row>}
    </Modal>
  );
}

function Fetched({ x: first, done, onClose }: { x: Inventory; done: (n: number) => void; onClose: () => void }) {
  const [x, setX] = useState(first), [v, setV] = useState<InventoryPreview | null>(null), [err, setErr] = useState("");
  const [add, setAdd] = useState<Set<string>>(new Set()), [change, setChange] = useState<Set<string>>(new Set()), [q, setQ] = useState("");
  const [turn, setTurn] = useState(0), [plain, setPlain] = useState(false);
  const show = (p: InventoryPreview) => { setV(p); setErr(""); setAdd(new Set(p.new.filter((d) => !d.known && !d.off).map((d) => d.key))); setChange(new Set()); setPlain(false); };
  useEffect(() => {
    let on = true;
    setV(null); setErr("");
    api.fetchInventory(x.id, "").then((p) => { if (on) show(p); }, (e) => { if (on) setErr(message(e)); });
    return () => { on = false; };
  }, [turn, x.id]);
  const hits = useMemo(() => { const w = q.trim().toLowerCase(); return (v?.new ?? []).filter((d) => !w || `${d.name} ${d.host} ${d.folder} ${d.info}`.toLowerCase().includes(w)); }, [v, q]);
  const title = t("Fetch from {name}", { name: x.name });
  if (v?.unlock) return <Locked name={v.unlock} onClose={onClose} open={async (p) => show(await api.fetchInventory(x.id, p))} />;
  if (v?.certificate) return <Unknown x={x} cert={v.certificate} onClose={onClose} saved={(made) => { setX(made); setTurn((n) => n + 1); }} />;
  if (!v) return (
    <Modal key="wait" title={title} onClose={onClose}>
      {err ? <><p className="error" role="alert">{err}</p><button type="button" data-first="" onClick={() => setTurn((n) => n + 1)}>{t("Try again")}</button></> : <p role="status">{t("Asking {host}…", { host: x.url })}</p>}
    </Modal>
  );
  const flip = (set: typeof setAdd, k: string, on: boolean) => set((s) => { const n = new Set(s); if (on) n.add(k); else n.delete(k); return n; });
  const all = hits.length > 0 && hits.every((d) => add.has(d.key)), n = add.size + change.size;
  const left = (name: string, l: { name: string; reason: string }[]): ReactNode => l.length > 0 && <details><summary>{name} <b>{l.length}</b></summary><ul>{l.slice(0, SHOWN).map((d, i) => <li key={i}>{d.name} <span className="mono">{terr(d.reason)}</span></li>)}{l.length > SHOWN && <li>{t("and {n} more", { n: l.length - SHOWN })}</li>}</ul></details>;
  return (
    <Modal key="found" title={title} submit={n === 1 ? t("Save 1 session") : t("Save {n} sessions", { n })} disabled={!n} wide onClose={onClose} onSubmit={async () => done(await api.importInventory(v.id, { add: [...add], change: [...change], plain }))}>
      <p>{v.folder ? t("New sessions are put in the folder “{name}”.", { name: v.folder }) : t("The sessions get the folder “{name}”.", { name: x.name })} {v.same > 0 && t("{n} are already as in {name}.", { n: v.same, name: brand(x) })}</p>
      {v.new.length > 0 && (v.logins.length > 0 ? <p><b>{t("New sessions log in with: {names}. The equipment you connect to is offered that login, so tick only what may get it.", { names: v.logins.join(", ") })}</b></p> : <p className="note">{t("New sessions have no saved login, and ask when you connect.")}</p>)}
      {v.plain && <Row label={t("Allow consoles without encryption")} hint={t("The consoles of these labs use Telnet. What you type, passwords included, can be read by others on the network between you and the lab.")}><input type="checkbox" required checked={plain} onChange={(e) => setPlain(e.target.checked)} /></Row>}
      {v.changed.length > 0 && <><h3>{t("Different in {name} ({n})", { n: v.changed.length, name: brand(x) })}</h3><p className="note">{t("Tick those that should follow {name}. Only the name and the address are changed, so the login of the session is used at the new address.", { name: brand(x) })}</p>
        <ul className="list hosts">{v.changed.slice(0, SHOWN).map((c) => <li key={c.session}><label><input type="checkbox" checked={change.has(c.session)} onChange={(e) => flip(setChange, c.session, e.target.checked)} /><span><b>{c.name}{c.newName !== c.name && ` → ${c.newName}`}</b><small className="mono">{c.host}{c.newHost !== c.host && ` → ${c.newHost}`}</small></span></label></li>)}{v.changed.length > SHOWN && <li>{t("and {n} more", { n: v.changed.length - SHOWN })}</li>}</ul></>}
      <h3>{t("New ({n})", { n: v.new.length })}</h3>
      {v.new.length === 0 ? <p className="note">{t("There is no equipment that you do not have already.")}</p> : <>
        <div className="seek"><input type="search" data-first="" aria-label={t("Search")} placeholder={t("Search")} value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") e.preventDefault(); }} spellCheck={false} /><button type="button" disabled={!hits.length} onClick={() => setAdd((s) => { const m = new Set(s); for (const d of hits) if (all) m.delete(d.key); else m.add(d.key); return m; })}>{all ? t("Choose none") : t("Choose all")}</button></div>
        <ul className="list hosts">{hits.slice(0, SHOWN).map((d) => <li key={d.key}><label><input type="checkbox" checked={add.has(d.key)} onChange={(e) => flip(setAdd, d.key, e.target.checked)} /><span><b>{d.name}</b><small>{[d.host, d.folder, d.info].filter(Boolean).join(" · ")}</small>{d.known && <small>{t("You have a session with this name and address.")}</small>}</span></label></li>)}{hits.length > SHOWN && <li>{t("and {n} more", { n: hits.length - SHOWN })}</li>}</ul></>}
      <div className="left">{left(t("Left out"), v.skipped)}{left(t("Not in the answer from {name} any more. The sessions are kept.", { name: brand(x) }), v.gone)}</div>
    </Modal>
  );
}

/** Asks for the password of a password manager that is locked. */
function Locked({ name, open, onClose }: { name: string; open: (master: string) => Promise<void>; onClose: () => void }) {
  const [pw, setPw] = useState("");
  return (
    <Modal key="unlock" title={t("Unlock {name}", { name })} submit={t("Unlock")} onClose={onClose} onSubmit={async () => { const p = pw; setPw(""); await open(p); }}>
      <Row label={t("Master password")} hint={t("It locks itself again when it has not been used for a while; see Settings. The password is not saved.")}><input data-first="" type="password" autoComplete="off" required value={pw} onChange={(e) => setPw(e.target.value)} /></Row>
    </Modal>
  );
}

/** Shows a certificate that this computer does not trust, for the user to compare. */
function Unknown({ x, cert, saved, onClose }: { x: Inventory; cert: NonNullable<InventoryPreview["certificate"]>; saved: (x: Inventory) => void; onClose: () => void }) {
  return (
    <Modal key="cert" title={cert.changed ? t("The certificate has changed") : t("Unknown certificate")} submit={t("Trust and fetch")} danger={cert.changed} describe wide onClose={onClose} onSubmit={async () => saved(await api.saveInventory({ ...x, pin: cert.trusted ? "" : cert.fingerprint }, x))}>
      <p>{cert.changed ? t("{host} has another certificate than the one you trusted. Someone may be intercepting the connection, or it was renewed. Do not continue until you know which.", { host: x.url }) : t("This computer cannot tell whether {host} is the right server. The token has not been sent. Compare the fingerprint with the one on the server before you trust it.", { host: x.url })}</p>
      <p className="mono finger">{cert.fingerprint}</p>
      <dl><dt>{t("Issued to")}</dt><dd>{cert.subject || "–"}</dd><dt>{t("Issued by")}</dt><dd>{cert.issuer || "–"}</dd><dt>{t("Valid until")}</dt><dd>{new Date(cert.until * 1000).toLocaleDateString(locale(), { dateStyle: "medium" })}</dd><dt>{t("Reason")}</dt><dd>{terr(cert.reason)}</dd></dl>
    </Modal>
  );
}

/** Asks Cisco Modeling Labs which nodes run now. It closes by itself when all went well. */
export function LabDialog({ id, done, onClose }: { id: string; done: (r: LabRefresh) => void; onClose: () => void }) {
  const [x, setX] = useState<Inventory | null>(null), [v, setV] = useState<LabRefresh | null>(null), [err, setErr] = useState(""), [turn, setTurn] = useState(0);
  const here = useRef(true); // an answer after Cancel must not close what is open then
  useEffect(() => { here.current = true; return () => { here.current = false; }; }, []);
  const show = (r: LabRefresh) => { if (!here.current) return; if (r.unlock || r.certificate) setV(r); else done(r); };
  useEffect(() => {
    let on = true;
    setV(null); setErr("");
    void (async () => {
      const found = (await api.inventories()).find((i) => i.id === id);
      if (on && found) setX(found);
      const r = await api.refreshLab(id, "");
      if (on) show(r);
    })().catch((e) => { if (on) setErr(message(e)); });
    return () => { on = false; };
  }, [turn, id]);
  if (v?.unlock) return <Locked name={v.unlock} onClose={onClose} open={async (p) => show(await api.refreshLab(id, p))} />;
  if (v?.certificate && x) return <Unknown x={x} cert={v.certificate} onClose={onClose} saved={() => setTurn((n) => n + 1)} />;
  return (
    <Modal key="wait" title={t("Update running nodes")} onClose={onClose}>
      {err ? <><p className="error" role="alert">{err}</p><button type="button" data-first="" onClick={() => setTurn((n) => n + 1)}>{t("Try again")}</button></> : <p role="status">{t("Asking {host}…", { host: x?.url ?? "" })}</p>}
    </Modal>
  );
}
