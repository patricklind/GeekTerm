// The first time: where the data is to be, before anything is open, and then
// the few things that are good to decide at once. All of it can be skipped, and
// changed later in the settings.
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { api, message, type BackupInfo, type PlaceChoice, type Preferences, type SetupResult, type SetupState } from "./api";
import { Choice, Covers, Forget, good, PasswordPair, SyncForm, Travels, type NewPassword, type SyncChoice } from "./data";
import { LANGUAGES, t } from "./i18n";
import { BackupFields, missing } from "./restore";
import { Logo, Words } from "./ui";

const steps = () => [t("Your data"), t("Protection"), t("Several computers"), t("Ready")];

/** One step: the text, the choices, and the way on. */
function Step({ at, title, lead, children, next, back, skip, disabled, onNext, busyText }: { at?: number; title: string; lead: ReactNode; children?: ReactNode; next: string; back?: () => void; skip?: { text: string; go: () => void }; disabled?: boolean; onNext: () => Promise<void> | void; busyText?: string }) {
  const [busy, setBusy] = useState(false), [err, setErr] = useState(""), head = useRef<HTMLHeadingElement>(null), alive = useRef(true);
  useEffect(() => { alive.current = true; head.current?.focus(); return () => { alive.current = false; }; }, []);
  const go = async (e: FormEvent) => {
    e.preventDefault();
    if (busy || disabled) return;
    setBusy(true); setErr("");
    try { await onNext(); } catch (x) { if (alive.current) setErr(message(x)); } finally { if (alive.current) setBusy(false); }
  };
  return <form className="step" onSubmit={go} autoComplete="off">
    <Logo />
    {at !== undefined && <ol className="trail" aria-label={t("Step {n} of {m}", { n: at + 1, m: steps().length })}>{steps().map((s, i) => <li key={i} aria-current={i === at ? "step" : undefined} className={i < at ? "done" : undefined}>{s}</li>)}</ol>}
    <h1 ref={head} tabIndex={-1}>{title}</h1>
    <div className="lead">{lead}</div>
    <div className="body" inert={busy}>{children}</div>
    {err && <p className="error" role="alert">{err}</p>}
    <footer>{back && <button type="button" disabled={busy} onClick={back}>{t("Back")}</button>}<span className="grow" />
      {skip && <button type="button" disabled={busy} onClick={skip.go}>{skip.text}</button>}
      <button type="submit" className="primary" disabled={disabled} aria-disabled={busy || undefined}>{busy ? busyText ?? t("Working…") : next}</button></footer>
  </form>;
}

type Way = "" | "own" | "backup" | "empty";

