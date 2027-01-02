// Small shared building blocks.
import { createContext, useContext, useEffect, useId, useLayoutEffect, useRef, useState, useSyncExternalStore, type FormEvent, type ReactNode } from "react";
import { message } from "./api";
import { whenOpen } from "./shut";
import { useWords } from "./spoken";
import { t } from "./i18n";
import { bytes, pace, type Sample, type Status } from "./logic";
import { Clipboard } from "@wailsio/runtime";

const paths: Record<string, string> = {
  undo: "M3 6.5h6.5a3.5 3.5 0 010 7H6M5.5 4L3 6.5 5.5 9", look: "M8 2a6 6 0 100 12c1.2 0 1.4-.9 1-1.6-.5-.9 0-1.9 1.1-1.9H12a2 2 0 002-2C14 4.5 11.3 2 8 2zM5 7.5h.01M7 4.8h.01M10.3 5.3h.01", keyboard: "M1.5 4h13v8h-13zM4 6.5h.01M6.7 6.5h.01M9.3 6.5h.01M12 6.5h.01M5 9.5h6", info: "M8 2a6 6 0 100 12A6 6 0 008 2zM8 7.5V11M8 5h.01",
  cloud: "M4.5 12.5a3 3 0 01-.3-6 4 4 0 017.7.6 2.7 2.7 0 01-.4 5.4z", lock: "M3.5 7h9v6.5h-9zM5.5 7V5a2.5 2.5 0 015 0v2", unlock: "M3.5 7h9v6.5h-9zM5.5 7V4.5a2.5 2.5 0 014.8-1", alert: "M8 2.5l6 11H2zM8 6.5v3.5M8 12h.01",
  guard: "M8 1.8l5 1.9v3.8c0 3.2-2.1 5.6-5 6.7-2.9-1.1-5-3.5-5-6.7V3.7z",
  plus: "M8 3v10M3 8h10", folder: "M2 4.5h4l1.5 1.5H14v6.5H2z", terminal: "M3 4l4 4-4 4M8.5 12H13", bolt: "M9 2L4 9h4l-1 5 5-7H8z",
  newfolder: "M8 12.5H2v-8h4l1.5 1.5H14V8M12 9.5v5M9.5 12h5",
  sidebar: "M2 3h12v10H2zM6 3v10", star: "M8 2.5l1.7 3.5 3.8.5-2.8 2.6.7 3.8L8 11l-3.4 1.9.7-3.8L2.5 6.5l3.8-.5z", right: "M2 3h12v10H2zM8 3v10", down: "M2 3h12v10H2zM2 8h12", net: "M8 5.5V8M3.5 10.5V8h9v2.5M6 2h4v3.5H6zM1.5 10.5h4V14h-4zM10.5 10.5h4V14h-4z",
  dots: "M3.5 8h.01M8 8h.01M12.5 8h.01", more: "M3 3h10v10H3zM3 5.5h10", less: "M5.5 5.5V3H13v7.5h-2.5M3 5.5h7.5V13H3z",
  graph: "M2 2.5v11h12M4.5 10l2.5-4 2.5 2.5L13 4", hops: "M3 11.5a1.5 1.5 0 100 .01M8 7.5a1.5 1.5 0 100 .01M13 3.5a1.5 1.5 0 100 .01M4.2 10.4l2.1-1.8M9.3 6.5L11.6 4.6", gauge: "M2.5 12a6 6 0 1111 0M8 10l2.5-3.5",
  up: "M8 13V3M4 7l4-4 4 4", refresh: "M13 8a5 5 0 11-1.5-3.6M13 2.5V5h-2.5", file: "M4 2h5l3 3v9H4zM9 2v3h3",
  diff: "M3 2h10v12H3zM8 4v4M6 6h4M6 11h4", play: "M5 3l8 5-8 5z", note: "M3 2h10v12H3zM5.5 5.5h5M5.5 8h5M5.5 10.5h3",
  close: "M4 4l8 8M12 4l-8 8", gear: "M8 5.5a2.5 2.5 0 100 5 2.5 2.5 0 000-5zM8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4", list: "M2.5 4h11M2.5 8h11M2.5 12h11", chevron: "M6 4l4 4-4 4", server: "M2.5 3h11v4h-11zM2.5 9h11v4h-11zM5 5h.01M5 11h.01", search: "M7 2.5a4.5 4.5 0 100 9 4.5 4.5 0 000-9zM10.3 10.3L14 14",
};
export const Icon = ({ name, fill }: { name: string; fill?: boolean }) => (
  <svg className="icon" viewBox="0 0 16 16" aria-hidden="true"><path d={paths[name]} fill={fill ? "currentColor" : "none"} /></svg>
);

