// Small shared building blocks.
import { createContext, useContext, useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import { message } from "./api";
import { t } from "./i18n";

const paths: Record<string, string> = {
  plus: "M8 3v10M3 8h10", folder: "M2 4.5h4l1.5 1.5H14v6.5H2z", terminal: "M3 4l4 4-4 4M8.5 12H13", bolt: "M9 2L4 9h4l-1 5 5-7H8z",
  sidebar: "M2 3h12v10H2zM6 3v10", star: "M8 2.5l1.7 3.5 3.8.5-2.8 2.6.7 3.8L8 11l-3.4 1.9.7-3.8L2.5 6.5l3.8-.5z", right: "M2 3h12v10H2zM8 3v10", down: "M2 3h12v10H2zM2 8h12",
  up: "M8 13V3M4 7l4-4 4 4", refresh: "M13 8a5 5 0 11-1.5-3.6M13 2.5V5h-2.5", file: "M4 2h5l3 3v9H4zM9 2v3h3",
  note: "M3 2h10v12H3zM5.5 5.5h5M5.5 8h5M5.5 10.5h3",
  close: "M4 4l8 8M12 4l-8 8", chevron: "M6 4l4 4-4 4", server: "M2.5 3h11v4h-11zM2.5 9h11v4h-11zM5 5h.01M5 11h.01", search: "M7 2.5a4.5 4.5 0 100 9 4.5 4.5 0 000-9zM10.3 10.3L14 14",
};
export const Icon = ({ name, fill }: { name: string; fill?: boolean }) => (
  <svg className="icon" viewBox="0 0 16 16" aria-hidden="true"><path d={paths[name]} fill={fill ? "currentColor" : "none"} /></svg>
);

/** Modal built on <dialog>: focus trapping, Escape and inert background are native. */
export function Modal({ title, children, onClose, onSubmit, submit, danger, disabled, wide, cancel }: {
  title: string; children: ReactNode; onClose: () => void; onSubmit?: () => Promise<void> | void; submit?: string; danger?: boolean; disabled?: boolean; wide?: boolean; cancel?: string;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    const d = ref.current!;
    if (!d.open) d.showModal();
    // React applies autoFocus while the dialog is still closed, where it has no effect.
    d.querySelector<HTMLElement>("[data-first]")?.focus();
    return () => { d.close(); before?.focus?.(); };
  }, []);
  const go = async (e: FormEvent) => {
    e.preventDefault();
    if (!onSubmit || disabled || busy) return;
    setBusy(true);
    setErr("");
    try { await onSubmit(); } catch (x) { setErr(message(x)); } finally { setBusy(false); }
  };
  return (
    <dialog ref={ref} className={wide ? "wide" : ""} aria-labelledby={id} onCancel={(e) => { e.preventDefault(); onClose(); }}>
      <form onSubmit={go} autoComplete="off">
        <h2 id={id}>{title}</h2>
        <div className="body">{children}</div>
        {err && <p className="error" role="alert">{err}</p>}
        <footer>
          <button type="button" onClick={onClose}>{cancel ?? (onSubmit ? t("Cancel") : t("Close"))}</button>
          {onSubmit && <button type="submit" className={danger ? "danger" : "primary"} disabled={disabled || busy}>{submit ?? t("Save")}</button>}
        </footer>
      </form>
    </dialog>
  );
}

/** Set where several sessions are edited: each row with a key must be chosen first. */
export const Several = createContext<{ keys: Set<string>; toggle: (k: string) => void } | null>(null);

export function Row({ label, hint, k, children }: { label: string; hint?: string; k?: string; children: ReactNode }) {
  const many = useContext(Several);
  if (many && k) return <div className="field"><label className="choose"><input type="checkbox" checked={many.keys.has(k)} onChange={() => many.toggle(k)} />{label}</label>
    <fieldset aria-label={label} disabled={!many.keys.has(k)}>{children}{hint && <small>{hint}</small>}</fieldset></div>;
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