/** Shown before the data is open. */
export function Gate({ first }: { first: SetupState }) {
  const [st, setSt] = useState(first), [own, setOwn] = useState<PlaceChoice | null>(null), [way, setWay] = useState<Way>(""), [out, setOut] = useState(false), [pw, setPw] = useState(""), [err, setErr] = useState("");
  const [info, setInfo] = useState<BackupInfo | null>(null), [backupPw, setBackupPw] = useState("");
  const { need } = st;
  const go = async (r: SetupResult) => {
    if (r.need) { setSt(await api.setup()); setWay(""); setOut(false); return; }
    location.hash = r.action ? encodeURIComponent(r.action) : "";
    location.reload();
  };
  const pick = () => api.setupPick().then((c) => { if (c) { setOwn(c); setWay("own"); setErr(""); } }, (e) => setErr(message(e)));
  const folder = !st.fixed && <Choice name="place" on={way === "own"} pick={() => (own ? setWay("own") : void pick())} icon="folder" title={t("Another folder")} note={own?.dir ?? t("Such as an encrypted disk, or a folder that already has GeekTerm data.")}>
    {own?.error && <p className="error" role="alert">{message(own.error)}</p>}
    {own?.data && !own.error && <p role="status">{t("There is GeekTerm data in this folder. It is opened, and nothing in it is changed.")}</p>}
    <button type="button" onClick={() => void pick()}>{t("Choose another…")}</button></Choice>;
  const backup = <Choice name="place" on={way === "backup"} pick={() => setWay("backup")} icon="file" title={t("Put back a backup")} note={need === "place" || need === "drive" ? t("A file that was made with “Back up database…”. The data is put in the standard folder.") : t("What is there now is kept in a folder beside it.")}>
    <BackupFields pick={api.setupPickBackup} info={info} set={setInfo} password={backupPw} setPassword={setBackupPw} /></Choice>;
  const empty = <Choice name="place" on={way === "empty"} pick={() => setWay("empty")} icon="plus" title={t("Start again with empty data")} note={t("The old data stays in {folder}, in case the password or a copy is found.", { folder: st.dir })} />;
  const wait = way === "own" ? !own || !!own.error : way === "backup" && missing(info, backupPw);
  const act = () => (way === "own" ? api.setupUse(own!.dir) : way === "backup" ? api.setupRestore(backupPw) : way === "empty" ? api.setupEmpty() : need === "place" ? api.setupUse("") : api.setupAgain()).then(go);
  const label = (or: string) => (way === "own" ? t("Use this folder") : way === "backup" ? t("Put back") : way === "empty" ? t("Start again") : or);
  let step: ReactNode;
  if (need === "key" && !out) step = <Step key="key" title={t("Type the password for the data")} lead={<p>{t("The data is encrypted, and the key is not in the keychain of this computer. That is so on a new computer, or when the keychain has been reset.")}</p>} next={t("Open")} disabled={!pw} onNext={() => api.setupUnlock(pw).then(go)} skip={{ text: t("I do not have the password"), go: () => { setOut(true); setWay("backup"); } }}>
    <input type="password" autoFocus autoComplete="off" aria-label={t("Password for the data")} placeholder={t("Password for the data")} maxLength={256} value={pw} onChange={(e) => setPw(e.target.value)} />
    <p className="note">{t("The key is put in the keychain again, so you are only asked this once.")}</p>
  </Step>;
  else if (need === "key") step = <Step key="out" title={t("Without the password")} lead={<p>{t("It is the password that was chosen when the data was encrypted, not the one for the lock or the computer. Look in your password manager first. Nobody can open the data without it, but nothing is deleted here.")}</p>} next={label("")} disabled={wait} back={() => { setOut(false); setWay(""); }} onNext={act}>
    <div className="choices" role="radiogroup" aria-label={t("Without the password")}>{backup}{folder}{empty}</div>
  </Step>;
  else if (need === "repair") step = <Step key="repair" title={t("The data cannot be opened")} lead={<><p className="error" role="alert">{message(st.problem)}</p><p>{t("It is in this folder, and nothing in it is changed:")}</p><p className="mono finger">{st.dir}</p></>} next={label(t("Try again"))} disabled={wait} onNext={act}>
    <div className="choices" role="radiogroup" aria-label={t("The data cannot be opened")}>
      <Choice name="place" on={way === ""} pick={() => setWay("")} icon="refresh" title={t("Try again")} note={t("When another program that used the data is closed, or a missing file is put back.")} />{backup}{folder}{empty}</div>
  </Step>;
  else if (need === "drive") step = <Step key="drive" title={t("The folder with the data is not there")} lead={<><p>{t("GeekTerm looked here:")}</p><p className="mono finger">{st.dir}</p><p>{t("Is it on a disk that must be connected or opened first?")}</p></>} next={label(t("Look again"))} disabled={wait} onNext={act}>
    <div className="choices" role="radiogroup" aria-label={t("The folder with the data is not there")}>
      <Choice name="place" on={way === ""} pick={() => setWay("")} icon="refresh" title={t("Look again")} note={t("When the disk is there.")} />{folder}{backup}</div>
  </Step>;
  else step = <Step key="place" at={0} title={t("Welcome to GeekTerm")} lead={<p>{t("GeekTerm needs no account and sends nothing to anybody. Your sessions are in a folder on this computer. Where is it to be?")}</p>} next={way === "backup" ? t("Put back") : t("Continue")} disabled={wait} onNext={act}>
    <div className="choices" role="radiogroup" aria-label={t("Your data")}>
      <Choice name="place" on={way === ""} pick={() => setWay("")} icon="terminal" title={t("The standard folder on this computer")} tag={t("Recommended")} note={st.standard} />{folder}{backup}</div>
    <p className="note">{t("Do not choose a folder in iCloud, OneDrive or Google Drive here. In a moment you can choose to synchronise through one of them, encrypted.")}</p>
  </Step>;
  return <main className="welcome">{step}{err && <p className="error" role="alert">{err}</p>}</main>;
}

/** What had the focus is gone. */
const land = (e: HTMLElement | null) => e?.focus();

