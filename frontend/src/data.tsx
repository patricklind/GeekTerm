// Where the data is, how it is protected, and how it is kept alike on several
// computers. The welcome uses the same parts.
import { Events } from "@wailsio/runtime";
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from "react";
import { api, message, type DataState, type Place, type SyncState } from "./api";
import { ago } from "./ago";
import { t } from "./i18n";
import { Meet, NearDialog, type Stage } from "./near";
import { day } from "./restore";
import { Icon, Modal, Row } from "./ui";

export const LEAST = 12;

/** A file cannot be from the future: one of the two clocks is wrong. */
export const clockWrong = (at: number, now = Date.now()) => at - now > 600_000;

/** One of several, with room to say what it means. */
export function Choice({ name, on, pick, icon, title, note, tag, disabled, children }: { name: string; on: boolean; disabled?: boolean; pick: () => void; icon: string; title: string; note?: ReactNode; tag?: string; children?: ReactNode }) {
  return <div className={`choice${on ? " on" : ""}`}>
    <label><input type="radio" name={name} checked={on} disabled={disabled} onChange={pick} /><Icon name={icon} /><span><b>{title}{tag && <em>{tag}</em>}</b>{note && <small>{note}</small>}</span></label>
    {on && children && <div className="more">{children}</div>}
  </div>;
}

export interface NewPassword { a: string; b: string }
export const good = (p: NewPassword) => [...p.a].length >= LEAST && p.a === p.b;

/** A new password, typed twice. */
export function PasswordPair({ v, set, label, first }: { v: NewPassword; set: (v: NewPassword) => void; label: string; first?: boolean }) {
  const short = v.a !== "" && [...v.a].length < LEAST, apart = v.b !== "" && v.a !== v.b;
  return <>
    <Row label={label} hint={short ? t("{n} more characters", { n: LEAST - [...v.a].length }) : t("At least {n} characters. A few words are easier to remember than signs.", { n: LEAST })}><input data-first={first ? "" : undefined} type="password" autoComplete="new-password" maxLength={256} value={v.a} onChange={(e) => set({ ...v, a: e.target.value })} /></Row>
    <Row label={t("The same once more")} hint={apart ? t("The two are not the same.") : undefined}><input type="password" autoComplete="new-password" maxLength={256} value={v.b} onChange={(e) => set({ ...v, b: e.target.value })} /></Row>
  </>;
}

export const Forget = () => <p className="note">{t("Keep the password in your password manager. Nobody can open the data without it, not even with a new version of GeekTerm.")}</p>;

/** What the encryption covers, and what it does not. */
export const Covers = () => <p className="note">{t("Hosts, user names, notes, commands and everything else in the database are encrypted. Logs, the list of host keys and files that you save yourself are not.")}</p>;

// ---- several computers ----

export interface SyncChoice { dir: string; join: boolean | null; password: string; ready: boolean; /** Directly: then the two computers meet here, and nothing is left to send. */ near: boolean; stage: Stage }

