// Small shared building blocks.
import { createContext, useContext, useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import { message } from "./api";
import { whenOpen } from "./shut";
import { t } from "./i18n";

const paths: Record<string, string> = {
  plus: "M8 3v10M3 8h10", folder: "M2 4.5h4l1.5 1.5H14v6.5H2z", terminal: "M3 4l4 4-4 4M8.5 12H13", bolt: "M9 2L4 9h4l-1 5 5-7H8z",
  sidebar: "M2 3h12v10H2zM6 3v10", star: "M8 2.5l1.7 3.5 3.8.5-2.8 2.6.7 3.8L8 11l-3.4 1.9.7-3.8L2.5 6.5l3.8-.5z", right: "M2 3h12v10H2zM8 3v10", down: "M2 3h12v10H2zM2 8h12",
  up: "M8 13V3M4 7l4-4 4 4", refresh: "M13 8a5 5 0 11-1.5-3.6M13 2.5V5h-2.5", file: "M4 2h5l3 3v9H4zM9 2v3h3",
  diff: "M3 2h10v12H3zM8 4v4M6 6h4M6 11h4", play: "M5 3l8 5-8 5z", note: "M3 2h10v12H3zM5.5 5.5h5M5.5 8h5M5.5 10.5h3",
  close: "M4 4l8 8M12 4l-8 8", gear: "M8 5.5a2.5 2.5 0 100 5 2.5 2.5 0 000-5zM8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4", list: "M2.5 4h11M2.5 8h11M2.5 12h11", chevron: "M6 4l4 4-4 4", server: "M2.5 3h11v4h-11zM2.5 9h11v4h-11zM5 5h.01M5 11h.01", search: "M7 2.5a4.5 4.5 0 100 9 4.5 4.5 0 000-9zM10.3 10.3L14 14",
};
export const Icon = ({ name, fill }: { name: string; fill?: boolean }) => (
  <svg className="icon" viewBox="0 0 16 16" aria-hidden="true"><path d={paths[name]} fill={fill ? "currentColor" : "none"} /></svg>
);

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
  const dirty = useRef(false), led = useRef(false);
  const leave = () => { if (guard && dirty.current && !asking) setAsking(true); else onClose(); };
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
    const d = ref.current!;
    const off = whenOpen(() => {
      if (!d.open) d.showModal();
      // React applies autoFocus while the dialog is still closed, where it has no effect.
      d.querySelector<HTMLElement>("[data-first]")?.focus();
    });
    return () => { off(); d.close(); before?.focus?.(); };
  }, []);
  const go = async (e: FormEvent) => {
    e.preventDefault();
    if (!onSubmit || disabled || busy) return;
    setBusy(true);
    setErr("");
    const other = ((e.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null)?.value === "also";
    try { await onSubmit(other); } catch (x) { setErr(message(x)); } finally { setBusy(false); }
  };
  return (
    <dialog ref={ref} className={`${wide ? "wide" : ""} ${className}`.trim()} aria-labelledby={id} aria-describedby={describe ? `${id}b` : undefined} onCancel={(e) => { if (e.target !== ref.current) return; e.preventDefault(); if (asking) setAsking(false); else leave(); }}>
      <form onSubmit={go} autoComplete="off" onChange={() => { dirty.current = true; }} onInvalidCapture={lead}>
        <h2 id={id}>{title}</h2>
        <div className="body" id={`${id}b`}>{children}</div>
        {err && <p className="error" role="alert">{err}</p>}
        {asking ? <footer key="ask" role="alertdialog" aria-label={t("Discard the changes?")}><span className="grow">{t("Discard the changes?")}</span><button type="button" className="danger" onClick={onClose}>{t("Discard")}</button><button type="button" autoFocus className="primary" onClick={() => setAsking(false)}>{t("Keep editing")}</button></footer>
        : <footer key="end">{extra}{extra && <span className="grow" />}
          <button type="button" onClick={leave}>{cancel ?? (onSubmit ? t("Cancel") : t("Close"))}</button>
          {onSubmit && also && <button type="submit" value="also" disabled={disabled || busy}>{also}</button>}
          {onSubmit && <button type="submit" className={danger ? "danger" : "primary"} disabled={disabled || busy}>{submit ?? t("Save")}</button>}
        </footer>}
      </form>
    </dialog>
  );
}

/** Gives the fields inside a name, where the label belongs to a tick box. */
function Named({ label, children }: { label: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => { for (const el of ref.current!.querySelectorAll("input, select, textarea")) if (!el.hasAttribute("aria-label")) el.setAttribute("aria-label", label); });
  return <div className="named" ref={ref}>{children}</div>;
}

