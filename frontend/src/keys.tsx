// SSH keys: make, convert, and hand to the agent or a server.
import { useEffect, useState } from "react";
import { Clipboard } from "@wailsio/runtime";
import { api, message, type KeyInfo } from "./api";
import { t } from "./i18n";
import { Modal, Row } from "./ui";

type Step = null | { k: "new" } | { k: "convert" | "agent" | "install"; key: KeyInfo };
/** The server the terminal in use is connected to. */
export interface Server { term: string; title: string }

const fileName = (p: string) => p.split(/[\\/]/).pop()!;

export function KeysDialog({ server, onClose }: { server: Server | null; onClose: () => void }) {
  // Fixed when the dialog opens: the key must not end up on another server.
  const [to] = useState(server);
  const [list, setList] = useState<KeyInfo[] | null>(null), [step, setStep] = useState<Step>(null), [err, setErr] = useState(""), [done, setDone] = useState("");
  const [kind, setKind] = useState("ed25519"), [comment, setComment] = useState(""), [pass, setPass] = useState(""), [p1, setP1] = useState(""), [p2, setP2] = useState(""), [hours, setHours] = useState(0);
  const fail = (e: unknown) => { setDone(""); setErr(message(e)); };
  // Keys from other folders stay in the list while the dialog is open.
  const put = (x: KeyInfo) => setList((l) => [...(l ?? []).filter((y) => y.id !== x.id), x]);
  useEffect(() => { api.sshKeys().then(setList, (e) => { setList([]); fail(e); }); }, []);
  const go = (s: Step) => { setErr(""); setDone(""); setPass(""); setP1(""); setP2(""); setHours(0); setComment(s && s.k === "convert" ? s.key.comment : ""); setStep(s); };
  const finish = (text: string) => { go(null); setDone(text); };

  const twice = <>
    <Row label={t("Passphrase")} hint={p1 ? undefined : t("Without one, anyone who gets the file can use the key.")}><input type="password" autoComplete="off" value={p1} onChange={(e) => setP1(e.target.value)} /></Row>
    {p1 && <Row label={t("Repeat the passphrase")}><input type="password" autoComplete="off" value={p2} onChange={(e) => setP2(e.target.value)} /></Row>}
  </>;
  const differ = !!p1 && p1 !== p2;
  if (step?.k === "new") return (
    <Modal key="new" title={t("New SSH key")} submit={t("Make and save…")} disabled={differ} onClose={() => go(null)}
      onSubmit={async () => { const x = await api.makeKey(kind, comment, p1); if (x) { put(x); finish(t("Saved as {name}, with the public key beside it.", { name: fileName(x.path) })); } }}>
      <Row label={t("Type")}><select data-first="" value={kind} onChange={(e) => setKind(e.target.value)}><option value="ed25519">Ed25519 ({t("recommended")})</option><option value="ecdsa-256">ECDSA 256</option><option value="rsa-3072">RSA 3072 ({t("for older equipment")})</option><option value="rsa-4096">RSA 4096</option></select></Row>
      <Row label={t("Comment")} hint={t("Can be read by anyone who gets the public key.")}><input value={comment} maxLength={200} onChange={(e) => setComment(e.target.value)} spellCheck={false} /></Row>
      {twice}
    </Modal>
  );
  if (step) {
    const x = step.key;
    const old = x.encrypted && <Row label={step.k === "convert" ? t("Passphrase now") : t("Passphrase")}><input data-first="" type="password" autoComplete="off" value={pass} onChange={(e) => setPass(e.target.value)} /></Row>;
    if (step.k === "install") return (
      <Modal key="install" title={t("Put the key on {name}?", { name: to!.title })} submit={t("Put on the server")} onClose={() => go(null)}
        onSubmit={async () => { const added = await api.installKey(x.id, to!.term); finish(added ? t("The key can now be used to log in to {name}.", { name: to!.title }) : t("{name} already has the key.", { name: to!.title })); }}>
        <p>{t("Whoever has this key can then log in as the user the terminal is logged in as. Only the public key is sent. It is added to ~/.ssh/authorized_keys.")}</p>
        <p className="mono finger">{x.type} {x.fingerprint}<br />{x.path}</p>
      </Modal>
    );
    if (step.k === "agent") return (
      <Modal key="agent" title={t("Add {name} to the SSH agent", { name: fileName(x.path) })} submit={t("Add")} disabled={x.encrypted && !pass} onClose={() => go(null)} onSubmit={async () => { await api.keyToAgent(x.id, pass, hours); finish(t("{name} is in the SSH agent.", { name: fileName(x.path) })); }}>
        <p className="note">{t("Programs of yours can then use the key without its passphrase.")}</p>
        {old}
        <Row label={t("Remove it again")}><select value={hours} onChange={(e) => setHours(Number(e.target.value))}><option value={0}>{t("When the agent stops")}</option><option value={1}>{t("After 1 hour")}</option><option value={8}>{t("After 8 hours")}</option></select></Row>
      </Modal>
    );
    return (
      <Modal key="convert" title={x.putty ? t("Convert {name} to OpenSSH", { name: fileName(x.path) }) : t("Save a copy of {name}", { name: fileName(x.path) })} submit={t("Save as…")} disabled={differ || (x.encrypted && !pass)} onClose={() => go(null)}
        onSubmit={async () => { const y = await api.convertKey(x.id, pass, comment, p1); if (y) { put(y); finish(t("Saved as {name}, with the public key beside it.", { name: fileName(y.path) })); } }}>
        <p className="note">{t("The original file is not changed. The passphrase below is for the new file.")}</p>
        {old}
        <Row label={t("Comment")}><input value={comment} maxLength={200} onChange={(e) => setComment(e.target.value)} spellCheck={false} /></Row>
        {twice}
      </Modal>
    );
  }
  return (
    <Modal key="list" title={t("SSH keys")} onClose={onClose} wide>
      {err && <p className="error" role="alert">{err}</p>}
      {done && <p className="note" role="status">{done}</p>}
      {list?.length === 0 && <p className="note">{t("No private keys in ~/.ssh")}</p>}
      <ul className="list keys">{list?.map((x) => <li key={x.id}>
        <span><b>{fileName(x.path)}</b><small>{x.type}{x.putty && " · PuTTY"}{x.comment && ` · ${x.comment}`}{x.encrypted ? "" : ` · ${t("no passphrase")}`}</small>{x.fingerprint && <small className="mono">{x.fingerprint}</small>}{x.cert && <small>{t("Certificate")}: {x.cert}</small>}</span>
        <div>
          <button type="button" disabled={!x.public} onClick={() => Clipboard.SetText(x.public).then(() => { setErr(""); setDone(t("The public key is copied.")); }, fail)}>{t("Copy public key")}</button>
          <button type="button" disabled={!to || !x.public} title={to ? undefined : t("Connect the terminal to a server with SSH first.")} onClick={() => go({ k: "install", key: x })}>{t("Put on server…")}</button>
          <button type="button" onClick={() => go({ k: "agent", key: x })}>{t("Add to agent…")}</button>
          <button type="button" onClick={() => go({ k: "convert", key: x })}>{x.putty ? t("Convert…") : t("Save a copy…")}</button>
        </div></li>)}</ul>
      <button type="button" onClick={() => go({ k: "new" })}>{t("New key…")}</button> <button type="button" onClick={() => api.openKey().then((x) => { if (x) { setErr(""); setDone(""); put(x); } }, fail)}>{t("Open a key file…")}</button>
      <p className="note">{t("Shows the keys in ~/.ssh. PuTTY keys (.ppk) can be opened, and be used directly in a credential profile.")}</p>
    </Modal>
  );
}