/** Choosing a folder and a password. tell is called with what is chosen. */
export function SyncForm({ tell, same, off, met }: { tell: (c: SyncChoice) => void; /** A password that may be used here too. */ same?: string; /** Shows the choice not to. */ off?: string; /** Called when this computer has met another. */ met: (name: string) => void }) {
  const [places, setPlaces] = useState<Place[] | null>(null), [own, setOwn] = useState(""), [dir, setDir] = useState("");
  const [join, setJoin] = useState<boolean | null>(null), [err, setErr] = useState(""), [pw, setPw] = useState(""), [pair, setPair] = useState<NewPassword>({ a: "", b: "" }), [reuse, setReuse] = useState(!!same);
  const name = useId(), turn = useRef(0), [near, setNear] = useState(false), [stage, setStage] = useState<Stage>(""), [state, load] = useSync(), busy = stage === "busy";
  useEffect(() => { api.syncPlaces().then((l) => setPlaces(l ?? []), () => setPlaces([])); }, []);
  const [agree, setAgree] = useState(false), [moved, setMoved] = useState("");
  const look = useCallback((d: string) => {
    const n = ++turn.current;
    setNear(false); setDir(d); setJoin(null); setErr(""); setAgree(false); setMoved("");
    if (d) api.syncLook(d).then((j) => { if (n === turn.current) setJoin(j); }, (e) => { if (n === turn.current) setErr(message(e)); });
  }, []);
  const password = join ? pw : reuse && same ? same : pair.a;
  const ready = !!dir && join !== null && (join ? pw !== "" : reuse && same ? true : good(pair));
  useEffect(() => tell({ dir, join, password, ready, near, stage }), [dir, join, password, ready, near, stage]);
  const aside = () => api.syncSetAside(dir).then((to) => { look(dir); setPw(""); setMoved(to); }, (e) => setErr(message(e)));
  const browse = () => api.syncPick().then((d) => { if (d) { setOwn(d); look(d); } }, (e) => setErr(message(e)));
  const below = <>
    {err && <p className="error" role="alert">{err} <button type="button" className="link" onClick={() => look(dir)}>{t("Try again")}</button></p>}
    {join === true && <><p role="status">{t("Another computer is synchronised here already. Type the password that was chosen there.")}</p>
      <Row label={t("Password for the synchronisation")}><input type="password" autoComplete="off" maxLength={256} value={pw} onChange={(e) => setPw(e.target.value)} /></Row>
      <p className="note">{t("What this computer has is kept, and put together with what is there.")}</p>
      <details className="fold"><summary>{t("Forgotten the password?")}</summary>
        <p className="note">{t("Go to a computer that takes part already. Choose a new password there under File > Synchronise with Other Computers > Change password. The old one is not needed for that.")}</p>
        <p className="note">{t("Is there no such computer left? Then nobody can open the files. They can be moved to a folder of their own, so that you can start again with what is on this computer. Computers that still take part will stop, and must join again.")}</p>
        <label className="agree"><input type="checkbox" checked={agree} onChange={(e) => setAgree(e.target.checked)} />{t("No computer that takes part is left")}</label>
        <p><button type="button" className="danger" disabled={!agree} onClick={() => void aside()}>{t("Move the old files and start again")}</button></p></details></>}
    {moved && <p className="note" role="status">{t("The old files are kept in {dir}.", { dir: moved })}</p>}
    {join === false && <><p role="status">{t("This is the first computer in this folder. Choose a password; the other computers will ask for it.")}</p>
      {same && <label className="agree"><input type="checkbox" checked={reuse} onChange={(e) => setReuse(e.target.checked)} />{t("Use the same password as for the data on this computer")}</label>}
      {!(reuse && same) && <PasswordPair label={t("Password for the synchronisation")} v={pair} set={setPair} />}
      <p className="note">{t("Have you turned it on at another computer? Then wait until the folder GeekTerm has arrived here, and look again.")} <button type="button" className="link" onClick={() => look(dir)}>{t("Look again")}</button></p></>}
  </>;
  if (!places) return <p className="note">{t("Looking for cloud programs…")}</p>;
  return <div className="choices" role="radiogroup" aria-label={t("Synchronise with other computers")}>
    {off && <Choice name={name} disabled={busy} on={dir === "" && !near} pick={() => { look(""); }} icon="terminal" title={off} note={t("You can turn it on later in the settings.")} />}
    <Choice name={name} on={near} pick={() => { look(""); setNear(true); }} icon="net" title={t("Directly between the computers")} note={t("Over the local network, or a VPN such as Tailscale. No cloud, and no server. Changes only go over while GeekTerm is open on both computers. Are they never on at the same time? Choose a cloud folder instead.")}>{state && <Meet state={state} load={load} met={met} stage={setStage} />}</Choice>
    {places.map((p) => <Choice key={p.path} name={name} disabled={busy} on={dir === p.path} pick={() => look(p.path)} icon="cloud" title={p.name} note={p.path}>{below}</Choice>)}
    <Choice name={name} disabled={busy} on={dir !== "" && dir === own} pick={() => (own ? look(own) : void browse())} icon="folder" title={t("Another folder")} note={own || (places.length ? t("Any folder that is the same on all your computers, such as one on a company server.") : t("No iCloud Drive, OneDrive, Google Drive or Dropbox was found. Choose the folder yourself."))}>{below}<p><button type="button" onClick={() => void browse()}>{t("Choose another…")}</button></p></Choice>
  </div>;
}

const lacks = (what: string) => ({
  password: t("its password is in the keychain of another computer"),
  passphrase: t("the passphrase of its key is in the keychain of another computer"),
  proxyCommand: t("another computer starts a program to reach it"),
  legacy: t("another computer allows older, weaker encryption for it"),
  plaintext: t("another computer allows it without encryption"),
})[what] ?? what;

export function useSync() {
  const [state, setState] = useState<SyncState | null>(null);
  const load = useCallback(() => api.sync().then(setState, () => {}), []);
  useEffect(() => { void load(); return Events.On("changed", (e) => { if (e.data === "sync") void load(); }); }, [load]);
  return [state, load] as const;
}

