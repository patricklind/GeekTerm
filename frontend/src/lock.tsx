// The lock: hides everything in the window until the password is typed.
import { Events } from "@wailsio/runtime";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { api, message, type LockState } from "./api";
import { t } from "./i18n";
import { setShut, useShut } from "./shut";
import { CopyButton, Modal, Row } from "./ui";

export function Guard({ first, children }: { first: LockState; children: ReactNode }) {
  const shut = useShut(), [state, setState] = useState(first), [seen, setSeen] = useState(!first.locked);
  useEffect(() => {
    let turn = 0;
    const look = () => { const n = ++turn; api.lockState().then((s) => { if (n === turn) { setState(s); setShut(s.locked); } }, () => {}); };
    look(); // it may have changed since the page was loaded
    return Events.On("changed", (e) => { if (e.data === "lock") look(); });
  }, []);
  useEffect(() => { if (!shut) setSeen(true); }, [shut]);
  // The core counts the time without use, and is told when there is some.
  useEffect(() => {
    if (!state.set || !state.minutes || shut) return;
    let last = 0;
    const used = () => { const now = Date.now(); if (Math.abs(now - last) > 5000) { last = now; void api.active().catch(() => {}); } };
    const kinds = ["pointermove", "pointerdown", "keydown", "wheel"] as const;
    kinds.forEach((k) => addEventListener(k, used, { capture: true, passive: true }));
    return () => kinds.forEach((k) => removeEventListener(k, used, { capture: true }));
  }, [state, shut]);
  return <>
    {seen && <div className={shut ? "hidden-by-lock" : undefined} inert={shut}>{children}</div>}
    {shut && <LockScreen />}
  </>;
}

const windows = typeof navigator !== "undefined" && navigator.platform.startsWith("Win"), mac = typeof navigator !== "undefined" && navigator.platform.startsWith("Mac");

/** How to get past a password that is forgotten. The line is only shown, not run. */
export function Way({ line, win = windows }: { line: string; win?: boolean }) {
  return <div className="note"><p>{t("The lock can be taken away. Sessions and settings are kept.")}</p>
    <ol><li>{t("Copy this line:")} <code className="finger">{line}</code> {line && <CopyButton text={line} />}</li>
      <li>{mac ? t("Quit GeekTerm with Cmd+Q. This closes the terminals.") : t("Quit GeekTerm with File > Quit. This closes the terminals.")}</li>
      <li>{win ? t("Press Windows+R, paste the line and press Enter.") : t("Open the Terminal program of the computer, paste the line and press Enter.")}</li></ol></div>;
}

function LockScreen() {
  const ref = useRef<HTMLDialogElement>(null), input = useRef<HTMLInputElement>(null);
  const [v, setV] = useState(""), [err, setErr] = useState(""), [busy, setBusy] = useState(false), [help, setHelp] = useState(false), [line, setLine] = useState("");
  useEffect(() => { const d = ref.current!; d.showModal(); input.current?.focus(); return () => d.close(); }, []);
  const open = async (e: FormEvent) => {
    e.preventDefault();
    if (busy || !v) return;
    setBusy(true); setErr("");
    try { await api.openLock(v); setShut(false); } catch (x) { setErr(message(x)); setV(""); setTimeout(() => input.current?.focus()); } finally { setBusy(false); }
  };
  return (
    <dialog ref={ref} className="lock" aria-labelledby="lock-title" onCancel={(e) => e.preventDefault()} onKeyDown={(e) => { if (e.key === "Escape") e.preventDefault(); }}>
      <form onSubmit={open} autoComplete="off">
        <h2 id="lock-title">{t("GeekTerm is locked")}</h2>
        <p className="note">{t("Terminals stay connected, and logs and scripts go on.")}</p>
        <div className="open"><input ref={input} type="password" aria-label={t("Password for the lock")} placeholder={t("Password for the lock")} value={v} readOnly={busy} maxLength={256} onChange={(e) => setV(e.target.value)} />
          <button type="submit" className="primary" disabled={busy || !v}>{t("Unlock")}</button></div>
        {err && <p className="error" role="alert">{err}</p>}
        <button type="button" className="link" aria-expanded={help} onClick={() => { setHelp(!help); if (!line) api.forgetLock().then(setLine, (e) => setErr(message(e))); }}>{t("Forgotten the password?")}</button>
        {help && <Way line={line} />}
      </form>
    </dialog>
  );
}

export function LockDialog({ first, onClose }: { first: LockState; onClose: () => void }) {
  const [now, setNow] = useState(""), [next, setNext] = useState(""), [again, setAgain] = useState(""), [minutes, setMinutes] = useState(first.set ? first.minutes : 10);
  const times = [...new Set([0, 1, 2, 5, 10, 15, 30, 60, 120, minutes])].sort((a, b) => a - b);
  return (
    <Modal title={t("Lock GeekTerm")} onClose={onClose} disabled={(first.set && !now) || next !== again || (!first.set && !next)}
      extra={first.set && <button type="button" disabled={!now} onClick={(e) => { const d = e.currentTarget.closest("dialog")!; void api.removeLock(now).then(onClose, (x) => { setBad(d, message(x)); }); }}>{t("Turn off the lock")}</button>}
      onSubmit={async () => { await api.setLock(now, next, minutes); onClose(); }}>
      <p className="note">{t("The lock hides all windows until the password is typed, also when GeekTerm starts. It forgets typed passwords and locks password managers. Terminals stay connected.")}</p>
      {first.set && <Row label={t("Password now")}><input data-first="" type="password" required maxLength={256} value={now} onChange={(e) => { e.target.setCustomValidity(""); setNow(e.target.value); }} /></Row>}
      <Row label={first.set ? t("New password") : t("Password")} hint={first.set ? t("Leave it empty to keep the one you have.") : t("At least 6 characters. Not one you use elsewhere.")}><input data-first={first.set ? undefined : ""} type="password" minLength={6} maxLength={256} value={next} onChange={(e) => setNext(e.target.value)} /></Row>
      <Row label={t("The same once more")} hint={again && next !== again ? t("The two are not the same.") : undefined}><input type="password" maxLength={256} value={again} onChange={(e) => setAgain(e.target.value)} /></Row>
      <Row label={t("Lock by itself")}><select value={minutes} onChange={(e) => setMinutes(Number(e.target.value))}>{times.map((n) => <option key={n} value={n}>{n === 0 ? t("Never") : n === 1 ? t("After 1 minute without use") : t("After {n} minutes without use", { n })}</option>)}</select></Row>
      <p className="note">{t("The lock is for someone who passes by. It does not protect against a person who can use your account on this computer.")}</p>
    </Modal>
  );
}
/** Shown at the field, as the button is not the one that saves. */
function setBad(d: HTMLDialogElement, text: string) {
  const el = d.querySelector<HTMLInputElement>("input[required]");
  el?.setCustomValidity(text);
  el?.reportValidity();
}
