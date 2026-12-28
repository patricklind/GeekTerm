// Dragging tabs, terminals, sessions and the panel to a place where they snap in.
// Pointer events and not the browser's own drag and drop, which looks and works
// differently in each web view, and cannot show what will happen.
import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import type { Folder, Item } from "./api";
import { t } from "./i18n";
import type { Rect, Side } from "./logic";
import { Modal, Row } from "./ui";

/** What is carried. */
export type Load = { k: "tab" | "pane"; id: string } | { k: "items"; items: Item[] } | { k: "folder"; folder: Folder } | { k: "dock" };
/** Where it would land. Without land it cannot be put there, and text says why. */
export interface Over { key: string; text: string; rect?: Rect; line?: boolean; land?: () => void; /** After a rest there, as to see another tab. */ rest?: () => void }
type Aim = (load: Load, x: number, y: number, under: Element[]) => Over | null;
interface Carried { load: Load; label: string; over: Over | null }

let now: Carried | null = null;
const told = new Set<() => void>(), aims = new Set<{ current: Aim }>();
const set = (x: Carried | null) => { now = x; told.forEach((f) => f()); };
const listen = (f: () => void) => { told.add(f); return () => { told.delete(f); }; };
const useCarried = () => useSyncExternalStore(listen, () => now);
/** The key of what is under the pointer, for the one that shows it. */
export const useOverKey = () => useSyncExternalStore(listen, () => now?.over?.key ?? "");

/** Says what a place means. The first that has an answer decides. */
export function useAim(aim: Aim) {
  const ref = useRef(aim);
  ref.current = aim;
  useEffect(() => { aims.add(ref); return () => { aims.delete(ref); }; }, []);
}

const START = 5, REST = 600, NEAR = 28;
const at = { x: 0, y: 0 };
let ghost: HTMLElement | null = null;
const follow = () => { if (ghost) ghost.style.transform = `translate(${Math.max(4, Math.min(at.x + 14, innerWidth - ghost.offsetWidth - 4))}px, ${Math.max(4, Math.min(at.y + 16, innerHeight - ghost.offsetHeight - 4))}px)`; };