/** Shown on top of the empty program to somebody who is new. */
export function Welcome({ fresh, prefs, save, run, done }: { /** It came by itself, and must not go away by accident. */ fresh: boolean; prefs: Preferences; save: (p: Partial<Preferences>) => Promise<void>; run: (action: string) => void; done: () => void }) {
  const ref = useRef<HTMLDialogElement>(null), [at, setAt] = useState(1);
  const [enc, setEnc] = useState(true), [sealed, setSealed] = useState(false), [pair, setPair] = useState<NewPassword>({ a: "", b: "" });
  const [sync, setSync] = useState<SyncChoice | null>(null), [synced, setSynced] = useState(""), [trouble, setTrouble] = useState("");
  useEffect(() => { const d = ref.current!; d.showModal(); return () => d.close(); }, []);
  useEffect(() => { api.data().then((s) => { if (s.encrypted) setSealed(true); }, () => {}); api.sync().then((s) => { if (s.on) setSynced(s.dir); }, () => {}); }, []);
  const end = async (action?: string) => { await api.welcomeSeen(); if (action) run(action); else done(); };
  const skip = { text: t("Skip the rest"), go: () => void end().catch(() => done()) };
  return <dialog ref={ref} className="welcome" aria-label={t("Welcome to GeekTerm")} onCancel={(e) => e.preventDefault()} onKeyDown={(e) => { if (e.key !== "Escape") return; e.preventDefault(); if (!fresh) done(); }}>
    {at === 1 && <Step key="1" at={1} title={t("Protect the data")} lead={<p>{t("Passwords are never in the data; they are in the keychain or your password manager. But it does hold the names and addresses of your equipment.")}</p>} next={t("Continue")} skip={skip} busyText={t("Encrypting…")} disabled={!sealed && enc && !good(pair)}
      onNext={async () => { if (enc && !sealed) { await api.encryptData(pair.a); setSealed(true); } setAt(2); }}>
      {sealed ? <p role="status">{t("The data is encrypted.")}</p> : <div className="choices" role="radiogroup" aria-label={t("Protect the data")}>
        <Choice name="enc" on={enc} pick={() => setEnc(true)} icon="lock" title={t("Encrypt the data")} tag={t("Recommended")} note={t("GeekTerm opens as before. The password is only for a new computer, a copy, or a lost keychain.")}>
          <PasswordPair label={t("Password for the data")} v={pair} set={setPair} /><Forget /></Choice>
        <Choice name="enc" on={!enc} pick={() => setEnc(false)} icon="unlock" title={t("Not now")} note={t("Then only the encryption of the disk protects it, if that is on.")} /></div>}
      <Covers />
    </Step>}
    {at === 2 && <Step key="2" at={2} title={t("Do you use several computers?")} lead={<p>{t("GeekTerm can keep them alike, directly over your network or through your own iCloud Drive, OneDrive or Google Drive. What is sent is encrypted.")}</p>} next={!synced && sync?.dir ? (sync.join ? t("Join") : t("Turn on")) : t("Continue")} skip={skip} busyText={t("Synchronising…")} back={() => setAt(1)} disabled={!synced && (!!sync?.near || !!sync?.dir && !sync.ready)}
      onNext={async () => {
        if (!synced && sync?.dir) {
          await api.syncStart(sync.dir, sync.password, !!sync.join);
          setSynced(sync.dir);
          setTrouble((await api.sync()).error);
        }
        setAt(3);
      }}>
      {synced ? <p role="status" tabIndex={-1} ref={land}>{t("The synchronisation is on.")}</p> : <SyncForm tell={setSync} met={() => setSynced("direct")} same={good(pair) && sealed ? pair.a : undefined} off={t("Only this computer")} />}
      <Travels />
    </Step>}
    {at === 3 && <Step key="3" at={3} title={t("GeekTerm is ready")} lead={<p>{t("Everything can be changed in the settings.")}</p>} next={t("Start")} back={() => setAt(2)} onNext={() => end()}>
      {trouble && <p className="error" role="alert">{t("The synchronisation is on, but something is in the way:")} {message(trouble)}</p>}
      <div className="looks">
        <label>{t("Language")}<select value={prefs.language} onChange={(e) => void save({ language: e.target.value as Preferences["language"] })}><option value="system">{t("Follow the system")}</option>{LANGUAGES.map(([v, n]) => <option key={v} value={v} lang={v}>{n}</option>)}</select></label>
        <label>{t("Theme")}<select value={prefs.theme} onChange={(e) => void save({ theme: e.target.value as Preferences["theme"] })}><option value="system">{t("Follow the system")}</option><option value="dark">{t("Dark")}</option><option value="light">{t("Light")}</option></select></label>
        <label>{t("New versions of GeekTerm")}<select value={prefs.updates} onChange={(e) => void save({ updates: e.target.value as Preferences["updates"] })}>{prefs.updates === "ask" && <option value="ask">{t("Not chosen: only when I ask")}</option>}<option value="tell">{t("Look once a day and tell me")}</option><option value="fetch">{t("Fetch them too, and ask before restarting")}</option><option value="off">{t("Only when I ask")}</option></select></label></div>
      <label className="agree"><input type="checkbox" checked={prefs.screenReader} onChange={(e) => void save({ screenReader: e.target.checked })} /><span>{t("I use a screen reader")}<small>{t("Lets it read the terminals. Can be changed under Settings, Terminal.")}</small></span></label>
      <h2>{t("Where do you want to begin?")}</h2>
      <div className="begin">
        <button type="button" onClick={() => void end("import")}><b>{t("Import sessions…")}</b><small>{t("From another program or a file.")}</small></button>
        <button type="button" onClick={() => void end("new-session")}><b>{t("New session")}</b><small>{t("A server or a switch that you connect to again.")}</small></button>
        <button type="button" onClick={() => void end("credentials")}><b>{t("Credential profiles…")}</b><small>{t("Logins from 1Password, Bitwarden, KeePassXC or the keychain.")}</small></button>
        <button type="button" onClick={() => void end("lock-setup")}><b>{t("Lock…")}</b><small>{t("Hide the windows when you leave the computer.")}</small></button></div>
    </Step>}
    <Words />
  </dialog>;
}
