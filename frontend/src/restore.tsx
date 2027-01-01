// Putting back a backup: choosing it, what it means, and what happened.
import { Application } from "@wailsio/runtime";
import { useEffect, useState } from "react";
import { api, message, type BackupInfo, type DataState, type Restored } from "./api";
import { locale, t } from "./i18n";
import { Modal, Row } from "./ui";

export const day = (at: number) => new Date(at).toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" });

/** What must be typed before a chosen backup can be put back. */
export const missing = (info: BackupInfo | null, password: string, lock = false, lockPassword = "") =>
  !info || (info.password && !password) || (lock && !lockPassword);

/** Chooses a backup and asks for its password. The file itself is known by the core only. */
export function BackupFields({ pick, info, set, password, setPassword }: { pick: () => Promise<BackupInfo | null>; info: BackupInfo | null; set: (i: BackupInfo | null) => void; password: string; setPassword: (p: string) => void }) {
  const [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  const choose = () => {
    setErr(""); setBusy(true);
    pick().then((i) => { if (i) { set(i); setPassword(""); } }, (e) => { set(null); setErr(message(e)); }).finally(() => setBusy(false));
  };
  return <>
    {info && <p role="status">{t("The backup {name} from {date}.", { name: info.name, date: day(info.at) })}</p>}
    {err && <p className="error" role="alert">{err}</p>}
    <p><button type="button" data-first="" disabled={busy} onClick={choose}>{info ? t("Choose another…") : t("Choose the backup…")}</button></p>
    {info?.password && <Row label={t("Password for the backup")} hint={t("The password for the data that was chosen before the backup was made.")}><input type="password" autoComplete="off" maxLength={256} value={password} onChange={(e) => setPassword(e.target.value)} /></Row>}
    {info?.encrypted && <p className="note">{t("After this, the password for the data is the one from when the backup was made.")}</p>}
  </>;
}

/** What is in a backup, and what is not. */
export const Lacks = () => <details className="fold"><summary>{t("What is in a backup?")}</summary>
  <p className="note">{t("Sessions, folders, login profiles, scripts, commands, saved configurations and settings, also the password for the lock.")}</p>
  <p className="note">{t("Not passwords in the keychain, the list of host keys, or logs. They stay as they are on this computer. On another computer the passwords must be typed again, and saved configurations cannot be opened.")}</p></details>;

export function RestoreDialog({ onClose }: { onClose: () => void }) {
  const [state, setState] = useState<DataState | null>(null), [sync, setSync] = useState(false), [lock, setLock] = useState(false), [err, setErr] = useState("");
  const [info, setInfo] = useState<BackupInfo | null>(null), [pw, setPw] = useState(""), [lockPw, setLockPw] = useState("");
  const load = () => api.data().then(setState, (e) => setErr(message(e)));
  useEffect(() => {
    void load();
    api.sync().then((s) => setSync(s.on), () => {});
    api.lockState().then((l) => setLock(l.set), (e) => setErr(message(e)));
  }, []);
  if (state?.ready) return (
    <Modal key="ready" describe title={t("The backup is ready")} onClose={onClose} submit={t("Quit GeekTerm")} cancel={t("Later")} onSubmit={() => Application.Quit()}
      extra={<button type="button" onClick={() => void api.cancelRestore().then(load, (e) => setErr(message(e)))}>{t("Do not put it back")}</button>}>
      {err && <p className="error" role="alert">{err}</p>}
      <p>{t("The backup from {date} is put back the next time GeekTerm starts. Quit GeekTerm, and open it again.", { date: day(state.ready) })}</p>
      <p>{t("Until then you use the data you have. All of it is kept.")}</p>
    </Modal>);
  return (
    <Modal key="choose" title={t("Put back a backup")} onClose={onClose} submit={t("Put back")} disabled={!state || missing(info, pw, lock, lockPw)}
      onSubmit={async () => { await api.restore(lockPw, pw); await load(); }}>
      {err && <p className="error" role="alert">{err}</p>}
      <p>{info ? t("What you have now is replaced by the backup from {date}. A copy of it is kept.", { date: day(info.at) }) : t("Choose the file that was made with “Back up database…”. You see what happens before anything is changed.")}</p>
      <BackupFields pick={api.pickBackup} info={info} set={setInfo} password={pw} setPassword={setPw} />
      {info && !info.encrypted && state?.encrypted && <p className="error">{t("The backup is not encrypted. Encrypt the data again afterwards, under Data on this computer.")}</p>}
      {info && lock && <Row label={t("Password for the lock")} hint={t("The one you have now. After this, the one in the backup counts, if it has one.")}><input type="password" autoComplete="off" maxLength={256} value={lockPw} onChange={(e) => setLockPw(e.target.value)} /></Row>}
      {info && sync && <p className="note">{t("The synchronisation is turned off. When you turn it on again, the backup and the other computers are put together. Nothing is deleted on them, and what was deleted since the backup comes back.")}</p>}
      <Lacks />
    </Modal>);
}

/** Told once, after the start that did it. */
export function RestoredDialog({ v, onClose }: { v: Restored; onClose: () => void }) {
  return <Modal describe title={v.failed ? t("The backup was not put back") : v.empty ? t("GeekTerm has begun again") : t("The backup is put back")} onClose={() => { void api.restoreSeen().catch(() => {}); onClose(); }}>
    {v.failed ? <><p>{t("The data is as it was before.")}</p><p className="error">{message(v.failed)}</p></> : <>
      <p>{v.empty ? t("The data is empty.") : t("You now use the backup from {date}.", { date: day(v.at) })}</p>
      {v.kept && <><p>{t("What was there before is kept in this folder:")}</p><p className="mono finger">{v.kept}</p>
        <p className="note">{t("To go back to it, choose the file geekterm.db in it under File > Put Back a Backup. It can be deleted under Data on this computer.")}</p></>}
      {v.sync && <p>{t("The synchronisation is off. Turn it on again under File > Synchronise with Other Computers.")}</p>}
      {v.quiet && <p>{t("Nothing in a backup starts by itself. The schedules are turned off, no sessions open when GeekTerm starts, and local terminals use the standard shell. Turn on again what you want.")}</p>}
      {!!v.legacy && <p>{t("Permission to use old encryption does not come along from a backup. Sessions that had it: {n}. Allow it again in those whose equipment cannot be upgraded.", { n: v.legacy })}</p>}
      {!!v.programs && <p className="error">{t("Sessions and folders that start a program on this computer to connect: {n}. If the backup is not your own, look at Proxy command in them before you connect.", { n: v.programs })}</p>}</>}
  </Modal>;
}

/** The file with the key, as the core names it. */
export const keyOf = (path: string) => path.replace(/\.[^.\\/]*$/, "") + ".key";

/** An encrypted backup is of no use without two things, so this does not go away by itself. */
export function BackupDone({ path, onClose }: { path: string; onClose: () => void }) {
  return <Modal describe title={t("Backup saved")} onClose={onClose}>
    <p>{t("The backup is encrypted. To put it back you need both files, and the password for the data:")}</p>
    <p className="mono finger">{path}</p><p className="mono finger">{keyOf(path)}</p>
    <p className="note">{t("Always keep the two together. It is put back under File > Put Back a Backup.")}</p>
  </Modal>;
}