/** How a terminal is doing, in words. Colour alone never says it. */
export const statusText = (): Record<Status, string> => ({ wait: t("Waiting for you"), connecting: t("Connecting"), again: t("Connects again by itself"), connected: t("Connected"), closed: t("Disconnected") });

// ---- the place in a list ----
type Rows = { children: ArrayLike<Element>; nextElementSibling: Element | null };
type Inside = { querySelectorAll(s: string): ArrayLike<Element> };
/** Where a button is: in which list and row, or by its name when it is in none. */
export interface Spot { list: number; row: number; button: number; name: string }
const LISTS = "ul.list, ol.steps", nameOf = (b: Element) => b.getAttribute("aria-label") ?? b.textContent ?? "";
const usable = (l: ArrayLike<Element>) => Array.from(l).filter((b) => !(b as HTMLButtonElement).disabled);
export function spotOf(box: Inside, b: Element): Spot {
  const li = b.closest("li"), list = li ? Array.from(box.querySelectorAll(LISTS)).indexOf(li.parentElement!) : -1;
  return { list, row: list < 0 ? -1 : Array.from(li!.parentElement!.children).indexOf(li!), button: list < 0 ? -1 : Array.from(li!.querySelectorAll<Element>("button")).indexOf(b), name: nameOf(b) };
}
/** The button at the spot now. The list may be another one by then: the same row, the one that took its place, or what follows the list. */
export function atSpot(box: Inside, s: Spot): Element | undefined {
  if (s.list < 0) return usable(box.querySelectorAll("button")).find((b) => nameOf(b) === s.name);
  const list = box.querySelectorAll(LISTS)[s.list] as unknown as Rows | undefined, rows = Array.from(list?.children ?? []);
  if (!rows.length) { const next = list?.nextElementSibling; return next?.tagName === "BUTTON" ? next : next?.querySelector<Element>("button") ?? undefined; }
  const same = rows.map((li) => li.querySelectorAll("button")[s.button]).filter((b) => b && nameOf(b) === s.name);
  const li = rows[Math.min(s.row, rows.length - 1)], all = li.querySelectorAll("button"), own = all[s.button];
  return same.includes(own) ? own : same[0] ?? usable(own ? [own] : [])[0] ?? usable(all)[0];
}
// What was pressed in a list that another dialog takes the place of for a while.
const spots = new Map<string, Spot>();
let shown = 0;
const watching = new Set<() => void>();
const count = (n: number) => { shown += n; watching.forEach((f) => f()); };
const watch = (f: () => void) => { watching.add(f); return () => { watching.delete(f); }; };
/** What is shown now: key, unless it must wait. */
export const turn = (had: string | undefined, key: string | undefined, blocked: boolean) => (had === key || !blocked ? key : undefined);
/** What comes by itself waits while a dialog is open, as it would take what is being typed there. When it is shown it stays, until there is another key. */
export function useTurn<T>(what: T | undefined, key: string | undefined, blocked: boolean): T | undefined {
  const open = useSyncExternalStore(watch, () => shown > 0), has = useRef<string | undefined>(undefined);
  has.current = turn(has.current, key, blocked || open);
  return has.current === undefined ? undefined : what;
}

