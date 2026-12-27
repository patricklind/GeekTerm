// Pure functions, kept apart from React so they can be tested directly.
import type { Folder, Tree } from "./api";
import type { Spec } from "./term";

// ---- split layout ----
/** Sizes as people read them, with 1024 to a step. */
export function bytes(n: number): string {
  const units = ["B", "kB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < units.length - 1) { n /= 1024; i++; }
  return `${i && n < 10 ? n.toFixed(1) : Math.round(n)} ${units[i]}`;
}
export const joinPath = (dir: string, name: string) => `${dir.replace(/\/+$/, "")}/${name}`;
export const parentPath = (dir: string) => (dir ? dir.replace(/\/+$/, "").replace(/\/[^/]*$/, "") || "/" : "");

export type Layout = { pane: string } | { dir: "row" | "col"; ratio: number; a: Layout; b: Layout };
export interface Rect { x: number; y: number; w: number; h: number }
export interface Divider extends Rect { path: string; dir: "row" | "col"; span: number; start: number }

export function split(l: Layout, at: string, pane: string, dir: "row" | "col"): Layout {
  if ("pane" in l) return l.pane === at ? { dir, ratio: 0.5, a: l, b: { pane } } : l;
  return { ...l, a: split(l.a, at, pane, dir), b: split(l.b, at, pane, dir) };
}
export function remove(l: Layout, pane: string): Layout | null {
  if ("pane" in l) return l.pane === pane ? null : l;
  const a = remove(l.a, pane), b = remove(l.b, pane);
  return a && b ? { ...l, a, b } : a ?? b;
}
export const panes = (l: Layout): string[] => ("pane" in l ? [l.pane] : [...panes(l.a), ...panes(l.b)]);
export function setRatio(l: Layout, path: string, ratio: number): Layout {
  if ("pane" in l) return l;
  if (path === "") return { ...l, ratio: Math.min(0.9, Math.max(0.1, ratio)) };
  const k = path[0] as "a" | "b";
  return { ...l, [k]: setRatio(l[k], path.slice(1), ratio) };
}
/** Positions in fractions of the workspace. */
export function measure(l: Layout, r: Rect = { x: 0, y: 0, w: 1, h: 1 }, path = ""): { rects: Record<string, Rect>; dividers: Divider[] } {
  if ("pane" in l) return { rects: { [l.pane]: r }, dividers: [] };
  const row = l.dir === "row";
  const ra = row ? { ...r, w: r.w * l.ratio } : { ...r, h: r.h * l.ratio };
  const rb = row ? { ...r, x: r.x + ra.w, w: r.w - ra.w } : { ...r, y: r.y + ra.h, h: r.h - ra.h };
  const a = measure(l.a, ra, path + "a"), b = measure(l.b, rb, path + "b");
  const d: Divider = { path, dir: l.dir, x: rb.x, y: rb.y, w: row ? 0 : r.w, h: row ? r.h : 0, span: row ? r.w : r.h, start: row ? r.x : r.y };
  return { rects: { ...a.rects, ...b.rects }, dividers: [d, ...a.dividers, ...b.dividers] };
}

// ---- tabs kept for the next start ----
export interface SavedPane { spec: Spec; title: string; detail: string; plain: boolean }
export interface SavedTab { id: string; layout: Layout; focus: string }
export interface Saved { current: string; tabs: SavedTab[]; panes: Record<string, SavedPane> }

export function saveLayout(s: Saved): string {
  const keep: Saved["panes"] = {};
  for (const x of s.tabs) for (const id of panes(x.layout)) {
    const { spec, title, detail, plain } = s.panes[id];
    keep[id] = { spec, title, detail, plain };
  }
  return JSON.stringify({ current: s.current, tabs: s.tabs.map(({ id, layout, focus }) => ({ id, layout, focus })), panes: keep });
}

/** Reads a saved layout and gives everything new ids. Anything odd is dropped. */
export function readLayout(json: string, uid: () => string): Saved {
  const out: Saved = { current: "", tabs: [], panes: {} };
  let v: any;
  try { v = JSON.parse(json); } catch { return out; }
  const str = (x: unknown) => (typeof x === "string" ? x.slice(0, 300) : "");
  const spec = (x: any): Spec | null => {
    if (typeof x?.sessionId === "string") return { sessionId: x.sessionId };
    if (x?.local === true) return { local: true };
    const q = x?.quick;
    return typeof q?.host === "string" && Number.isInteger(q.port) ? { quick: { host: q.host, port: q.port, user: str(q.user) } } : null;
  };
  let count = 0;
  const ids: Record<string, string> = {};
  const layout = (l: any, depth: number): Layout | null => {
    if (!l || depth > 32) return null;
    if (typeof l.pane === "string") {
      const p = Object.hasOwn(v.panes ?? {}, l.pane) ? v.panes[l.pane] : null, sp = spec(p?.spec);
      if (!sp || Object.hasOwn(ids, l.pane) || ++count > 200) return null;
      const id = (ids[l.pane] = uid());
      out.panes[id] = { spec: sp, title: str(p.title), detail: str(p.detail), plain: p.plain === true };
      return { pane: id };
    }
    const a = layout(l.a, depth + 1), b = layout(l.b, depth + 1);
    if (!a || !b) return a ?? b;
    return { dir: l.dir === "col" ? "col" : "row", ratio: Number.isFinite(l.ratio) ? Math.min(0.9, Math.max(0.1, l.ratio)) : 0.5, a, b };
  };
  for (const x of Array.isArray(v?.tabs) ? v.tabs : []) {
    const l = layout(x?.layout, 0);
    if (!l) continue;
    const all = panes(l), focus = ids[x.focus];
    const tab = { id: all[0], layout: l, focus: all.includes(focus) ? focus : all[0] };
    out.tabs.push(tab);
    if (x.id === v.current || !out.current) out.current = tab.id;
  }
  return out;
}

/** How many terminals a saved layout has. */
export const layoutSize = (json: string) => Object.keys(readLayout(json, (() => { let n = 0; return () => `${n++}`; })()).panes).length;
/** Whether every word is somewhere in the text. */
export const matches = (q: string, text: string) => q.toLowerCase().split(/\s+/).every((w) => text.toLowerCase().includes(w));

// ---- keys ----
type Press = Pick<KeyboardEvent, "code" | "ctrlKey" | "altKey" | "shiftKey" | "metaKey" | "isComposing" | "getModifierState">;
/** Names a key by its place, since Option and Shift change the character. */
export function keyOf(e: Press): string {
  // AltGr writes characters such as @ and must keep doing so.
  if (e.isComposing || !e.code || /^(Control|Alt|Shift|Meta|OS|CapsLock|Unidentified)/.test(e.code) || e.getModifierState("AltGraph")) return "";
  return `${e.ctrlKey ? "Ctrl+" : ""}${e.altKey ? "Alt+" : ""}${e.shiftKey ? "Shift+" : ""}${e.metaKey ? "Meta+" : ""}${e.code}`;
}
/** Keys needed for writing cannot be taken without Ctrl, Alt or Cmd. */
export const mappable = (key: string) => /(Ctrl|Alt|Meta)\+/.test(key) || /(^|\+)(F\d+|Numpad\w+|Insert|Delete|Home|End|Page\w+|Arrow\w+|Pause|ScrollLock|PrintScreen|ContextMenu)$/.test(key);
export const keyText = (key: string, mac = navigator.platform.startsWith("Mac")) =>
  key.replace(/(^|\+)(Key|Digit)(\w)$/, "$1$3").replace("Meta+", mac ? "Cmd+" : "Win+").replace("Alt+", mac ? "Option+" : "Alt+");
const ESCAPES: Record<string, string> = { r: "\r", n: "\n", t: "\t", e: "\x1b", "\\": "\\" };
/** The characters a mapped key sends. Unknown escapes are left as they are. */
export const unescape = (s: string) => s.replace(/\\([rnte\\])/g, (_, c: string) => ESCAPES[c]);
/** A pattern that finds exactly this text. */
export const literal = (s: string) => s.replace(/[.*+?^${}()|[\]\\/]/g, "\\$&");

// ---- reconnecting ----
/** Seconds until the next attempt, spread so many terminals do not come at once. */
export const retryDelay = (tries: number, random = Math.random()) => [1, 2, 5, 10, 20, 30, 60][Math.min(tries, 6)] * (1 + random * 0.3);

// ---- quick connect ----
export interface Quick { user: string; host: string; port: number }
export function parseQuick(s: string): Quick | null {
  s = s.trim().replace(/^ssh:\/\//, "").replace(/\/$/, "");
  const at = s.lastIndexOf("@");
  const user = at >= 0 ? s.slice(0, at) : "";
  const rest = s.slice(at + 1);
  const m = /^\[([^\]]+)\](?::(\d+))?$/.exec(rest) ?? /^([^:\s]+)(?::(\d+))?$/.exec(rest) ?? (/^[0-9a-fA-F:.%\w]+$/.test(rest) && rest.split(":").length > 2 ? [rest, rest] : null);
  if (!m || !m[1]) return null;
  const port = m[2] ? Number(m[2]) : 0;
  return port > 65535 || (m[2] && port < 1) ? null : { user, host: m[1], port };
}

// ---- paste ----
/** Drops control characters that could act as keystrokes when pasted. */
export const cleanPaste = (s: string) => s.replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f]/g, "");
/** Makes characters visible that could hide or reorder text in a confirmation. */
export const showHidden = (s: string) => s.replace(/[\u00ad\u061c\u115f\u1160\u180e\u200b-\u200f\u2028-\u202e\u2060-\u206f\u3164\ufeff\uffa0]/g, (c) => `‹U+${c.charCodeAt(0).toString(16).toUpperCase().padStart(4, "0")}›`);
export const lineCount = (s: string) => s.replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n").length;
/** A trailing newline runs the command too, so one line with a newline counts. */
export const runsOnPaste = (s: string) => /[\r\n]/.test(s);