/** Begins when the pointer has moved a little, so that a click is still a click. */
export function carry(e: React.PointerEvent, load: Load, label: string) {
  // On a Mac, Ctrl and a click is the menu.
  if (e.button !== 0 || (e.ctrlKey && navigator.platform.startsWith("Mac")) || e.pointerType === "touch" || now || (e.target as Element).closest("button, input, select, textarea, a")) return;
  const x0 = e.clientX, y0 = e.clientY, held = e.buttons > 0, over = new AbortController(), o = { signal: over.signal, capture: true };
  let on = false, timer = 0, turn = 0;
  const look = () => {
    const under = document.elementsFromPoint(at.x, at.y).filter((x) => !x.closest(".carry"));
    let to: Over | null = null;
    for (const a of aims) if ((to = a.current(load, at.x, at.y, under))) break;
    const was = now?.over;
    if (was?.key !== to?.key) {
      clearTimeout(timer);
      if (to?.rest) timer = window.setTimeout(() => { now?.over?.rest?.(); setTimeout(() => { if (now) look(); }, 30); }, REST);
    }
    // The place is worked out again each time, as terminals may come and go.
    if (was?.key !== to?.key || was?.text !== to?.text || JSON.stringify(was?.rect) !== JSON.stringify(to?.rect) || !was?.land !== !to?.land) set({ load, label, over: to });
    else if (now) now.over = to;
    return under;
  };
  /** A list goes on when the pointer rests at its end. */
  const scroll = () => {
    const el = document.elementsFromPoint(at.x, at.y).map((x) => x.closest<HTMLElement>("[data-scroll]")).find(Boolean);
    if (el) {
      const r = el.getBoundingClientRect(), wide = el.dataset.scroll === "x";
      const [p, a, b] = wide ? [at.x, r.left, r.right] : [at.y, r.top, r.bottom], step = p < a + NEAR ? -8 : p > b - NEAR ? 8 : 0;
      if (step) { el.scrollBy(wide ? { left: step } : { top: step }); look(); }
    }
    turn = requestAnimationFrame(scroll);
  };
  const end = (land: boolean, up = false) => {
    over.abort();
    clearTimeout(timer);
    cancelAnimationFrame(turn);
    if (!on) return;
    // The click that ends the drag must not choose anything.
    const eat = (ev: Event) => { ev.stopPropagation(); ev.preventDefault(); };
    addEventListener("click", eat, { capture: true, once: true });
    // After Escape the button is still down, and the click comes when it is let go.
    const spare = () => setTimeout(() => removeEventListener("click", eat, true));
    if (up) spare(); else addEventListener("pointerup", spare, { capture: true, once: true });
    const to = now?.over;
    set(null);
    if (land && !document.querySelector("dialog[open]")) to?.land?.();
  };
  addEventListener("pointermove", (ev) => {
    if (ev.pointerId !== e.pointerId) return;
    // Let go where nobody saw it. A program that moves the pointer for somebody
    // presses no real button, and WebKit then says none from the start.
    if (held && !ev.buttons) return end(false);
    at.x = ev.clientX; at.y = ev.clientY;
    if (!on) {
      if (Math.hypot(at.x - x0, at.y - y0) < START) return;
      on = true;
      set({ load, label, over: null });
      turn = requestAnimationFrame(scroll);
    }
    ev.preventDefault();
    look();
    follow();
  }, o);
  addEventListener("pointerup", (ev) => { if (ev.pointerId === e.pointerId) { if (on) { at.x = ev.clientX; at.y = ev.clientY; look(); } end(true, true); } }, o);
  addEventListener("pointercancel", () => end(false), o);
  addEventListener("blur", (ev) => { if (ev.target === window) end(false); }, o);
  // Not a key for the server.
  addEventListener("keydown", (ev) => { if (on && ev.key === "Escape") { ev.preventDefault(); ev.stopImmediatePropagation(); end(false); } }, o);
}

/** On top of everything while something is carried: what it is, and where it would go. */
export function CarryLayer() {
  const c = useCarried(), tag = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => { ghost = tag.current; follow(); });
  if (!c) return null;
  const { rect: r, line, land } = c.over ?? {};
  return <div className={`carry${c.over && !land ? " no" : ""}`} aria-hidden="true">
    {r && <div className={line ? "line" : "place"} style={{ left: r.x, top: r.y, width: r.w, height: r.h }}>{!line && <span>{c.over!.text}</span>}</div>}
    <div className="ghost" ref={tag}><b>{c.label}</b><small>{c.over?.text || (c.load.k === "folder" ? t("Drag to another folder") : t("Drag to the edge of a terminal"))}</small></div>
  </div>;
}

/** The same as dragging, for those who cannot, or would rather not. */
export function PlaceDialog({ name, others, land, onClose }: { name: string; others: { id: string; title: string }[]; land: (at: string, side: Side) => void; onClose: () => void }) {
  const [at, setAt] = useState(others[0]?.id ?? ""), [side, setSide] = useState<Side>("right");
  return <Modal title={t("Place {name}", { name })} submit={t("Move")} onClose={onClose} onSubmit={() => { onClose(); land(at, side); }}>
    <Row label={t("Beside")}><select data-first value={at} onChange={(e) => setAt(e.target.value)}>{others.map((x) => <option key={x.id} value={x.id}>{x.title}</option>)}</select></Row>
    <Row label={t("Side")}><select value={side} onChange={(e) => setSide(e.target.value as Side)}><option value="left">{t("To the left")}</option><option value="right">{t("To the right")}</option><option value="top">{t("Above")}</option><option value="bottom">{t("Below")}</option></select></Row>
  </Modal>;
}