/** Modal built on <dialog>: focus trapping, Escape and inert background are native. */
export function Modal({ title, children, onClose, onSubmit, submit, danger, disabled, wide, cancel, className = "", extra, guard, describe, also, onPage }: {
  /** Ask before what was typed is thrown away. */ guard?: boolean;
  /** Read the text aloud with the title. */ describe?: boolean;
  /** A second way to save; onSubmit gets true. */ also?: string;
  /** Shows the page that holds a field that is not right. */ onPage?: (n: number) => void;
  className?: string; extra?: ReactNode;
  title: string; children: ReactNode; onClose: () => void; onSubmit?: (also: boolean) => Promise<void> | void; submit?: string; danger?: boolean; disabled?: boolean; wide?: boolean; cancel?: string;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false), [asking, setAsking] = useState(false);
  const dirty = useRef(false), led = useRef(false), at = useRef<HTMLElement | null>(null);
  const spot = useRef<{ el: Element; at: Spot } | null>(null);
  const leave = () => { spots.delete(title); if (guard && dirty.current && !asking) { const el = document.activeElement as HTMLElement; at.current = el !== ref.current && ref.current!.contains(el) ? el : null; setAsking(true); } else onClose(); };
  const stay = () => { setAsking(false); setTimeout(() => at.current?.isConnected ? at.current.focus() : ref.current?.querySelector<HTMLElement>("footer button")?.focus()); };
  const escape = () => { if (asking) stay(); else leave(); };
  // The browser cannot point at a field on a page that is not shown.
  const lead = (e: FormEvent) => {
    const el = e.target as HTMLInputElement, page = el.closest<HTMLElement>("[data-page]"), fold = el.closest("details");
    if (led.current) return e.preventDefault();
    if (!page?.hidden && (!fold || fold.open)) return;
    e.preventDefault();
    led.current = true;
    if (fold) fold.open = true;
    if (page?.hidden) onPage?.(Number(page.dataset.page));
    setTimeout(() => { led.current = false; el.reportValidity(); });
  };
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    const d = ref.current!, was = spots.get(title);
    count(1);
    spots.delete(title);
    const off = whenOpen(() => {
      if (!d.open) d.showModal();
      // React applies autoFocus while the dialog is still closed, where it has no effect.
      ((was && atSpot(d, was) as HTMLElement | undefined) ?? d.querySelector<HTMLElement>("[data-first]"))?.focus();
    });
    return () => { off(); d.close(); before?.focus?.(); count(-1); setTimeout(() => { if (!shown) spots.clear(); }); };
  }, []);
  // A row that goes away takes the focus with it.
  useEffect(() => {
    const s = spot.current;
    if (!s || s.at.list < 0 || s.el.isConnected) return;
    spot.current = null;
    if (document.activeElement === document.body) (atSpot(ref.current!, s.at) as HTMLElement | undefined)?.focus();
  });
  // Some web views do not give a button the focus when it is clicked.
  const mark = (e: React.SyntheticEvent) => {
    const b = (e.target as Element).closest("button");
    if (!b || b.closest("footer")) return;
    spot.current = { el: b, at: spotOf(ref.current!, b) };
    if (!onSubmit && e.type === "click") spots.set(title, spot.current.at);
  };
  const go = async (e: FormEvent) => {
    e.preventDefault();
    if (!onSubmit || disabled || busy) return;
    setBusy(true);
    setErr("");
    const other = ((e.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null)?.value === "also";
    try { await onSubmit(other); } catch (x) { setErr(message(x)); } finally { setBusy(false); }
  };
  return (
    <dialog ref={ref} className={`${wide ? "wide" : ""} ${className}`.trim()} aria-labelledby={id} aria-describedby={describe ? `${id}b` : undefined} onCancel={(e) => { if (e.target !== ref.current) return; e.preventDefault(); escape(); }}
      // Some web views only let a dialog refuse Escape once, so the key is taken before that.
      onKeyDown={(e) => { if (e.key !== "Escape" || e.defaultPrevented || e.nativeEvent.isComposing) return; e.preventDefault(); e.stopPropagation(); escape(); }}>
      <form onSubmit={go} autoComplete="off" onFocusCapture={mark} onClickCapture={mark} onChange={() => { dirty.current = true; }} onInvalidCapture={lead}>
        <h2 id={id}>{title}</h2>
        <div className="body" id={`${id}b`}>{children}</div>
        {err && <p className="error" role="alert">{err}</p>}
        {asking ? <footer key="ask" role="alertdialog" aria-label={t("Discard the changes?")}><span className="grow">{t("Discard the changes?")}</span><button type="button" className="danger" onClick={onClose}>{t("Discard")}</button><button type="button" autoFocus className="primary" onClick={stay}>{t("Keep editing")}</button></footer>
        : <footer key="end">{extra}{extra && <span className="grow" />}
          <button type="button" onClick={leave}>{cancel ?? (onSubmit ? t("Cancel") : t("Close"))}</button>
          {onSubmit && also && <button type="submit" value="also" disabled={disabled} aria-disabled={busy || undefined}>{also}</button>}
          {onSubmit && <button type="submit" className={danger ? "danger" : "primary"} disabled={disabled} aria-disabled={busy || undefined}>{submit ?? t("Save")}</button>}
        </footer>}
      </form>
      <Words />
    </dialog>
  );
}
export const Words = () => <div className="hear" role="status" aria-atomic="false">{useWords().map((w) => <p key={w.id}>{w.text}</p>)}</div>;

