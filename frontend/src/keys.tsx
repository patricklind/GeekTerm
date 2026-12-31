// SSH keys: make, convert, and hand to the agent or a server.
import { useEffect, useState } from "react";
import { Clipboard } from "@wailsio/runtime";
import { api, message, type KeyInfo, type KeyTarget } from "./api";
import { t, terr } from "./i18n";
import { Modal, Row } from "./ui";

type InstallKey = Pick<KeyInfo, "id" | "type" | "fingerprint"> & { label: string };
type AgentChoice = { key: string; fingerprint: string; type: string; comment: string; public: string; source: string };
type Step = null | { k: "new" } | { k: "convert" | "agent"; key: KeyInfo } | { k: "install"; key: InstallKey };
/** The server the terminal in use is connected to. */
export interface Server { term: string; title: string; sessionId: string }

const fileName = (p: string) => p.split(/[\\/]/).pop()!;

export function KeysDialog({ server, onClose }: { server: Server | null; onClose: () => void }) {
  // Fixed when the dialog opens: the key must not end up on another server.
  const [to] = useState(server);
  const [target, setTarget] = useState<KeyTarget | null>(null), [targetLoading, setTargetLoading] = useState(!!server), [targetError, setTargetError] = useState("");
  const [list, setList] = useState<KeyInfo[] | null>(null), [listError, setListError] = useState(""), [agentKeys, setAgentKeys] = useState<AgentChoice[] | null>(null), [agentsBusy, setAgentsBusy] = useState(false), [step, setStep] = useState<Step>(null), [err, setErr] = useState(""), [done, setDone] = useState("");
  const [kind, setKind] = useState("ed25519"), [comment, setComment] = useState(""), [pass, setPass] = useState(""), [p1, setP1] = useState(""), [p2, setP2] = useState(""), [hours, setHours] = useState(0);
  const fail = (e: unknown) => { setDone(""); setErr(message(e)); };
  // Keys from other folders stay in the list while the dialog is open.
  const put = (x: KeyInfo) => { setListError(""); setList((l) => [...(l ?? []).filter((y) => y.id !== x.id), x]); };
  useEffect(() => {
    api.sshKeys().then(setList, (e) => { setListError(message(e)); setList([]); });
    if (!to) return;
    let live = true;
    api.keyTarget(to.term).then((x) => { if (live) { setTarget(x); setTargetLoading(false); } }, () => {
      if (live) { setTargetError(t("The SSH session could not be inspected. Reconnect it and reopen SSH keys.")); setTargetLoading(false); }
    });
    return () => { live = false; };
  }, [to]);
  const go = (s: Step) => { setErr(""); setDone(""); setPass(""); setP1(""); setP2(""); setHours(0); setComment(s && s.k === "convert" ? s.key.comment : ""); setStep(s); };
  const finish = (text: string) => { go(null); setDone(text); };
  const findAgentKeys = async () => {
    if (agentsBusy) return;
    setAgentsBusy(true); setErr(""); setDone("");
    try {
      const sources = [["system", t("System SSH agent")], ["1password", t("1Password SSH agent")]] as const;
      const results = await Promise.all(sources.map(async ([id, source]) => {
        try { return { source, keys: await api.agentKeys(id), failed: false }; }
        catch { return { source, keys: [], failed: true }; }
      }));
      const seen = new Set<string>();
      const found = results.flatMap(({ source, keys }) => keys.filter((x) => {
        if (!x.public || seen.has(x.fingerprint)) return false;
        seen.add(x.fingerprint); return true;
      }).map((x) => ({ ...x, source })));
      setAgentKeys(found);
      if (!found.length && results.some((x) => x.failed)) setErr(t("Could not read SSH agent keys. Unlock your password manager and try again."));
      else if (!found.length) setDone(t("No keys were found in available SSH agents."));
      else if (results.some((x) => x.failed)) setDone(t("Some SSH agents were unavailable; showing the keys that could be read."));
      else setDone(t("{n} SSH agent keys found.", { n: found.length }));
    } finally { setAgentsBusy(false); }
  };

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
    if (step.k === "install") {
      const x = step.key;
      return (
        <Modal key="install" title={t("Put the key on {name}?", { name: to!.title })} submit={t("Put on the server")} onClose={() => go(null)}
          onSubmit={async () => { const result = await api.installKey(x.id, to!.term, to!.sessionId, target!); const installed = result.added ? t("The key can now be used to log in to {name}.", { name: to!.title }) : t("{name} already has the key.", { name: to!.title }); if (result.saveError) { go(null); setErr(`${installed} ${t("The key was not chosen for this session: {error}", { error: terr(result.saveError) })}`); } else finish(result.sessionSaved ? `${installed} ${t("Saved for this session. It will be used next time you connect; other sessions are unchanged.")}` : installed); }}>
          <p>{t("Whoever has this key can then log in as the user the terminal is logged in as. Only the public key is sent. It is added to ~/.ssh/authorized_keys.")}</p>
          {target && <p><b>{t("Connected as")}</b><br /><span className="mono">{target.user}@{target.address}</span></p>}
          {to!.sessionId ? <p>{t("This changes the key choice for the saved session {name} only. Other sessions are unchanged. The new key is used next time this session connects.", { name: to!.title })}</p> : <p>{t("This terminal has no saved session, so no session settings will be changed.")}</p>}
          <p className="mono finger">{x.type} {x.fingerprint}<br />{x.label}</p>
        </Modal>
      );
    }
    const x = step.key;
    const old = x.encrypted && <Row label={step.k === "convert" ? t("Passphrase now") : t("Passphrase")}><input data-first="" type="password" autoComplete="off" value={pass} onChange={(e) => setPass(e.target.value)} /></Row>;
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
      {listError && <p className="error" role="alert">{listError}</p>}
      {targetError && <p className="error" role="alert">{targetError}</p>}
      {done && <p className="note" role="status">{done}</p>}
      {to && targetLoading && <p className="note" role="status">{t("Checking the connected server…")}</p>}
      {!to && <p className="note">{t("Connect a terminal with SSH before putting a key on a server.")}</p>}
      {list?.length === 0 && !listError && <p className="note">{t("No private keys in ~/.ssh")}</p>}
      <ul className="list keys">{list?.map((x) => <li key={x.id}>
        <span><b>{fileName(x.path)}</b><small>{x.type}{x.putty && " · PuTTY"}{x.comment && ` · ${x.comment}`}{x.encrypted ? "" : ` · ${t("no passphrase")}`}</small>{x.fingerprint && <small className="mono">{x.fingerprint}</small>}{x.cert && <small>{t("Certificate")}: {x.cert}</small>}</span>
        <div>
          <button type="button" disabled={!x.public} aria-label={`${t("Copy public key")}: ${fileName(x.path)}`} onClick={() => Clipboard.SetText(x.public).then(() => { setErr(""); setDone(t("The public key is copied.")); }, fail)}>{t("Copy public key")}</button>
          <button type="button" disabled={!to || !target || !x.public} title={!to ? t("Connect the terminal to a server with SSH first.") : target ? undefined : targetError || t("Checking the connected server…")} aria-label={t("Put {name} ({fingerprint}) on server", { name: fileName(x.path), fingerprint: x.fingerprint })} onClick={() => go({ k: "install", key: { id: x.id, type: x.type, fingerprint: x.fingerprint, label: fileName(x.path) } })}>{t("Put on server…")}</button>
          <button type="button" aria-label={`${t("Add to agent…")}: ${fileName(x.path)}`} onClick={() => go({ k: "agent", key: x })}>{t("Add to agent…")}</button>
          <button type="button" aria-label={`${x.putty ? t("Convert…") : t("Save a copy…")}: ${fileName(x.path)}`} onClick={() => go({ k: "convert", key: x })}>{x.putty ? t("Convert…") : t("Save a copy…")}</button>
        </div></li>)}</ul>
      {agentKeys !== null && <section className="agent-keys"><h3>{t("SSH agent keys")}</h3>
        {agentKeys.length ? <ul className="list keys">{agentKeys.map((x) => <li key={x.key}>
          <span><b>{x.comment || t("SSH agent key")}</b><small>{x.type} · {x.source}</small><small className="mono">{x.fingerprint}</small></span>
          <div><button type="button" disabled={!to || !target} title={!to ? t("Connect the terminal to a server with SSH first.") : target ? undefined : targetError || t("Checking the connected server…")} aria-label={t("Put {name} ({fingerprint}) on server", { name: x.source + (x.comment ? " · " + x.comment : ""), fingerprint: x.fingerprint })} onClick={() => go({ k: "install", key: { id: x.key, type: x.type, fingerprint: x.fingerprint, label: x.source + (x.comment ? " · " + x.comment : "") } })}>{t("Put on server…")}</button></div>
        </li>)}</ul> : !err && <p className="note">{t("No keys were found in available SSH agents.")}</p>}
      </section>}
      <button type="button" disabled={agentsBusy} aria-busy={agentsBusy || undefined} onClick={() => void findAgentKeys()}>{agentsBusy ? t("Looking for SSH agent keys…") : agentKeys === null ? t("Find keys in SSH agents…") : t("Refresh SSH agent keys")}</button>
      {agentsBusy && <p className="note" role="status">{t("Looking for SSH agent keys…")}</p>}
      <button type="button" onClick={() => go({ k: "new" })}>{t("New key…")}</button> <button type="button" onClick={() => api.openKey().then((x) => { if (x) { setErr(""); setDone(""); put(x); } }, fail)}>{t("Open a key file…")}</button>
      <p className="note">{t("Shows the keys in ~/.ssh. PuTTY keys (.ppk) can be opened, and be used directly in a credential profile.")}</p>
    </Modal>
  );
}