export function SyncDialog({ onClose }: { onClose: () => void }) {
  const [state, load] = useSync(), [choice, setChoice] = useState<SyncChoice | null>(null), [page, setPage] = useState<"" | "password" | "off">("");
  const [pair, setPair] = useState<NewPassword>({ a: "", b: "" }), [all, setAll] = useState(false), [busy, setBusy] = useState(false), [greet, setGreet] = useState<string | null>(null);
  useEffect(() => { const h = setInterval(() => void load(), 5000); return () => clearInterval(h); }, [load]);
  if (!state) return null;
  // It is on before the two have met, and off again if that fails.
  if (!state.on || choice?.stage) return (
    <Modal key="new" title={t("Synchronise with other computers")} onClose={onClose} wide cancel={choice?.near ? t("Close") : undefined} submit={choice?.join ? t("Join") : t("Turn on")} disabled={!choice?.ready}
      onSubmit={choice?.near ? undefined : async () => { await api.syncStart(choice!.dir, choice!.password, !!choice!.join); await load(); }}>
      <p>{t("Have the same sessions and settings on all your computers. What is sent is encrypted, and GeekTerm has no server.")}</p>
      <SyncForm tell={setChoice} met={(n) => { setGreet(n); setChoice(null); void load(); }} />
      <Travels />
    </Modal>);
  if (page === "password") return (
    <Modal key="password" title={t("New password for the synchronisation")} onClose={() => setPage("")} disabled={!good(pair)} onSubmit={async () => { await api.syncPassword(pair.a); setPair({ a: "", b: "" }); setPage(""); }}>
      <PasswordPair first label={t("New password")} v={pair} set={setPair} />
      <p className="note">{t("Computers that take part already go on without it. Has somebody else got the password or one of the computers? Then turn the synchronisation off, delete the files, and start again: that makes a new key.")}</p>
    </Modal>);
  if (page === "off") return (
    <Modal key="off" title={t("Turn off the synchronisation?")} onClose={() => setPage("")} danger submit={t("Turn off")} onSubmit={async () => { await api.syncStop(all); setPage(""); await load(); }}>
      <p>{t("Everything stays on this computer. Changes no longer go to the others, or come from them.")}</p>
      {!state.direct && <label className="agree"><input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} />{t("Also delete the files in the folder, so that it ends for all computers")}</label>}
    </Modal>);
  if (state.direct) return <NearDialog greet={greet} state={state} load={load} onClose={onClose} off={() => { setAll(false); setPage("off"); }} about={<><Troubles state={state} /><Travels /></>} />;
  return (
    <Modal key="on" title={t("Synchronise with other computers")} onClose={onClose} wide extra={<>
      <button type="button" onClick={() => setPage("password")}>{t("Change password…")}</button><button type="button" onClick={() => { setAll(false); setPage("off"); }}>{t("Turn off…")}</button></>}>
      <div className={`health${state.error ? " bad" : ""}`} role="status"><Icon name={state.error ? "alert" : "cloud"} /><span><b>{state.error ? t("Something is in the way") : t("The computers are kept alike")}</b>
        <small>{state.error ? message(state.error) : (state.last ? t("Last looked at {when}", { when: ago(state.last) }) : t("It has not looked yet"))}</small></span>
        <button type="button" disabled={busy} onClick={() => { setBusy(true); void api.syncNow().catch(() => {}).then(load).finally(() => setBusy(false)); }}>{busy ? t("Working…") : t("Synchronise now")}</button></div>
      {state.damaged && <p className="note" role="status">{t("The file of this computer in the folder cannot be read. It is damaged, or the cloud program has not fetched it yet. Wait if it is on its way. Otherwise make it again from the data on this computer; the old file is kept. If you have put back an old backup, what only the file had will be missing.")} <button type="button" className="link" disabled={busy} onClick={() => { setBusy(true); void api.syncRemake().catch(() => {}).then(load).finally(() => setBusy(false)); }}>{t("Make the file again")}</button></p>}
      <dl><dt>{t("Folder")}</dt><dd>{state.kind && `${state.kind} · `}{state.dir}</dd>
        <dt>{t("Other computers")}</dt><dd>{state.others.length ? state.others.map((o, i) => <div key={i}>{o.name || t("No name")} · {t("last change {when}", { when: ago(o.at) })}</div>) : t("None yet. Turn it on at another computer with the same folder and password.")}</dd></dl>
      <Troubles state={state} />
      <Travels />
    </Modal>);
}