/** Gives the fields inside a name, where the label belongs to a tick box. */
function Named({ label, children }: { label: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => { for (const el of ref.current!.querySelectorAll("input, select, textarea")) if (!el.hasAttribute("aria-label")) el.setAttribute("aria-label", label); });
  return <div className="named" ref={ref}>{children}</div>;
}

/** Tabs in a dialog: the arrow keys move between them. */
export function Pages({ tabs, at, set }: { tabs: [number, string, boolean?][]; at: number; set: (n: number) => void }) {
  const key = (e: React.KeyboardEvent) => {
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0, end = e.key === "Home" ? 0 : e.key === "End" ? tabs.length - 1 : -1;
    if (!step && end < 0) return;
    e.preventDefault();
    const n = step ? (tabs.findIndex(([i]) => i === at) + step + tabs.length) % tabs.length : end;
    set(tabs[n][0]);
    e.currentTarget.querySelectorAll<HTMLElement>("[role=tab]")[n].focus();
  };
  return <div className="tabs" role="tablist" onKeyDown={key}>{tabs.map(([i, n, used]) => <button type="button" role="tab" tabIndex={at === i ? 0 : -1} aria-selected={at === i} key={i} onClick={() => set(i)}>{n}{used && <i className="used" role="img" aria-label={t("Has its own settings")} title={t("Has its own settings")} />}</button>)}</div>;
}

/** A line that can be dragged, or moved with the arrow keys. flip: what it sizes is after it. */
export function Splitter({ className, label, across, value, min, max, step, flip, unit, style, onPointerDown, set }: { className: string; label: string; across: boolean; value: number; min: number; max: number; step: number; flip?: boolean; unit: string; style?: React.CSSProperties; onPointerDown: (e: React.PointerEvent) => void; set: (v: number) => void }) {
  const key = (e: React.KeyboardEvent) => {
    const [less, more] = across ? (flip ? ["ArrowRight", "ArrowLeft"] : ["ArrowLeft", "ArrowRight"]) : ["ArrowUp", "ArrowDown"];
    const v = e.key === less ? value - step : e.key === more ? value + step : e.key === "Home" ? min : e.key === "End" ? max : null;
    if (v === null) return;
    e.preventDefault();
    set(Math.min(max, Math.max(min, v)));
  };
  const now = Math.round(value);
  return <div className={className} role="separator" tabIndex={0} aria-label={label} aria-orientation={across ? "vertical" : "horizontal"} aria-valuenow={now} aria-valuemin={min} aria-valuemax={max} aria-valuetext={`${now} ${unit}`} style={style} onPointerDown={onPointerDown} onKeyDown={key} />;
}

