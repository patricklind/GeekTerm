// Whether the windows are locked. A dialog opened now would lie on top of the
// lock and make it impossible to use, so dialogs wait here until it is open.
import { useSyncExternalStore } from "react";

let shut = false;
const heard = new Set<() => void>();
export const isShut = () => shut;
export const setShut = (v: boolean) => { if (v !== shut) { shut = v; [...heard].forEach((f) => f()); } };
const listen = (f: () => void) => { heard.add(f); return () => { heard.delete(f); }; };
export const useShut = () => useSyncExternalStore(listen, isShut);
/** Runs now, or when the lock is opened. The answer cancels it. */
export function whenOpen(run: () => void) {
  if (!shut) { run(); return () => {}; }
  const off = listen(() => { if (!shut) { off(); run(); } });
  return off;
}
