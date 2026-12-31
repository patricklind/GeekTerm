// Proxies with a name, so that many sessions can use the same one.
import { useEffect, useState } from "react";
import { api, message, type Profile, type Proxy } from "./api";
import { t } from "./i18n";
import { Modal, Row } from "./ui";

const HOST = String.raw`[^\s\/@?#]+`;
const REF = "saved:", NONE: Proxy = { id: "", name: "", address: "", credentialId: "" };
export const proxyRef = (id: string) => REF + id;
export const isSaved = (setting: string | undefined) => !!setting?.startsWith(REF);
/** What a person calls the proxy that a setting holds. */
export const proxyName = (setting: string, list: Proxy[]) => (isSaved(setting) ? list.find((p) => proxyRef(p.id) === setting)?.name ?? t("a saved proxy that is gone") : setting);

export interface Parts { kind: string; host: string; port: string }
/** The port that is used when none is given, as in the program. */
const PORTS: Record<string, string> = { http: "8080", https: "443", socks5: "1080", socks4: "1080" };

/** Takes an address apart for the fields. What it does not know stays in the host, where it is refused. */
export function splitProxy(v: string): Parts {
  const [, kind, rest] = /^(?:(\w+):\/\/)?(.*)$/.exec(v.trim())!, known = kind?.toLowerCase() ?? "";
  if (kind && !(known in PORTS)) return { kind: "http", host: v.trim(), port: "" };
  const at = rest.replace(/\/$/, ""), m = /^\[(.*)\](?::(\d+))?$/.exec(at) ?? /^([^:]*):(\d+)$/.exec(at);
  return { kind: known || "http", host: m ? m[1] : at, port: m?.[2] ?? "" };
}

/** An IPv6 address needs brackets, or its end is taken for the port. */
export const joinProxy = ({ kind, host, port }: Parts) => `${kind}://${/^[^[\]]*:[^[\]]*:[^[\]]*$/.test(host) ? `[${host}]` : host}${port && `:${port}`}`;

export function AddressInput({ value, set, first }: { value: string; set: (v: string) => void; first?: boolean }) {
  const [p, setP] = useState(() => splitProxy(value));
  // Not on every key, or a port that is typed with the address would be taken away half written.
  useEffect(() => { if (value !== joinProxy(p)) setP(splitProxy(value)); }, [value]);
  const up = (x: Partial<Parts>) => { const n = { ...p, ...x }; setP(n); set(joinProxy(n)); };
  const whole = (v: string) => { const n = splitProxy(v); if (/^\w+:\/\//.test(v.trim())) up(n); else if (n.port) up({ host: n.host, port: n.port }); };
  return <div className="proxy">
    <select aria-label={t("Kind of proxy")} value={p.kind} onChange={(e) => up({ kind: e.target.value })}><option value="http">HTTP</option><option value="https">HTTPS</option><option value="socks5">SOCKS5</option><option value="socks4">SOCKS4</option></select>
    <input className="mono" {...(first ? { "data-first": "" } : {})} required pattern={HOST} title={t("Only the name or address of the proxy, such as proxy.example.com")} aria-label={t("Proxy address")} value={p.host} placeholder="proxy.example.com" onChange={(e) => { const v = e.target.value.trim(); if (v.includes("://")) whole(v); else up({ host: v }); }} onBlur={() => whole(p.host)} spellCheck={false} autoCapitalize="off" />
    <input type="number" min={1} max={65535} aria-label={t("Port")} value={p.port} placeholder={PORTS[p.kind]} onChange={(e) => up({ port: e.target.value })} />
    <small>{t("Ask whoever runs the network if you do not know. HTTP is the most common in companies.")}</small></div>;
}

export function LoginRow({ address, value, set, profiles }: { address: string; value: string; set: (v: string) => void; profiles: Profile[] }) {
  return <Row label={t("Login to the proxy")} hint={/^https:/.test(address) ? undefined : t("Only an https:// proxy encrypts the login.")}>
    <select value={value} onChange={(e) => set(e.target.value)}><option value="">{t("Ask if needed")}</option>{profiles.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select>
  </Row>;
}

export function ProxiesDialog({ onClose }: { onClose: () => void }) {
  const [list, setList] = useState<Proxy[] | null>(null), [profiles, setProfiles] = useState<Profile[]>([]), [p, setP] = useState<Proxy | null>(null), [drop, setDrop] = useState<Proxy | null>(null), [before, setBefore] = useState<Proxy>(NONE), [err, setErr] = useState("");
  const load = async () => { setList(await api.proxies()); setErr(""); };
  const fail = (e: unknown) => setErr(message(e));
  useEffect(() => { load().catch(fail); api.profiles().then(setProfiles, fail); }, []);
  if (drop) return (
    <Modal key="drop" title={t("Delete the proxy “{name}”?", { name: drop.name })} submit={t("Delete")} danger describe onClose={() => setDrop(null)} onSubmit={async () => { await api.deleteProxy(drop.id); await load(); setDrop(null); }}>
      <p>{t("It can only be deleted when no session or folder uses it.")}</p>
    </Modal>
  );
  if (p) return (
    <Modal key="edit" title={p.id ? t("Edit proxy") : t("New proxy")} guard onClose={() => setP(null)} onSubmit={async () => { await api.saveProxy(p, before); await load(); setP(null); }}>
      <Row label={t("Name")}><input data-first="" required maxLength={64} value={p.name} onChange={(e) => setP({ ...p, name: e.target.value })} /></Row>
      <Row label={t("Address")} hint={p.id ? t("A change applies to every session that uses the proxy, the next time it connects.") : undefined}><AddressInput value={p.address} set={(address) => setP({ ...p, address })} /></Row>
      <LoginRow address={p.address} value={p.credentialId} set={(credentialId) => setP({ ...p, credentialId })} profiles={profiles} />
    </Modal>
  );
  return (
    <Modal key="list" title={t("Proxies")} onClose={onClose} wide>
      {err && <p className="error" role="alert">{err}</p>}
      {list?.length === 0 && <p className="note">{t("No proxies saved yet. One with a name can be used by any number of sessions and folders.")}</p>}
      <ul className="list">{list?.map((x) => <li key={x.id}><span><b>{x.name}</b><small className="mono">{x.address}{x.credentialId && ` · ${profiles.find((y) => y.id === x.credentialId)?.name ?? "?"}`}</small></span>
        <button type="button" aria-label={`${t("Edit…")}: ${x.name}`} onClick={() => { setErr(""); setBefore(x); setP(x); }}>{t("Edit…")}</button><button type="button" aria-label={`${t("Delete")}: ${x.name}`} onClick={() => { setErr(""); setDrop(x); }}>{t("Delete")}</button></li>)}</ul>
      <button type="button" data-first="" onClick={() => { setErr(""); setBefore(NONE); setP(NONE); }}>{t("New proxy")}</button>
      <p className="note">{t("Choose it under Advanced in a session, or under Connection in a folder.")}</p>
    </Modal>
  );
}
