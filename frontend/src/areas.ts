// The parts of the window that one key goes through.

/** What gets the focus in each, in order. The strips of a terminal come right after it, as they are about that terminal. */
export const AREAS = [".sidebar .tree", ".pane:not([hidden]) .xterm-helper-textarea", ".pane:not([hidden]):not(.many) .warned button, .pane:not([hidden]).focus .warned button", ".pane:not([hidden]):not(.many) .moving button, .pane:not([hidden]).focus .moving button", "#measure:not([hidden]) [data-area]", ".cmdbar input", ".dock [data-area]", ".toasts button", ".rail button", ".toolbar button"];
const BOXES = ".sidebar, .warned, .moving, .panes, #measure, .cmdbar, .dock, .toasts, .rail, .toolbar";

type Place = Pick<HTMLElement, "closest" | "offsetParent">;
/** The one after the one in use, of those that are shown. */
export function nextArea<E extends Place>(find: (selector: string) => E | null, now: Pick<Element, "closest"> | null): E | undefined {
  const all = AREAS.map(find).filter((el): el is E => !!el?.offsetParent && !el.closest("[inert]")), box = now?.closest(BOXES);
  return all[(all.findIndex((el) => el.closest(BOXES) === box) + 1) % all.length];
}

/** In a strip of buttons the arrow keys move between them, as Tab does not everywhere, and Escape goes back. */
export function stripKey(e: Pick<KeyboardEvent, "key" | "preventDefault" | "stopPropagation">, buttons: Pick<HTMLElement, "focus">[], at: number, back: () => void) {
  const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
  if (!step && e.key !== "Escape") return;
  e.preventDefault();
  e.stopPropagation();
  if (step) buttons[(at + step + buttons.length) % buttons.length]?.focus(); else back();
}