/** What the user has to do something about. */
const Troubles = ({ state }: { state: SyncState }) => <>
      {state.others.some((o) => clockWrong(o.at)) && <p className="error" role="alert">{t("The clock of this computer and the one of {name} are not alike. Set them right. Until then an older change can win over a newer one.", { name: state.others.filter((o) => clockWrong(o.at)).map((o) => o.name || t("No name")).join(", ") })}</p>}
      {state.missing.length > 0 && <details className="fold"><summary>{t("{n} things must be given on this computer too", { n: state.missing.length })}</summary><ul>{state.missing.map((m, i) => <li key={i}><b>{m.name}</b>: {lacks(m.what)}</li>)}</ul></details>}
      {state.skipped.length > 0 && <details className="fold"><summary>{t("{n} things could not be used here", { n: state.skipped.length })}</summary><ul>{state.skipped.map((m, i) => <li key={i}>{message(m)}</li>)}</ul></details>}
</>;

/** What is sent, and what never is. */
export const Travels = () => <details className="fold"><summary>{t("What is synchronised?")}</summary>
  <p className="note">{t("Sessions, folders, credential profiles, templates, proxies, colours, layouts, scripts, commands, keys, the scratchpad and most settings. When two computers have changed the same thing, the newest change wins.")}</p>
  <p className="note">{t("Not passwords in the keychain, host keys, logs, saved configurations, schedules, or permission to use weak encryption or start programs. They stay on the computer where they are.")}</p></details>;

// ---- this computer ----

/** There is no way around the password. This says what still works, and what is lost. */
export const Forgotten = () => <details className="fold"><summary>{t("Forgotten the password?")}</summary>
  <p className="note">{t("GeekTerm still opens here, because the key is in the keychain of this computer. But nobody can find or change the password, not even the makers of GeekTerm. If the keychain is lost too, so is the data.")}</p>
  <p className="note">{t("So bring what you have to safety now: turn on the synchronisation, which has a password of its own, or export the sessions. Then join from another computer, or import them there.")}</p>
  <p className="note">{t("Backups and copies made so far can only be opened on this computer. Saved configurations, schedules and logs do not come along.")}</p></details>;