/** Tabs in a dialog: the arrow keys move between them. */
export function Pages({ tabs, at, set }: { tabs: [number, string, boolean?][]; at: number; set: (n: number) => void }) {
  const key = (e: React.KeyboardEvent) => {
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    const n = (tabs.findIndex(([i]) => i === at) + step + tabs.length) % tabs.length;
    set(tabs[n][0]);
    e.currentTarget.querySelectorAll<HTMLElement>("[role=tab]")[n].focus();
  };
  return <div className="tabs" role="tablist" onKeyDown={key}>{tabs.map(([i, n, used]) => <button type="button" role="tab" tabIndex={at === i ? 0 : -1} aria-selected={at === i} key={i} onClick={() => set(i)}>{n}{used && <i className="used" role="img" aria-label={t("Has its own settings")} title={t("Has its own settings")} />}</button>)}</div>;
}

/** A line that can be dragged, or moved with the arrow keys. */
export function Splitter({ className, label, across, value, style, onPointerDown, move }: { className: string; label: string; across: boolean; value: number; style?: React.CSSProperties; onPointerDown: (e: React.PointerEvent) => void; move: (step: number) => void }) {
  return <div className={className} role="separator" tabIndex={0} aria-label={label} aria-orientation={across ? "vertical" : "horizontal"} aria-valuenow={Math.round(value)} style={style} onPointerDown={onPointerDown}
    onKeyDown={(e) => { const step = (across ? { ArrowRight: 1, ArrowLeft: -1 } : { ArrowDown: 1, ArrowUp: -1 } as Record<string, number>)[e.key as "ArrowRight"]; if (step) { e.preventDefault(); move(step); } }} />;
}

/** What a window remembers about its own look. */
export function kept<T>(key: string, other: T): T { try { return JSON.parse(localStorage.getItem(key) ?? "") ?? other; } catch { return other; } }
export function keep(key: string, v: unknown) { try { localStorage.setItem(key, JSON.stringify(v)); } catch { /* it is only comfort */ } }

/** Set where several sessions are edited: each row with a key must be chosen first. */
export const Several = createContext<{ keys: Set<string>; toggle: (k: string) => void } | null>(null);

export function Row({ label, hint, k, children }: { label: string; hint?: string; k?: string; children: ReactNode }) {
  const many = useContext(Several);
  if (many && k) return <div className="field"><label className="choose"><input type="checkbox" checked={many.keys.has(k)} onChange={() => many.toggle(k)} />{label}</label>
    <fieldset aria-label={label} disabled={!many.keys.has(k)}><Named label={label}>{children}</Named>{hint && <small>{hint}</small>}</fieldset></div>;
  return <label className="field"><span>{label}</span><div>{children}{hint && <small>{hint}</small>}</div></label>;
}

export interface MenuItem { label: string; run: () => void; danger?: boolean; off?: boolean }
export interface MenuAt { x: number; y: number; items: (MenuItem | null)[] }
export function ContextMenu({ at, onClose }: { at: MenuAt; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = ref.current!;
    const r = el.getBoundingClientRect();
    el.style.left = `${Math.max(4, Math.min(at.x, innerWidth - r.width - 4))}px`;
    el.style.top = `${Math.max(4, Math.min(at.y, innerHeight - r.height - 4))}px`;
    const away = (e: Event) => { if (!el.contains(e.target as Node)) onClose(); };
    addEventListener("pointerdown", away, true);
    addEventListener("blur", onClose);
    return () => { removeEventListener("pointerdown", away, true); removeEventListener("blur", onClose); };
  }, [at, onClose]);
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    ref.current!.querySelector<HTMLElement>("button:not(:disabled)")?.focus();
    // A command may have moved the focus on purpose; only a lost one is restored.
    return () => { if (!document.activeElement || document.activeElement === document.body) before?.focus?.(); };
  }, []);
  const key = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") { e.stopPropagation(); onClose(); }
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    const all = [...ref.current!.querySelectorAll<HTMLButtonElement>("button:not(:disabled)")];
    all[(all.indexOf(document.activeElement as HTMLButtonElement) + step + all.length) % all.length]?.focus();
  };
  return (
    <div className="menu" role="menu" ref={ref} onKeyDown={key}>
      {at.items.map((m, i) => m
        ? <button key={i} role="menuitem" disabled={m.off} className={m.danger ? "danger" : ""} onClick={() => { onClose(); m.run(); }}>{m.label}</button>
        : <hr key={i} />)}
    </div>
  );
}

export const Logo = () => (
  <svg className="logo" viewBox="0 0 340 90" role="img" aria-label="GeekTerm">
    <rect x="10" y="13" width="64" height="64" rx="15" fill="#141b25" stroke="var(--line)" />
    <path d="M25 32 L38 45 L25 58 M43 58 H58" stroke="#38d9a9" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round" fill="none" />
    <text x="88" y="58" fontSize="39" fontWeight="700" fontFamily="Arial" fill="currentColor">Geek<tspan className="logo-term">term</tspan></text>
  </svg>
);
