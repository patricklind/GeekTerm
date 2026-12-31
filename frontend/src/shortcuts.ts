// The keys of the native menu, shown where the same command can be chosen in
// the window. cmd/desktop/menu.go decides them; a test compares the two. A key
// the user has chosen under Keys is shown instead, where it is in force.
import type { KeyMap } from "./api";
import { keyText } from "./logic";

/** By menu action: the key on macOS, and the one on Windows and Linux. */
export const SHORTCUTS: Record<string, [string, string]> = {
  "settings": ["Cmd+,", ""], "new-session": ["Cmd+N", "Ctrl+Shift+N"], "quick": ["Cmd+K", "Ctrl+Shift+K"], "local": ["Cmd+T", "Ctrl+Shift+T"], "close": ["Cmd+W", "Ctrl+Shift+W"],
  "find": ["Cmd+F", "Ctrl+Shift+F"], "clear": ["Cmd+Shift+K", "Ctrl+Shift+L"], "reconnect": ["Cmd+R", "Ctrl+Shift+R"], "log": ["Cmd+L", "Ctrl+Shift+G"], "files": ["Cmd+E", "Ctrl+Shift+U"], "command-bar": ["Cmd+J", "Ctrl+Shift+J"],
  "split-right": ["Cmd+D", "Ctrl+Shift+D"], "split-down": ["Cmd+Shift+D", "Ctrl+Shift+E"], "next-pane": ["Cmd+]", "Ctrl+Shift+O"],
  "sidebar": ["Cmd+B", "Ctrl+Shift+B"], "search": ["Cmd+P", "Ctrl+Shift+P"], "palette": ["Cmd+Shift+P", "Ctrl+Shift+A"], "open-list": ["Cmd+Shift+O", "Ctrl+Shift+I"],
  "next-area": ["Cmd+F6", "Ctrl+F6"], "next-tab": ["Cmd+Shift+]", "Ctrl+Page Down"], "prev-tab": ["Cmd+Shift+[", "Ctrl+Page Up"], "zoom-in": ["Cmd+=", ""], "zoom-out": ["Cmd+-", ""],
};
/** Those the page takes itself outside macOS, and the ones of the system in macOS. */
const OWN: Record<string, [string, string]> = { "settings": ["", "Ctrl+,"], "zoom-in": ["", "Ctrl++"], "zoom-out": ["", "Ctrl+-"], "copy": ["Cmd+C", "Ctrl+Shift+C"], "paste": ["Cmd+V", "Ctrl+Shift+V"] };

const onMac = navigator.platform.startsWith("Mac");
const OTHER = new Set(["as-usual", "run-script"]); // what a key can do besides an action of the menu
const SIGNS: Record<string, string> = { Comma: ",", Period: ".", Slash: "/", Equal: "=", Minus: "-", BracketLeft: "[", BracketRight: "]", PageUp: "Page Up", PageDown: "Page Down", ArrowUp: "↑", ArrowDown: "↓", ArrowLeft: "←", ArrowRight: "→" };
/** The parts of a key named by its place, such as Ctrl+Shift+KeyK, with the sign that is on it. */
const partsOf = (key: string) => keyText(key, true).replace("Option+", "Alt+").split("+").map((x) => SIGNS[x] ?? x);
const same = (parts: string[]) => [...parts].sort().join(" ");
const signs = (k: string) => (k.endsWith("++") ? [...k.slice(0, -2).split("+"), "+"] : k.split("+"));
const builtIn = (mac: boolean) => new Set([SHORTCUTS, OWN].flatMap((all) => Object.values(all).map((k) => k[mac ? 0 : 1])).filter(Boolean).map((k) => same(signs(k))));