export function DataDialog({ onClose, open }: { onClose: () => void; open: (action: string) => void }) {
  const [state, setState] = useState<DataState | null>(null), [page, setPage] = useState<"" | "on" | "off" | "password" | "old" | "kept">(""), [kept, setKept] = useState(""), [err, setErr] = useState("");
  const [now, setNow] = useState(""), [pair, setPair] = useState<NewPassword>({ a: "", b: "" });
  const load = useCallback(() => api.data().then(setState, (e) => setErr(message(e))), []);
  useEffect(() => { void load(); return Events.On("changed", (e) => { if (e.data === "data") void load(); }); }, [load]);
  const back = () => { setNow(""); setPair({ a: "", b: "" }); setPage(""); };
  const then = async (p: Promise<void>) => { await p; back(); await load(); };
  const move = async () => {
    setErr("");
    try {
      const c = await api.dataPick();
      if (!c) return;
      if (c.error || c.data) return setErr(c.error ? message(c.error) : t("There is GeekTerm data in the folder already. Choose an empty one."));
      await api.moveData(c.dir);
      await load();
    } catch (e) { setErr(message(e)); }
  };
  const stay = (dir: string) => void api.moveData(dir).then(load, (e) => setErr(message(e)));
  if (page === "on") return (
    <Modal key="on" title={t("Encrypt the data")} onClose={back} submit={t("Encrypt")} disabled={!good(pair)} onSubmit={() => then(api.encryptData(pair.a))}>
      <Covers />
      <PasswordPair first label={t("Password for the data")} v={pair} set={setPair} />
      <p className="note">{t("You are not asked for it each day: the key is in the keychain of this computer. The password is for a new computer, for a copy, or if the keychain is lost.")}</p>
      <Forget />
      <p className="note">{t("Copies that GeekTerm made before an upgrade, or when a backup was put back, are deleted if they are not encrypted.")}</p>
    </Modal>);
  if (page === "off") return (
    <Modal key="off" title={t("Stop encrypting the data?")} onClose={back} danger submit={t("Stop encrypting")} disabled={!now} onSubmit={() => then(api.decryptData(now))}>
      <p>{t("Whoever can read the files of this computer, or a copy of them, can then read your sessions.")}</p>
      <Row label={t("Password for the data")}><input data-first="" type="password" autoComplete="off" maxLength={256} value={now} onChange={(e) => setNow(e.target.value)} /></Row>
      <Forgotten />
    </Modal>);
  if (page === "password") return (
    <Modal key="password" title={t("New password for the data")} onClose={back} disabled={!now || !good(pair)} onSubmit={() => then(api.dataPassword(now, pair.a))}>
      <Row label={t("Password now")}><input data-first="" type="password" autoComplete="off" maxLength={256} value={now} onChange={(e) => setNow(e.target.value)} /></Row>
      <PasswordPair label={t("New password")} v={pair} set={setPair} />
      <p className="note">{t("Copies that you have made before keep the old password.")}</p>
      <Forgotten />
    </Modal>);
  if (page === "kept") return (
    <Modal key="kept" title={t("Delete the earlier data?")} onClose={back} danger submit={t("Delete")} onSubmit={() => then(api.deleteKept(kept))}>
      <p>{t("A backup, or empty data, has taken the place of this data. It is deleted for good:")}</p><p className="mono finger">{state?.kept.find((k) => k.name === kept)?.dir}</p>
    </Modal>);
  if (page === "old") return (
    <Modal key="old" title={t("Delete the old data?")} onClose={back} danger submit={t("Delete")} onSubmit={() => then(api.deleteOldData())}>
      <p>{t("The data was moved from here, and is no longer used:")}</p><p className="mono finger">{state?.old}</p>
      <p>{t("The database, logs and saved output in it are deleted. This cannot be undone. Other files in the folder stay.")}</p>
    </Modal>);
  return (
    <Modal key="all" title={t("Data on this computer")} onClose={onClose} wide>
      {err && <p className="error" role="alert">{err}</p>}
      {state && <>
        <h3>{t("Where it is")}</h3>
        <p className="mono finger">{state.dir}</p>
        {state.cloud && <p className="error">{t("The folder is in {name}. That can damage the data while GeekTerm uses it. Move it to a folder that is only on this computer.", { name: state.cloud })}</p>}
        {state.failed && <p className="error" role="alert">{t("It could not be moved:")} {message(state.failed)}</p>}
        {state.next ? <p role="status">{t("It is moved the next time GeekTerm starts, to:")} <span className="mono finger">{state.next}</span> <button type="button" className="link" onClick={() => stay(state.dir)}>{t("Do not move it")}</button></p>
        : state.fixed ? <p className="note">{t("The environment variable GEEKTERM_DATA_DIR decides where the data is, so it cannot be moved here.")}</p>
        : <div className="two"><button type="button" onClick={() => void move()}>{t("Move to another folder…")}</button>{state.dir !== state.standard && <button type="button" onClick={() => stay("")}>{t("Move to the standard folder")}</button>}</div>}
        {state.old && <p>{t("The old data is still in the folder it was moved from.")} <button type="button" className="link" onClick={() => setPage("old")}>{t("Delete it…")}</button></p>}
        <h3>{t("Encryption")}</h3>
        <div className="health" role="status"><Icon name={state.encrypted ? "lock" : "unlock"} /><span><b>{state.encrypted ? t("The data is encrypted") : t("The data is not encrypted")}</b><small>{state.encrypted ? t("AES-256. The key is in the keychain of this computer.") : t("Passwords are not in it, but hosts, user names and notes are.")}</small></span>
          {!state.encrypted && <button type="button" className="primary" onClick={() => setPage("on")}>{t("Encrypt…")}</button>}</div>
        {state.encrypted && <div className="two"><button type="button" onClick={() => setPage("password")}>{t("Change password…")}</button><button type="button" onClick={() => setPage("off")}>{t("Stop encrypting…")}</button></div>}
        <Covers />
        <h3>{t("Backup")}</h3>
        {state.ready > 0 && <p role="status">{t("The backup from {date} is put back the next time GeekTerm starts. Quit GeekTerm, and open it again.", { date: day(state.ready) })} <button type="button" className="link" onClick={() => void api.cancelRestore().then(load, (e) => setErr(message(e)))}>{t("Do not put it back")}</button></p>}
        <div className="two"><button type="button" onClick={() => open("backup")}>{t("Back up database…")}</button>{!state.ready && <button type="button" onClick={() => open("restore")}>{t("Put back a backup…")}</button>}</div>
        {state.kept.map((k) => <p key={k.name}>{t("The data you had until {date} is kept.", { date: day(k.at) })} <button type="button" className="link" aria-label={`${t("Delete it…")} ${day(k.at)}`} onClick={() => { setKept(k.name); setPage("kept"); }}>{t("Delete it…")}</button></p>)}
      </>}
    </Modal>);
}
