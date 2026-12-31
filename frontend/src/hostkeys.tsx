// The servers GeekTerm trusts, and moving that trust between computers.
import { useEffect, useState } from "react";
import { api, message, type HostKey, type HostKeyImport, type NewHost } from "./api";
import { t } from "./i18n";
import { Modal } from "./ui";

export function HostKeysDialog({ onClose }: { onClose: () => void }) {
  const [list, setList] = useState<HostKey[] | null>(null), [drop, setDrop] = useState<HostKey | null>(null), [err, setErr] = useState(""), [told, setTold] = useState(""), [v, setV] = useState<HostKeyImport | null>(null);
  const load = async () => { setList(await api.hostKeys()); setErr(""); };
  const fail = (e: unknown) => setErr(message(e));
  useEffect(() => { load().catch(fail); }, []);
  if (drop) return (
    <Modal key="drop" title={drop.revoked ? t("Accept the revoked key again?") : t("Forget the key of {host}?", { host: drop.host })} submit={drop.revoked ? t("Remove the mark") : t("Forget")} danger describe onClose={() => setDrop(null)} onSubmit={async () => { await api.forgetHostKey(drop); await load(); setDrop(null); }}>
      <p>{drop.revoked ? t("The key was marked because it must not be used, perhaps since it was stolen. Without the mark, a server with it can be trusted again.") : t("The next connection asks you to compare the fingerprint again.")}</p>
    </Modal>
  );
  if (v) return <ImportKeys v={v} onClose={() => setV(null)} done={async (n) => { setTold(n === 1 ? t("1 server was imported") : t("{n} servers were imported", { n })); await load(); setV(null); }} />;
  const start = (f: Promise<void>) => { setErr(""); setTold(""); f.catch(fail); };
  return (
    <Modal key="list" title={t("Host keys")} onClose={onClose} wide>
      {err && <p className="error" role="alert">{err}</p>}
      <div role="status">{told && <p className="note">{told}</p>}</div>
      {list?.length === 0 && <p className="note">{t("No host keys saved")}</p>}
      <ul className="list">{list?.map((k) => <li key={`${k.revoked} ${k.host} ${k.type} ${k.fingerprint}`}><span><b>{k.host === "*" ? t("Every server") : k.host}</b>{k.revoked && <small className="error">{t("Revoked: servers with this key are refused")}</small>}<small className="mono">{k.type} {k.fingerprint}</small></span><button type="button" aria-label={`${k.revoked ? t("Remove the mark") : t("Forget")}: ${k.host}`} onClick={() => { setTold(""); setDrop(k); }}>{k.revoked ? t("Remove the mark") : t("Forget")}</button></li>)}</ul>
      <div className="two"><button type="button" data-first="" onClick={() => start(api.readHostKeys().then((x) => { if (x) setV(x); }))}>{t("Import…")}</button>
        <button type="button" disabled={!list?.length} onClick={() => start(api.exportHostKeys().then((p) => { if (p) setTold(`${t("Saved")}: ${p}`); }))}>{t("Export…")}</button></div>
      <p className="note">{t("Keys in ~/.ssh/known_hosts are also used, but are not shown or changed here.")}</p>
    </Modal>
  );
}

const Keys = ({ x }: { x: NewHost }) => <>{x.keys.map((k) => <small className="mono" key={k}>{k}</small>)}</>;

function ImportKeys({ v, done, onClose }: { v: HostKeyImport; done: (n: number) => Promise<void>; onClose: () => void }) {
  const [replace, setReplace] = useState<string[]>([]);
  const many = v.new.length + v.more, nothing = !many && !replace.length && !v.revoked;
  const left = [v.same > 0 && t("Trusted already: {n}", { n: v.same }), v.revoked > 0 && t("Keys that will be refused from now on: {n}", { n: v.revoked }), v.hidden > 0 && t("Left out because their names are scrambled and match no saved session: {n}", { n: v.hidden }), v.untried > 0 && t("Scrambled names that were not looked up, as there are too many: {n}", { n: v.untried }), v.skipped > 0 && t("Left out because they are patterns, authorities or cannot be read: {n}", { n: v.skipped })].filter(Boolean) as string[];
  return (
    <Modal key="import" title={t("Import host keys")} submit={t("Trust and import")} disabled={nothing} wide onClose={onClose} onSubmit={async () => done(await api.importHostKeys(v.id, replace))}>
      <p>{t("GeekTerm will trust the servers in the file without asking. Import only a file you know the origin of.")}</p>
      <p className="note mono">{v.path}</p>
      {v.changed.length > 0 && <section className="changedkeys"><h3>{t("Another key is saved ({n})", { n: v.changed.length })}</h3>
        <p className="error">{t("This can mean that a server was replaced, or that someone pretends to be it. The saved key is kept unless you tick the server.")}</p>
        <ul className="list hosts">{v.changed.map((x) => <li key={x.host}><label><input type="checkbox" checked={replace.includes(x.host)} onChange={(e) => setReplace((l) => (e.target.checked ? [...l, x.host] : l.filter((h) => h !== x.host)))} /><span><b>{x.host}</b><small>{t("Saved now")}</small>{x.old.map((k) => <small className="mono" key={k}>{k}</small>)}<small>{t("In the file")}</small><Keys x={x} /></span></label></li>)}</ul></section>}
      {v.refused.length > 0 && <p className="error" role="alert">{t("Never imported, since the key is marked as revoked: {names}", { names: v.refused.slice(0, 20).join(", ") + (v.refused.length > 20 ? " …" : "") })}</p>}
      <h3>{t("New servers ({n})", { n: many })}</h3>
      {many > 0 ? <ul className="list hosts" tabIndex={0} aria-label={t("New servers ({n})", { n: many })}>{v.new.map((x) => <li key={x.host}><span><b>{x.host}</b><Keys x={x} /></span></li>)}{v.more > 0 && <li>{t("and {n} more", { n: v.more })}</li>}</ul> : <p className="note">{t("None")}</p>}
      {left.map((l) => <p className="note" key={l}>{l}</p>)}
    </Modal>
  );
}