/** Follows the pointer until it is let go, also when that happens somewhere else. */
export function drag(e: React.PointerEvent, move: (e: PointerEvent) => void) {
  const el = e.currentTarget, over = new AbortController(), { signal } = over;
  el.setPointerCapture(e.pointerId);
  el.addEventListener("pointermove", (ev) => move(ev as PointerEvent), { signal });
  for (const k of ["pointerup", "pointercancel", "lostpointercapture"]) el.addEventListener(k, () => over.abort(), { signal });
}

/** How long a transfer has left, or that nothing comes. */
export function usePace(done: number, total: number, on: boolean): string {
  const seen = useRef<Sample[]>([]), [, tick] = useState(0);
  const last = seen.current.at(-1);
  if (last && done < last.done) seen.current = []; // the next file of several
  if (on && (!last || last.done !== done)) seen.current = [...seen.current.filter((x) => Date.now() - x.at < 15_000), { at: Date.now(), done }];
  useEffect(() => { if (!on) { seen.current = []; return; } const h = setInterval(() => tick((n) => n + 1), 1000); return () => clearInterval(h); }, [on]);
  if (!on) return "";
  const { left, still } = pace(seen.current, total, Date.now());
  return still >= 10 ? t("Nothing for {n} s", { n: still }) : left < 0 ? "" : left < 60 ? t("Less than a minute left") : t("About {n} min left", { n: Math.ceil(left / 60) });
}
/** What has come, of how much, and how long it takes. */
export const amount = (done: number, total: number, left: string) => [`${bytes(done)}${total > 0 ? ` / ${bytes(total)}` : ""}`, left].filter(Boolean).join(" · ");

/** Says on the button itself that it was copied. */
export function CopyButton({ text, label, disabled, onError }: { text: string; label?: string; disabled?: boolean; onError?: (e: unknown) => void }) {
  const [done, setDone] = useState(0);
  useEffect(() => { if (!done) return; const h = setTimeout(() => setDone(0), 1500); return () => clearTimeout(h); }, [done]);
  return <><button type="button" aria-label={label} disabled={disabled} onClick={() => void Clipboard.SetText(text).then(() => setDone((n) => n + 1), (e) => onError?.(e))}>{done ? t("Copied") : t("Copy")}</button><span className="hear" role="status">{done ? t("Copied") : ""}</span></>;
}

/** What a window remembers about its own look. */
export function kept<T>(key: string, other: T): T { try { return JSON.parse(localStorage.getItem(key) ?? "") ?? other; } catch { return other; } }
export function keep(key: string, v: unknown) { try { localStorage.setItem(key, JSON.stringify(v)); } catch { /* it is only comfort */ } }

/** Set where several sessions are edited: each row with a key must be chosen first. */
export const Several = createContext<{ keys: Set<string>; toggle: (k: string) => void } | null>(null);

/** The first field in a row is called what the label says, and the explanation below it describes it. In the label alone it would be a part of the name. */
export function nameField(row: { querySelector(s: string): Pick<Element, "tagName" | "getAttribute" | "setAttribute" | "removeAttribute"> | null }, label: string, hint: string, has: boolean) {
  const el = row.querySelector("input, select, textarea, button");
  if (!el || el.tagName === "BUTTON") return; // it has a name of its own
  if (!el.getAttribute("aria-label") && !el.getAttribute("aria-labelledby")) el.setAttribute("aria-labelledby", label);
  const other = (el.getAttribute("aria-describedby") ?? "").split(" ").filter((x) => x && x !== hint), all = (has ? [...other, hint] : other).join(" ");
  if (all) el.setAttribute("aria-describedby", all); else el.removeAttribute("aria-describedby");
}

