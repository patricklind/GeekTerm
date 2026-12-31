// The keys of the native menu, shown where the same command can be chosen in
// the window. cmd/desktop/menu.go decides them; a test compares the two.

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
/** As the menus of the system write it, or "" when there is none. */
export function shortcut(action: string, mac = onMac): string {
  const i = mac ? 0 : 1, key = SHORTCUTS[action]?.[i] || OWN[action]?.[i] || "";
  if (!mac) return key;
  const parts = key.split("+"), last = parts.pop()!;
  return (parts.includes("Shift") ? "⇧" : "") + (parts.includes("Cmd") ? "⌘" : "") + last;
}
/** What a button does, with its key, for the text that is shown when the pointer rests on it. */
export const withKey = (text: string, action: string) => { const k = shortcut(action); return k ? `${text} (${k})` : text; };

/** Menu actions that need a terminal to act on. */
export const NEEDS_TERMINAL = new Set(["copy", "copy-coloured", "paste", "find", "clear", "reconnect", "disconnect", "break", "log", "log-pause", "files", "modem", "split-right", "split-down", "next-pane", "pane-alone", "pane-left", "pane-right", "pane-up", "pane-down", "pane-tab", "pane-window", "wider", "narrower", "taller", "shorter", "arrange-grid", "arrange-row", "arrange-col", "undo-move", "edit-session", "next-tab", "prev-tab", "tab-left", "tab-right", "mark", "unmark", "close", "open-list"]);
