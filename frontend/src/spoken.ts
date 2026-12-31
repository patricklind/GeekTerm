// What is said to a screen reader. While a dialog is open everything outside it
// is out of reach, also the places where such messages are written, so each
// dialog has a place of its own and hears of them here.
import { useEffect, useState } from "react";

export interface Word { id: number; text: string }
let last = 0;
const ears = new Set<(w: Word) => void>();
export function announce(text: string) { const w = { id: ++last, text }; [...ears].forEach((f) => f(w)); }
export const listen = (f: (w: Word) => void) => { ears.add(f); return () => { ears.delete(f); }; };
/** A new message is read even when it is the same as the one before. */
export const addWord = (all: Word[], w: Word) => [...all, w].slice(-6);
/** Those that have come since this was first shown. */
export function useWords(): Word[] {
  const [all, setAll] = useState<Word[]>([]);
  useEffect(() => listen((w) => setAll((old) => addWord(old, w))), []);
  return all;
}