export function Row({ label, hint, k, children }: { label: string; hint?: string; k?: string; children: ReactNode }) {
  const many = useContext(Several), id = useId(), row = useRef<HTMLDivElement>(null);
  useEffect(() => { if (row.current) nameField(row.current, id, `${id}h`, !!hint); });
  const text = hint && <small id={`${id}h`}>{hint}</small>;
  if (many && k) return <div className="field"><label className="choose"><input type="checkbox" checked={many.keys.has(k)} onChange={() => many.toggle(k)} />{label}</label>
    <fieldset aria-label={label} aria-describedby={hint ? `${id}h` : undefined} disabled={!many.keys.has(k)}><Named label={label}>{children}</Named>{text}</fieldset></div>;
  return <label className="field"><span id={id}>{label}</span><div ref={row}>{children}{text}</div></label>;
}

export interface MenuItem { label: string; run: () => void; danger?: boolean; off?: boolean; /** The key that does the same. */ key?: string }
export interface MenuAt { x: number; y: number; items: (MenuItem | null)[] }
export function ContextMenu({ at, onClose }: { at: MenuAt; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current!;
    el.style.left = `${Math.max(4, Math.min(at.x, innerWidth - el.offsetWidth - 4))}px`;
    el.style.top = `${Math.max(4, Math.min(at.y, innerHeight - el.offsetHeight - 4))}px`;
    const away = (e: Event) => { if (!el.contains(e.target as Node)) onClose(); };
    addEventListener("pointerdown", away, true);
    addEventListener("blur", onClose);
    return () => { removeEventListener("pointerdown", away, true); removeEventListener("blur", onClose); };
  }, [at, onClose]);
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    // A command may have moved the focus on purpose; only a lost one is restored.
    return () => { if (!document.activeElement || document.activeElement === document.body) before?.focus?.(); };
  }, []);
  // Also when one menu leads to another.
  useEffect(() => { ref.current!.querySelector<HTMLElement>("button:not(:disabled)")?.focus(); }, [at]);
  const key = (e: React.KeyboardEvent) => {
    if (e.key === "Escape" || e.key === "Tab") { e.preventDefault(); e.stopPropagation(); onClose(); return; }
    const all = [...ref.current!.querySelectorAll<HTMLButtonElement>("button:not(:disabled)")];
    if (e.key === "Home" || e.key === "End") { e.preventDefault(); all.at(e.key === "Home" ? 0 : -1)?.focus(); }
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    all[(all.indexOf(document.activeElement as HTMLButtonElement) + step + all.length) % all.length]?.focus();
  };
  return (
    <div className="menu" role="menu" ref={ref} onKeyDown={key}>
      {at.items.map((m, i) => m
        ? <button key={i} role="menuitem" disabled={m.off} className={m.danger ? "danger" : ""} onClick={() => { onClose(); m.run(); }}>{m.label}{m.key && <kbd aria-hidden="true">{m.key}</kbd>}</button>
        : <hr key={i} />)}
    </div>
  );
}

export const Logo = () => (
  <svg className="logo" viewBox="10 12 262 66" role="img" aria-label="GeekTerm">
    <rect x="10" y="13" width="64" height="64" rx="17" fill="#10161f" stroke="var(--edge)" strokeOpacity=".5" />
    <path d="M25 32 L38 45 L25 58 M43 58 H58" stroke="#38d9a9" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round" fill="none" />
    <text x="88" y="58" fontSize="39" fontWeight="700" fontFamily="inherit" letterSpacing="-.6" fill="currentColor">Geek<tspan className="logo-term">Term</tspan></text>
  </svg>
);