/** The action that the menu or the system has a key for already, or "". The page never gets such a key. */
export function takenBy(key: string, mac = onMac): string {
  const it = key && same(partsOf(key));
  for (const all of [SHORTCUTS, OWN]) for (const [a, k] of Object.entries(all)) { const x = k[mac ? 0 : 1]; if (x && same(signs(x)) === it) return a; }
  return "";
}
/** The keys that are there from the start, by action, as the system writes them. */
export const given = (mac = onMac): [string, string][] => [...new Set([...Object.keys(OWN), ...Object.keys(SHORTCUTS)])].map((a): [string, string] => [a, shortcut(a, mac, {})]).filter(([, k]) => k);

/** The text of a key without the Enter at its end, and whether there is one. */
export function splitEnter(text: string): { body: string; enter: boolean } {
  const m = /^((?:[^\\]|\\[^])*)\\r$/.exec(text);
  return m ? { body: m[1], enter: true } : { body: text, enter: false };
}
/** A lone backslash at the end must not take the Enter with it. */
export const joinEnter = ({ body, enter }: { body: string; enter: boolean }) => (enter ? `${/^(?:[^\\]|\\[^])*\\$/.test(body) ? `${body}\\` : body}\\r` : body);

/**
 * The keys the user has chosen, by menu action. Those of the session go before
 * the others, also when they only turn one off, and the native menu takes its
 * own keys before them all.
 */
export function chosen(all: KeyMap[], own: KeyMap[] = [], mac = onMac): Record<string, string> {
  const taken = builtIn(mac), seen = new Set<string>(), out: Record<string, string> = {};
  for (const k of [...own, ...all]) {
    if (!k.key || seen.has(k.key)) continue;
    seen.add(k.key);
    const parts = partsOf(k.key);
    if (!k.menu || OTHER.has(k.menu) || out[k.menu] || taken.has(same(parts))) continue;
    const last = parts.pop()!, has = (x: string) => parts.includes(x);
    out[k.menu] = mac ? `${has("Ctrl") ? "⌃" : ""}${has("Alt") ? "⌥" : ""}${has("Shift") ? "⇧" : ""}${has("Cmd") ? "⌘" : ""}${last}` : [...parts.map((x) => (x === "Cmd" ? "Win" : x)), last].join("+");
  }
  return out;
}
let now: Record<string, string> = {};
/** The keys that work in the terminal in use; none without a terminal, as only it listens to them. */
export const setChosen = (keys: Record<string, string>) => { now = keys; };

/** As the menus of the system write it, or "" when there is none. */
export function shortcut(action: string, mac = onMac, mine = now): string {
  if (mine[action]) return mine[action];
  const i = mac ? 0 : 1, key = SHORTCUTS[action]?.[i] || OWN[action]?.[i] || "";
  if (!mac) return key;
  const parts = key.split("+"), last = parts.pop()!;
  return (parts.includes("Shift") ? "⇧" : "") + (parts.includes("Cmd") ? "⌘" : "") + last;
}
/** What a button does, with its key, for the text that is shown when the pointer rests on it. */
export const withKey = (text: string, action: string) => { const k = shortcut(action); return k ? `${text} (${k})` : text; };

/** Menu actions that need a terminal to act on. */
export const NEEDS_TERMINAL = new Set(["copy", "copy-coloured", "paste", "find", "clear", "reconnect", "disconnect", "break", "log", "log-pause", "files", "modem", "split-right", "split-down", "next-pane", "pane-alone", "pane-left", "pane-right", "pane-up", "pane-down", "pane-tab", "pane-window", "wider", "narrower", "taller", "shorter", "arrange-grid", "arrange-row", "arrange-col", "undo-move", "edit-session", "next-tab", "prev-tab", "tab-left", "tab-right", "mark", "unmark", "close", "open-list"]);
/** Those that do something else without a terminal, or say themselves what is missing. */
const ALONE = new Set(["copy", "paste", "close", "files", "modem", "split-right", "split-down", "undo-move"]);
export const lacksTerminal = (action: string, open: boolean) => !open && NEEDS_TERMINAL.has(action) && !ALONE.has(action);
