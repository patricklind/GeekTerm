// Computers that are kept alike directly, without a cloud program. Two of them
// meet with a code that one shows and that is typed on the other.
import { useEffect, useId, useRef, useState, type ChangeEvent } from "react";
import { api, message, type SyncComputer, type SyncState } from "./api";
import { ago } from "./ago";
import { locale, t } from "./i18n";
import { announce } from "./spoken";
import { Icon, Modal, Row } from "./ui";

/** As the core reads it, in groups of four, while it is typed. */
export const codeShape = (s: string) => (s.toUpperCase().replace(/O/g, "0").replace(/[IL]/g, "1").replace(/[^0-9A-HJKMNP-TV-Z]/g, "").slice(0, 12).match(/.{1,4}/g) ?? []).join("-");
export const codeDone = (s: string) => s.length === 14;

/** How it goes with a computer, in words and for the icon. */
export function how(c: SyncComputer): { text: string; bad?: boolean; on?: boolean } {
  if (c.refused) return { text: t("It does not know this computer. Wait a little if it has just been added. Otherwise it may have been removed there."), bad: true };
  if (c.away) return { text: t("Not reachable now. Changes go over when GeekTerm is open on both computers, and they are on the same network or VPN. A firewall or a guest network can also block it.") };
  if (!c.seen) return { text: t("Looking for it…") };
  return { text: t("Connected"), on: true };
}

/** The headline for all of them. */
export function together(all: SyncComputer[]): string {
  const on = all.filter((c) => how(c).on).length;
  if (!all.length) return t("No other computer yet");
  if (!on) return t("Waiting for the other computers");
  return on === all.length ? t("The computers are kept alike") : t("{n} of {m} other computers are connected", { n: on, m: all.length });
}

/** Where two computers are in meeting: nowhere, with a code in the window, or connecting. */
export type Stage = "" | "open" | "busy";