// ---- sending commands ----
/** What the keyboard would send for a text of one or more lines. */
export const keystrokes = (text: string, enter: boolean) => cleanPaste(text).replace(/\r\n?|\n/g, "\r").replace(/\r$/, "") + (enter ? "\r" : "");
// {{name}} in a saved command. Templates such as {{.Names}} are something else.
const VARIABLE = /\{\{ *([\p{L}\p{N}_-]+(?: [\p{L}\p{N}_-]+)*) *\}\}/gu;
/** Filled in from the terminal itself. */
export const OWN = ["session", "host"];
/** What the user must fill in, in the order it is used. */
export const variables = (text: string) => [...new Set([...text.matchAll(VARIABLE)].map((m) => m[1]))].filter((n) => !OWN.includes(n));
/** Fills in one pass, so a value is never read as a variable. A value cannot start a new line. */
export const fill = (text: string, values: Record<string, string>) => text.replace(VARIABLE, (all, n: string) => (Object.hasOwn(values, n) ? values[n].replace(/[\r\n]+/g, " ") : all));

/** Commands that restart, wipe or delete. A safety net, not a complete list. */
const RISKY = new RegExp("^(" + [
  // Several systems
  "rel(o(a(d)?)?)?", "reboot", "shutdown", "halt", "poweroff", String.raw`init\s+[06]`, String.raw`systemctl\s+(reboot|poweroff|halt)`,
  "erase", "delete", "del", "rm", String.raw`mkfs\S*`, "dd", "purge", "factory-?reset", String.raw`format\s+\S*(:|flash|disk|boot|log)\S*`,
  // IOS, NX-OS, XR, EOS
  String.raw`wr(i(te)?)?\s+er(a(se)?)?`, String.raw`configure\s+replace`, String.raw`commit\s+replace`, String.raw`hw-module\s.*\breload`, String.raw`default\s+interface`,
  String.raw`crypto\s+key\s+zeroize`, String.raw`debug\s+all`, String.raw`no\s+(router|vlan)`,
  // Junos
  String.raw`request\s+(system|vmhost|chassis)\s.*(reboot|halt|power-off|zeroize|restart)`, String.raw`load\s+(override|factory-default)`,
  // FortiOS
  String.raw`exec(ute)?\s+(reboot|shutdown|factoryreset\d*|formatlogdisk|restore)`,
  // VRP
  String.raw`reset\s+saved-configuration`,
  // RouterOS
  String.raw`/\S.*\b(remove|reboot|reset-configuration|shutdown)`,
].join("|") + String.raw`)(\s|$)`, "i");
export const isRisky = (text: string) => cleanPaste(text).split(/[\r\n;|]|&&/).some((l) => RISKY.test(l.trim().replace(/^((sudo|do|run|admin)\s+)+/i, "")));
/** A line that asks for a secret must never receive a command. */
export const asksSecret = (line: string) =>
  /(pass(word|wd|phrase|code)|adgangskode|kodeord|kennwort|\bpin\b|secret|token|pre-?shared key|verification code|\botp\b|\bresponse\b).*[:?]\s*$/i.test(line)
  || /^[^#$%>]*\bpass(word|phrase|code)\s*>?\s*$/i.test(line);

// ---- session tree ----
export type Row =
  | { kind: "section"; id: string; name: string; open: boolean }
  | { kind: "folder"; id: string; depth: number; folder: Folder; open: boolean }
  | { kind: "session"; key: string; list: string; index: number; depth: number };

export const rowKey = (r: Row) => (r.kind === "session" ? r.key : r.id);
export interface Cursor { at: number; key: string; list?: string; id?: string }
/** Finds the row the cursor was put on after the list has changed. */
export function findRow(rows: Row[], c: Cursor, idOf: (r: Row) => string | undefined): number {
  const same = (r: Row) => (c.id ? r.kind === "session" && r.list === c.list && idOf(r) === c.id : rowKey(r) === c.key);
  if (rows[c.at] && same(rows[c.at])) return c.at;
  let i = rows.findIndex(same);
  if (i < 0) i = rows.findIndex((r) => rowKey(r) === c.key); // not loaded yet, or gone
  return i >= 0 ? i : Math.max(0, Math.min(c.at, rows.length - 1));
}

/** Flattens the visible part of the tree. Sessions are addressed by position and loaded on demand. */
export function flatten(tree: Tree, open: Set<string>, names: { fav: string; recent: string; all: string }): Row[] {
  const out: Row[] = [];
  const kids = new Map<string, Folder[]>();
  for (const f of tree.folders) (kids.get(f.parentId) ?? kids.set(f.parentId, []).get(f.parentId)!).push(f);
  const list = (id: string, n: number, depth: number) => {
    for (let index = 0; index < n; index++) out.push({ kind: "session", key: `${id}:${index}`, list: id, index, depth });
  };
  const walk = (parent: string, depth: number) => {
    for (const folder of kids.get(parent) ?? []) {
      const isOpen = open.has(folder.id);
      out.push({ kind: "folder", id: folder.id, depth, folder, open: isOpen });
      if (isOpen) {
        walk(folder.id, depth + 1);
        list(folder.id, folder.sessionCount, depth + 1);
      }
    }
  };
  for (const [id, name, items] of [["$fav", names.fav, tree.favorites], ["$recent", names.recent, tree.recent]] as const) {
    if (!items.length) continue;
    out.push({ kind: "section", id, name, open: open.has(id) });
    if (open.has(id)) list(id, items.length, 0);
  }
  out.push({ kind: "section", id: "$all", name: names.all, open: open.has("$all") });
  if (open.has("$all")) {
    walk("", 0);
    list("", tree.rootCount, 0);
  }
  return out;
}

/** "Parent / Child" labels for folder menus. */
export function folderPaths(folders: Folder[]): { id: string; path: string }[] {
  const by = new Map(folders.map((f) => [f.id, f]));
  const path = (f: Folder, n = 0): string => {
    const p = by.get(f.parentId);
    return p && n < 64 ? `${path(p, n + 1)} / ${f.name}` : f.name;
  };
  return folders.map((f) => ({ id: f.id, path: path(f) })).sort((a, b) => a.path.localeCompare(b.path));
}

/** The host in what a terminal says of itself, or "" for a shell or a serial line. */
export function hostOf(detail: string): string {
  const s = detail.slice(detail.lastIndexOf("@") + 1).trim(), v6 = /^\[([\da-f:.]+(?:%\w+)?)\](?::\d+)?$/i.exec(s);
  if (v6) return v6[1];
  if (/^[\da-f]*:[\da-f:.]*:[\da-f:.]*(%\w+)?$/i.test(s)) return s;
  const m = /^([\w.-]+?)(?::\d+)?$/.exec(s);
  return m && !/^COM\d+$/i.test(m[1]) ? m[1] : "";
}
