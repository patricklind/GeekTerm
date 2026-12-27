// Proxies with a name, so that many sessions can use the same one.
import { useEffect, useState } from "react";
import { api, message, type Profile, type Proxy } from "./api";
import { t } from "./i18n";
import { Modal, Row } from "./ui";

export const PROXY = String.raw`(socks5|socks4|https?)://[^\s\/@?#]+/?`;
const REF = "saved:", NONE: Proxy = { id: "", name: "", address: "", credentialId: "" };
export const proxyRef = (id: string) => REF + id;
export const isSaved = (setting: string | undefined) => !!setting?.startsWith(REF);
/** What a person calls the proxy that a setting holds. */
export const proxyName = (setting: string, list: Proxy[]) => (isSaved(setting) ? list.find((p) => proxyRef(p.id) === setting)?.name ?? t("a saved proxy that is gone") : setting);

export function AddressInput({ value, set, first }: { value: string; set: (v: string) => void; first?: boolean }) {
  return <input className="mono" {...(first ? { "data-first": "" } : {})} required pattern={PROXY} title="socks5://, socks4://, http://, https://" aria-label={t("Proxy address")} value={value} placeholder="socks5://proxy.example:1080" onChange={(e) => set(e.target.value.trim().replace(/^\w+:/, (x) => x.toLowerCase()))} spellCheck={false} autoCapitalize="off" />;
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