/** Lets a computer in, or joins one. met is called with its name. */
export function Meet({ state, load, met, stage }: { state: SyncState; load: () => Promise<void>; met: (name: string) => void; stage?: (s: Stage) => void }) {
  const [page, setPage] = useState<"" | "show" | "type">(""), [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  const [found, setFound] = useState<{ name: string; address: string }[] | null>(null), [to, setTo] = useState(""), [own, setOwn] = useState(""), [code, setCode] = useState("");
  const name = useId(), box = useRef<HTMLDivElement>(null), told = useRef(met), waiting = useRef(false), alive = useRef(true), was = useRef(page), call = useRef<{ cancel?: () => void } | null>(null);
  told.current = met;
  // Nothing goes on behind a window that is closed.
  useEffect(() => { alive.current = true; return () => { alive.current = false; call.current?.cancel?.(); }; }, []);
  useEffect(() => stage?.(busy && page === "type" ? "busy" : page ? "open" : ""), [stage, busy, page]);
  useEffect(() => () => stage?.(""), [stage]); // another way was chosen
  const shown = state.offer?.code ?? "";
  useEffect(() => {
    if (page !== "" || was.current !== page) box.current?.querySelector<HTMLElement>("[data-next]")?.focus();
    was.current = page;
  }, [page, page === "show" && shown]);
  // The code is worth nothing once it is not shown.
  useEffect(() => { if (page === "show") return () => void api.syncWithdraw(); }, [page]);
  useEffect(() => {
    if (page !== "show") return;
    const h = setInterval(() => void load(), 1500);
    return () => clearInterval(h);
  }, [page, load]);
  useEffect(() => { if (page === "show" && waiting.current && state.met) { waiting.current = false; told.current(state.met); } }, [page, state.met]);
  useEffect(() => {
    if (page !== "type") return;
    let on = true, h: ReturnType<typeof setTimeout>;
    const look = () => void api.syncFind().then((l) => { if (on) setFound(l); }, () => { if (on) setFound([]); }).finally(() => { if (on) h = setTimeout(look, 3000); });
    look();
    return () => { on = false; clearTimeout(h); };
  }, [page]);
  const names = found?.map((f) => f.name).join(", ") ?? "";
  useEffect(() => { if (names) announce(names); }, [names]);
  const show = () => {
    setErr(""); setBusy(true);
    void api.syncOffer().then(async () => {
      if (alive.current) await load();
      if (!alive.current) return api.syncWithdraw();
      waiting.current = true; setPage("show");
    }).catch((e) => { if (alive.current) setErr(message(e)); }).finally(() => { if (alive.current) setBusy(false); });
  };
  const picked = found?.some((f) => f.address === to) ? to : found?.length === 1 ? found[0].address : "", address = own.trim() || picked;
  const connect = () => {
    if (!address || !codeDone(code) || busy) return;
    setErr(""); setBusy(true);
    const c = api.syncConnect(address, code);
    call.current = c as { cancel?: () => void };
    void c.then(async () => { told.current(found?.find((f) => f.address === address)?.name ?? ""); await load(); }, (e) => {
      if (!alive.current || call.current !== c) return;
      setErr(message(e));
      box.current?.querySelector<HTMLElement>("[data-next]")?.focus();
    }).finally(() => { if (alive.current && call.current === c) { call.current = null; setBusy(false); } });
  };
  // The code is put in groups while it is typed, and the caret stays where it was.
  const typed = (e: ChangeEvent<HTMLInputElement>) => {
    const el = e.target, n = codeShape(el.value.slice(0, el.selectionStart ?? undefined)).length, v = codeShape(el.value);
    el.value = v; el.setSelectionRange(n, n);
    setErr(""); setCode(v);
  };
  const back = (go = () => {}) => <button type="button" onClick={() => { go(); setErr(""); setPage(""); }}>{busy ? t("Cancel") : t("Back")}</button>;
  const wrong = err && <p className="error" role="alert" id={`${name}e`}>{err}</p>;
  return <div className="meet" ref={box}>
    {page === "" && <>
      <p>{t("Open GeekTerm on both computers. Show a code on one of them, and type it on the other. It does not matter which.")}</p>
      <div className="begin">
        <button type="button" data-next="" disabled={busy} onClick={show}><b>{t("Show a code")}</b><small>{t("The other computer types it. Best on the one without a strict firewall.")}</small></button>
        <button type="button" disabled={busy} onClick={() => { setErr(""); setPage("type"); }}><b>{t("Type a code")}</b><small>{t("The other computer shows it.")}</small></button></div>
      {wrong}
    </>}
    {page === "show" && <>
      {state.offer ? <><p>{t("On the other computer, choose File > Synchronise with Other Computers > Directly between the computers > Type a code. Keep this window open until they are connected.")}</p>
        <div className="code" role="group" aria-label={t("The code")} tabIndex={-1} data-next=""><span aria-hidden="true">{shown}</span><span className="hear">{shown.split("-").map((g) => [...g].join(" ")).join(", ")}</span></div>
        <p className="note" role="status">{t("Waiting for the other computer. The code works once, until {time}.", { time: new Date(state.offer.until).toLocaleTimeString(locale(), { timeStyle: "short" }) })}</p>
        <dl><dt>{t("This computer")}</dt><dd>{state.name}</dd>{state.addresses.length > 0 && <><dt>{t("Address, if the other computer does not find it")}</dt><dd className="mono">{state.addresses.map((a) => <div key={a}>{a}</div>)}</dd></>}</dl>
        {state.port > 0 && <p className="note">{t("Is there a firewall? TCP port {port} must be open to one of the two computers.", { port: state.port })}</p>}</>
        : <p className={state.metError ? "error" : "note"} role="alert">{state.metError ? message(state.metError) : state.met ? t("Connected") : t("The code has expired.")}</p>}
      {wrong}
      <div className="two">{back()}{!state.offer && !state.met && <button type="button" className="primary" data-next="" disabled={busy} onClick={show}>{t("Show a new code")}</button>}</div>
    </>}
    {page === "type" && <div onKeyDown={(e) => { if (e.key === "Enter" && !e.nativeEvent.isComposing && (e.target as HTMLElement).tagName === "INPUT") { e.preventDefault(); connect(); } }}>
      {found?.length ? <div className="seek" role="radiogroup" aria-label={t("The other computer")}>
        {found.map((f) => <label key={f.address} className="agree"><input type="radio" name={name} disabled={busy} checked={address === f.address && !own.trim()} onChange={() => { setTo(f.address); setOwn(""); setErr(""); }} /><span>{f.name}<small className="mono">{f.address}</small></span></label>)}</div>
        : <p className="note" role="status">{found ? t("No computer on this network shows a code yet. Still looking…") : t("Looking for the other computer…")}</p>}
      <Row label={t("The code")}><input className="mono" data-next="" value={code} readOnly={busy} placeholder="XXXX-XXXX-XXXX" autoComplete="off" spellCheck={false} aria-invalid={!!err} aria-describedby={err ? `${name}e` : undefined} onChange={typed} /></Row>
      <Row label={t("Or its address")} hint={t("For Tailscale and other VPNs. The other computer shows it below the code.")}><input value={own} readOnly={busy} maxLength={260} autoComplete="off" spellCheck={false} onChange={(e) => { setErr(""); setOwn(e.target.value); }} /></Row>
      <p className="note">{t("Everything from both computers is put together. A computer that was not synchronised before makes a copy of its data first. Passwords in the keychain do not come along.")}</p>
      {wrong}
      <div className="two">{back(() => { const c = call.current; call.current = null; setBusy(false); c?.cancel?.(); })}<button type="button" className="primary" disabled={busy || !address || !codeDone(code)} onClick={connect}>{busy ? t("Connecting…") : t("Connect")}</button></div></div>}
  </div>;
}

/** The synchronisation as it is when it goes directly. */
export function NearDialog({ state, load, onClose, off, about, greet }: { state: SyncState; load: () => Promise<void>; onClose: () => void; off: () => void; about: React.ReactNode; /** The computer that was met just before this was shown. */ greet: string | null }) {
  const [page, setPage] = useState<"" | "add" | { remove: SyncComputer } | { address: SyncComputer }>(""), [address, setAddress] = useState(""), [busy, setBusy] = useState(false), [met, setMet] = useState<string | null>(greet);
  const news = met === null ? "" : met ? t("{name} is connected.", { name: met }) : t("The computer is connected.");
  useEffect(() => { if (news) { const h = setTimeout(() => announce(news), 100); return () => clearTimeout(h); } }, [news]);
  if (page === "add") return <Modal key="add" title={t("Add a computer")} onClose={() => setPage("")} wide><Meet state={state} load={load} met={(n) => { setMet(n); setPage(""); }} /></Modal>;
  if (page && "remove" in page) return (
    <Modal key="remove" title={t("Remove {name}?", { name: page.remove.name || t("No name") })} danger submit={t("Remove")} onClose={() => setPage("")} onSubmit={async () => { await api.syncRemove(page.remove.id); setMet(null); setPage(""); await load(); }}>
      <p>{t("This computer shuts it out now. Your other computers do the same as soon as they hear of it. Until then it can still exchange changes with them.")}</p>
      <p className="note">{t("What it has already stays on it. Is it lost or stolen? Then remove it on each of your other computers too, and change the passwords and SSH keys that it had.")}</p>
    </Modal>);
  if (page && "address" in page) return (
    <Modal key="address" title={t("Address of {name}", { name: page.address.name || t("No name") })} onClose={() => setPage("")} onSubmit={async () => { await api.syncReach(page.address.id, address); setPage(""); await load(); }}>
      <Row label={t("Name or address")} hint={t("Such as its name in Tailscale. Leave it empty to let GeekTerm find it by itself.")}><input data-first="" value={address} maxLength={260} autoComplete="off" spellCheck={false} onChange={(e) => setAddress(e.target.value)} /></Row>
      {page.address.via && <p className="note">{t("Last reached at {address}.", { address: page.address.via })}</p>}
      {state.port > 0 && <p className="note">{t("Is there a firewall? TCP port {port} must be open to one of the two computers.", { port: state.port })}</p>}
    </Modal>);
  return (
    <Modal key="near" title={t("Synchronise with other computers")} onClose={onClose} wide extra={<><button type="button" onClick={() => setPage("add")}>{t("Add a computer…")}</button><button type="button" onClick={off}>{t("Turn off…")}</button></>}>
      <div className={`health${state.error ? " bad" : ""}`}><Icon name={state.error ? "alert" : "net"} /><span role="status"><b>{state.error ? t("Something is in the way") : together(state.computers)}</b>
        <small>{state.error ? message(state.error) : t("Directly between the computers, encrypted")}</small></span>
        <button type="button" disabled={busy} onClick={() => { setBusy(true); void api.syncNow().catch(() => {}).then(load).finally(() => setBusy(false)); }}>{busy ? t("Working…") : t("Synchronise now")}</button></div>
      {news && <p>{news}</p>}
      <ul className="list pcs">{state.computers.map((c) => { const h = how(c), name = c.name || t("No name"), change = t("last change {when}", { when: ago(c.at) }); return (
        <li key={c.id}><Icon name={h.bad ? "alert" : "server"} /><span><b>{name}</b>{h.on ? <small><b className="good">{h.text}</b> · {change}</small> : <><small className={h.bad ? "error" : ""}>{h.text}</small><small>{c.seen ? t("Last connected {when}", { when: ago(c.seen) }) : change}</small></>}</span>
          <button type="button" aria-label={t("Address of {name}", { name })} onClick={() => { setAddress(c.address); setPage({ address: c }); }}>{t("Address…")}</button>
          <button type="button" aria-label={t("Remove {name}", { name })} onClick={() => setPage({ remove: c })}>{t("Remove…")}</button></li>); })}</ul>
      {about}
    </Modal>);
}
