// What tells the user that something has happened, or is about to.
import { useEffect, useRef, useState } from "react";
import { t } from "./i18n";
import type { Retry } from "./term";
import { Strip } from "./moves";
import { Icon } from "./ui";

export interface Said { id: number; text: string; error: boolean; n: number; act?: { label: string; run: () => void } }

/** Those that are not errors go by themselves, but never from under the pointer or the keyboard, behind a dialog, or while the user is in another program. */
function Toast({ x, busy, close, gone }: { x: Said; busy: boolean; close: (id: number) => void; gone: () => void }) {
  const [held, setHeld] = useState(false), [out, setOut] = useState(false), box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (x.error || held || busy) return;
    const h = setTimeout(() => setOut(true), x.act ? 8000 : 5000);
    return () => clearTimeout(h);
  }, [x.id, x.error, x.act, held, busy]);
  useEffect(() => { setOut(false); }, [x.id]);
  useEffect(() => { if (!out) return; const h = setTimeout(() => close(x.id), 140); return () => clearTimeout(h); }, [out, x.id, close]);
  const leave = () => { const at = document.activeElement; if (!at || at === document.body || box.current!.contains(at)) gone(); close(x.id); };
  return <div ref={box} className={`toast${x.error ? " bad" : ""}${out ? " out" : ""}`} onPointerEnter={() => setHeld(true)} onPointerLeave={() => setHeld(!!box.current?.contains(document.activeElement))} onFocus={() => setHeld(true)} onBlur={() => setHeld(false)}>
    <span role={x.error ? "alert" : undefined}>{x.text}{x.n > 1 && ` (${x.n})`}</span>
    {x.act && <button className="act" onClick={() => { leave(); x.act!.run(); }}>{x.act.label}</button>}
    <button aria-label={t("Close")} onClick={leave}><Icon name="close" /></button></div>;
}
export const Toasts = ({ list, ...p }: { list: Said[]; busy: boolean; close: (id: number) => void; gone: () => void }) =>
  // The words are in one place that is always there; a new one each time is often not read.
  <><div className="hear" role="status" aria-atomic="false">{list.filter((x) => !x.error).map((x) => <p key={x.id}>{x.text}{x.n > 1 && ` (${x.n})`}</p>)}</div>
    <div className="toasts">{list.map((x) => <Toast key={`${x.error}:${x.text}`} x={x} {...p} />)}</div></>;

/** Tells when all that ran is over. skip: those that were told of already. */
export function useEnded(list: { run: string; term: string; state: string }[], mine: (term: string) => boolean, inSight: boolean, tell: (n: number, bad: number, inSight: boolean) => void, skip?: Set<string>) {
  const live = useRef(new Set<string>()), over = useRef({ n: 0, bad: 0 });
  useEffect(() => {
    for (const x of list) {
      if (x.state === "running") { if (mine(x.term)) live.current.add(x.run); }
      else if (live.current.delete(x.run) && !skip?.delete(x.run) && x.state !== "stopped") { over.current.n++; if (x.state !== "done") over.current.bad++; }
    }
    if (live.current.size || !over.current.n) return;
    const { n, bad } = over.current;
    over.current = { n: 0, bad: 0 };
    tell(n, bad, inSight);
  }, [list]);
}

/** A connection that was lost: when it is tried again, and a way to do it now or not at all. */
export function RetryStrip({ next, now, stop }: { next?: Retry; now: () => void; stop: () => void }) {
  const [, tick] = useState(0);
  useEffect(() => { if (!next) return; const h = setInterval(() => tick((n) => n + 1), 1000); return () => clearInterval(h); }, [next]);
  const left = next ? Math.max(0, Math.round((next.at - Date.now()) / 1000)) : 0;
  return <div className="retry" role="group" aria-label={t("Connects again by itself")}><i className="dot again" />
    <span>{next ? <>{t("Connects again in {n} s", { n: left })}<small>{t("Attempt {n} of {of}", { n: next.n, of: next.of })}</small></> : t("Connects again by itself")}</span>
    <button className="primary" onClick={now}>{t("Connect now")}</button><button onClick={stop}>{t("Stop")}</button></div>;
}

/** What is wrong with the name in the prompt, for the eye and for the ear. */
export const wrongText = (met: "other" | "moved", now: string, usual: string) => (met === "moved" ? t("You are now on {name}, not on {usual}.", { name: now, usual }) : t("This is {name}, not {usual}.", { name: now, usual }));
/** Production equipment that has another name than expected. It stays until it is dealt with, and keeps nobody from typing. */
export function WrongStrip({ met, now, usual, right, hide, leave, back }: { met: "other" | "moved"; now: string; usual: string; right: () => void; hide: () => void; leave: () => void; back: () => void }) {
  return <Strip kind="warned" label={t("Another device than expected")} back={back}><Icon name="alert" />
    <span><b>{wrongText(met, now, usual)}</b><small>{met === "moved" ? t("What you type goes to {name}.", { name: now }) : t("If it is the right one, the name is remembered.")}</small></span>
    <span className="does">{met === "moved" ? <button onClick={hide}>{t("Understood")}</button> : <><button onClick={right}>{t("It is the right one")}</button><button className="primary" onClick={leave}>{t("Disconnect")}</button></>}</span></Strip>;
}
