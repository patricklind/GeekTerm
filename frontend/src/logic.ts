// Pure functions, kept apart from React so they can be tested directly.
import type { Folder, Tree } from "./api";
import type { Question, Spec } from "./term";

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
/** The tabs without a terminal, and the one to show then. A tab goes with its last terminal. */
export function withoutPane<T extends { id: string; layout: Layout; focus: string; max?: string }>(tabs: T[], current: string, id: string): { tabs: T[]; current: string } {
  const i = tabs.findIndex((x) => panes(x.layout).includes(id));
  if (i < 0) return { tabs, current };
  const tab = tabs[i], layout = remove(tab.layout, id);
  if (!layout) return { tabs: tabs.filter((x) => x !== tab), current: current === tab.id ? (tabs[i + 1] ?? tabs[i - 1])?.id ?? "" : current };
  const rest = panes(layout);
  return { tabs: tabs.map((x) => (x === tab ? { ...x, layout, focus: rest.includes(x.focus) ? x.focus : rest[0], max: x.max === id ? undefined : x.max } : x)), current };
}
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

// ---- moving terminals about ----
export type Side = "left" | "right" | "top" | "bottom";
/** Where something is let go: beside a terminal, in the middle of it, or, when at is "", beside all of them. */
export interface Spot { at: string; side: Side | "middle" }
const alone = (l: Layout, dir: "row" | "col"): number => ("pane" in l ? 1 : l.dir === dir ? alone(l.a, dir) + alone(l.b, dir) : 1);

/** Puts what beside a terminal, or beside everything, where it gets as much room as the others in the line. */
export function place(l: Layout, what: Layout, { at, side }: Spot): Layout {
  if (at === "" || ("pane" in l && l.pane === at)) {
    const dir = side === "left" || side === "right" ? "row" : "col", first = side === "left" || side === "top";
    const share = at === "" ? alone(what, dir) / (alone(what, dir) + alone(l, dir)) : 0.5;
    return first ? { dir, ratio: share, a: what, b: l } : { dir, ratio: 1 - share, a: l, b: what };
  }
  return "pane" in l ? l : { ...l, a: place(l.a, what, { at, side }), b: place(l.b, what, { at, side }) };
}
export function swap(l: Layout, one: string, two: string): Layout {
  if ("pane" in l) return l.pane === one ? { pane: two } : l.pane === two ? { pane: one } : l;
  return { ...l, a: swap(l.a, one, two), b: swap(l.b, one, two) };
}
/** All of equal size: beside each other, below each other, or in rows. */
export function arrange(ids: string[], how: "row" | "col" | "grid"): Layout {
  // Halved and halved again: a long line one inside the other would be too deep to be kept.
  const line = (all: Layout[], dir: "row" | "col"): Layout => {
    const n = Math.ceil(all.length / 2);
    return n === all.length ? all[0] : { dir, ratio: n / all.length, a: line(all.slice(0, n), dir), b: line(all.slice(n), dir) };
  };
  const single = ids.map((pane): Layout => ({ pane }));
  if (how !== "grid") return line(single, how);
  const wide = Math.ceil(Math.sqrt(ids.length)), high = Math.ceil(ids.length / wide), rows: Layout[] = [];
  // The first rows are the full ones.
  for (let at = 0, r = 0; r < high; r++) { const n = Math.ceil((ids.length - at) / (high - r)); rows.push(line(single.slice(at, at + n), "row")); at += n; }
  return line(rows, "col");
}
/** The nearest terminal on that side of one, that it shares the most edge with. */
export function beside(rects: Record<string, Rect>, id: string, side: Side): string {
  const r = rects[id], near = (a: number, b: number) => Math.abs(a - b) < 1e-6;
  let best = "", most = 1e-6;
  for (const [k, o] of Object.entries(rects)) {
    if (k === id) continue;
    const row = side === "left" || side === "right";
    const touches = side === "left" ? near(o.x + o.w, r.x) : side === "right" ? near(r.x + r.w, o.x) : side === "top" ? near(o.y + o.h, r.y) : near(r.y + r.h, o.y);
    const shared = row ? Math.min(o.y + o.h, r.y + r.h) - Math.max(o.y, r.y) : Math.min(o.x + o.w, r.x + r.w) - Math.max(o.x, r.x);
    if (touches && shared > most) { best = k; most = shared; }
  }
  return best;
}
/** One step with the keyboard: changes place with the neighbour, or takes the whole side when there is none. */
export function shift(l: Layout, id: string, side: Side): Layout {
  const { rects } = measure(l), next = beside(rects, id, side);
  if (next) return swap(l, id, next);
  const r = rects[id], rest = remove(l, id);
  return !rest || (side === "left" || side === "right" ? r.h : r.w) > 1 - 1e-6 ? l : place(rest, { pane: id }, { at: "", side });
}
/** Makes a terminal larger or smaller, by the dividing line nearest to it in that direction. */
export function grow(l: Layout, id: string, dir: "row" | "col", by: number): Layout {
  if ("pane" in l) return l;
  const k = panes(l.a).includes(id) ? "a" : "b", inner = grow(l[k], id, dir, by);
  if (inner !== l[k]) return { ...l, [k]: inner };
  return l.dir === dir && panes(l).includes(id) ? { ...l, ratio: Math.min(0.9, Math.max(0.1, l.ratio + (k === "a" ? by : -by))) } : l;
}
const LEAST = { w: 240, h: 120 }; // pixels where a terminal is still of use
/** Whether no terminal becomes too small. One that was so already does not count. */
export function roomy(was: Record<string, Rect>, is: Record<string, Rect>, w: number, h: number): boolean {
  return Object.entries(is).every(([id, r]) => (r.w * w >= LEAST.w - 1 || was[id]?.w <= r.w + 1e-6) && (r.h * h >= LEAST.h - 1 || was[id]?.h <= r.h + 1e-6));
}
/** What holds them all. */
export function around(all: Rect[]): Rect {
  const x = Math.min(...all.map((r) => r.x)), y = Math.min(...all.map((r) => r.y));
  return { x, y, w: Math.max(...all.map((r) => r.x + r.w)) - x, h: Math.max(...all.map((r) => r.y + r.h)) - y };
}
const RIM = 16; // pixels at the edge of the work area that mean all of it
const band = (n: number) => Math.min(120, Math.max(40, n / 4));
/** What the pointer means, in pixels of a work area of w times h. */
export function spotAt(rects: Record<string, Rect>, x: number, y: number, w: number, h: number): Spot | null {
  if (x < 0 || y < 0 || x > w || y > h) return null;
  const nearest = (d: Record<Side, number>) => (Object.keys(d) as Side[]).reduce((a, b) => (d[b] < d[a] ? b : a));
  const all = { left: x, right: w - x, top: y, bottom: h - y }, out = nearest(all);
  if (Object.keys(rects).length > 1 && all[out] <= RIM) return { at: "", side: out };
  for (const [at, r] of Object.entries(rects)) {
    const px = x - r.x * w, py = y - r.y * h, pw = r.w * w, ph = r.h * h;
    if (px < 0 || py < 0 || px > pw || py > ph) continue;
    // As shares of the band, so that the corners are divided fairly in a wide terminal.
    const part = { left: px / band(pw), right: (pw - px) / band(pw), top: py / band(ph), bottom: (ph - py) / band(ph) }, side = nearest(part);
    return { at, side: part[side] < 1 ? side : "middle" };
  }
  return null;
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
/** What in a text ought not to be read by everyone. It finds the usual, not all. */
export function risks(text: string): ("address" | "secret")[] {
  const out: ("address" | "secret")[] = [];
  const v4 = [...text.matchAll(/(?<![\d.])(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})(?![\d.]*\d)/g)];
  if (v4.some((m) => m.slice(1).every((n) => Number(n) < 256) && m[1] !== "127" && m[0] !== "0.0.0.0")) out.push("address");
  if (/PRIVATE KEY-----|\b(password|passwd|passphrase|secret|community|api[ _-]?key|token|adgangskode|kodeord)\b\s*[:=]\s*\S|\b(enable secret|password|secret|community|key)\s+(\d\s+)?(?=\S*\d)\S{5,}/i.test(text)) out.push("secret");
  return out;
}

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
export type System = "darwin" | "windows" | "linux";
export const systemOf = (platform: string): System => (platform.startsWith("Mac") ? "darwin" : platform.startsWith("Win") ? "windows" : "linux");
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
/** user:password@host, as links have it. The password would be shown, and kept as a user name. */
export const holdsPassword = (s: string) => /(:|%3a).*@/i.test(s.trim().replace(/^ssh(:\/\/|\s)/, ""));
export interface Quick { user: string; host: string; port: number }
export function parseQuick(s: string): Quick | null {
  // A command as it is written in a shell, with the two options that say where to.
  const c = /^ssh\s+(?:-p\s*(\d+)\s+)?(?:-l\s*(\S+)\s+)?([^\s-]\S*)(?:\s+-p\s*(\d+))?$/.exec(s.trim());
  if (c) {
    const q = parseQuick(c[3]), port = Number(c[1] ?? c[4] ?? q?.port);
    return !q || port > 65535 || ((c[1] ?? c[4]) && port < 1) ? null : { ...q, user: c[2] ?? q.user, port };
  }
  if (/\s/.test(s.trim())) return null;
  s = s.trim().replace(/^ssh:\/\//, "").replace(/\/$/, "");
  const at = s.lastIndexOf("@");
  const user = at >= 0 ? s.slice(0, at) : "";
  const rest = s.slice(at + 1);
  if (/:|%3a/i.test(user)) return null; // holdsPassword; -l takes a name that has one
  let target: URL;
  try {
    const address = rest.startsWith("[") || rest.split(":").length <= 2 ? rest : `[${rest}]`;
    target = new URL(`ssh://${address}`);
  } catch {
    return null;
  }
  if (target.username || target.password || (target.pathname && target.pathname !== "/") || target.search || target.hash) return null;
  let host = target.hostname.replace(/^\[|\]$/g, "");
  if (!host) return null;
  if (!rest.includes("%")) host = decodeURIComponent(host); // letters such as å are written as they were
  const port = target.port ? Number(target.port) : 0;
  return target.port && port < 1 ? null : { user, host, port };
}

/** An address that says more than the host, such as admin@sw1:2222, taken apart for the fields it belongs in. What may be a password after the user is left, as a host with a colon is not saved. */
export function splitAddress(s: string): Quick | null {
  const q = /[@:]|^ssh\s/.test(s.trim()) ? parseQuick(s) : null;
  return q && !/:|%3a/i.test(q.user) && (q.user || q.port || /^ssh[\s:]/.test(s.trim())) ? q : null;
}

/** The sessions that are offered for what was typed, and the one that Enter takes: the one with just that name. When several have it, none is taken by itself. */
export function quickHits<T extends { name: string }>(found: T[], typed: string, most = 6): { list: T[]; at: number; several: boolean } {
  const want = typed.trim().toLowerCase(), named = want ? found.filter((x) => x.name.toLowerCase() === want) : [];
  return { list: [...named, ...found.filter((x) => !named.includes(x))].slice(0, most), at: named.length === 1 ? 0 : -1, several: named.length > 1 };
}

/** Whether a connection failed because the equipment of this session only knows old encryption, and not a jump host. Reads the text of the core as it is in English. */
export const tooOld = (why: string) => /Allow (legacy algorithms|old TLS versions) in the session$/.test(why);

// ---- port forwards ----
/** One as it is shown in fields. The core stores "L 8080:host:80", "R 8080:host:80" or "D 1080". */
export interface Forward { kind: "L" | "R" | "D"; port: string; host: string; to: string }
export function writeForward(f: Forward): string {
  if (f.kind === "D") return `D ${f.port}`;
  return `${f.kind} ${f.port}:${f.host.includes(":") ? `[${f.host}]` : f.host}:${f.to}`;
}
/** sw1:443 or 10.0.0.5:443 in the address of a forward, taken apart. More colons are an IPv6 address. */
export function splitTarget(host: string): { host: string; to: string } | null {
  const m = /^([^:]+):(\d{1,5})$/.exec(host);
  return m && { host: m[1], to: m[2] };
}
/** Null for one that the fields cannot show without a loss, such as one with an address to listen on. */
export function readForward(s: string): Forward | null {
  const m = /^(?:D (\d*)|([LR]) (\d*):(\[[^\[\]\s]*\]|[^:\[\]\s]*):(\d*))$/.exec(s);
  if (!m) return null;
  const f: Forward = m[2] ? { kind: m[2] as "L" | "R", port: m[3], host: m[4].replace(/^\[|\]$/g, ""), to: m[5] } : { kind: "D", port: m[1], host: "", to: "" };
  return writeForward(f) === s ? f : null;
}

// ---- find in the terminal ----
export interface Hits { n: number; at: number; more: boolean }
/** Counts what is found, and which of them starts at the marked place. Lines are whole, with the row they begin on. Longer ones than longest are not searched, as a pattern can take seconds on one. */
export function countHits(lines: Iterable<{ row: number; text: string }>, cols: number, find: RegExp, mark?: { x: number; y: number }, most = 1000, until = Infinity, longest = Infinity): Hits {
  let n = 0, at = 0, more = false;
  for (const { row, text } of lines) {
    if (Date.now() > until) return { n, at, more: true };
    if (text.length > longest) { more = true; continue; }
    for (const m of text.matchAll(find)) {
      if (!m[0]) continue;
      if (n >= most) return { n, at, more: true };
      n++;
      const y = row + Math.floor(m.index / cols), x = m.index % cols;
      if (mark && (y < mark.y || (y === mark.y && x <= mark.x))) at = n;
    }
  }
  return { n, at, more };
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
export interface TreePosition { level: number; posinset: number; setsize: number }
/** ARIA positions for the full logical tree, including rows outside the virtualized viewport. */
export function treePositions(rows: Row[]): TreePosition[] {
  const groupOf = (r: Row) => {
    if (r.kind === "section") return "sections";
    if (r.kind === "session" && r.list === "$hits") return "search";
    if (r.kind === "session" && r.list.startsWith("$")) return "section:" + r.list;
    if (r.kind === "folder") return "parent:" + (r.folder.parentId || "$all");
    return "parent:" + (r.list || "$all");
  };
  const levelOf = (r: Row) => r.kind === "section" || (r.kind === "session" && r.list === "$hits") ? 1
    : r.kind === "session" && r.list.startsWith("$") ? 2 : r.depth + 2;
  const groups = new Map<string, number[]>();
  rows.forEach((r, i) => { const key = groupOf(r); const group = groups.get(key); if (group) group.push(i); else groups.set(key, [i]); });
  const result = new Array<TreePosition>(rows.length);
  for (const indices of groups.values()) indices.forEach((index, i) => {
    result[index] = { level: levelOf(rows[index]), posinset: i + 1, setsize: indices.length };
  });
  return result;
}

/** How a selected login profile supplies the user name shown in the session editor. */
export function credentialUsernameHint(profile?: { name: string; username: string; usernameRef: string }):
  { kind: "value"; value: string } | { kind: "profile"; name: string } | undefined {
  if (profile?.username) return { kind: "value", value: profile.username };
  if (profile?.usernameRef) return { kind: "profile", name: profile.name };
  return undefined;
}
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

/** How many sessions each folder has, with those in the folders below it. */
export function countAll(folders: Folder[]): Map<string, number> {
  const by = new Map(folders.map((f) => [f.id, f])), sum = new Map(folders.map((f) => [f.id, 0]));
  for (const f of folders) for (let at: Folder | undefined = f, n = 0; at && n < 64; at = by.get(at.parentId), n++) sum.set(at.id, sum.get(at.id)! + f.sessionCount);
  return sum;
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

/** The folders that something can be put in: for a folder not itself, nor one inside it. */
export function foldersFor(folders: Folder[], id = ""): { id: string; path: string }[] {
  const by = new Map(folders.map((f) => [f.id, f])), inside = (x: string, n = 0): boolean => !!x && n < 64 && (x === id || inside(by.get(x)?.parentId ?? "", n + 1));
  return folderPaths(folders).filter((f) => !id || !inside(f.id));
}

/** The host in what a terminal says of itself, or "" for a shell or a serial line. */
export function hostOf(detail: string): string {
  const s = detail.slice(detail.lastIndexOf("@") + 1).trim(), v6 = /^\[([\da-f:.]+(?:%\w+)?)\](?::\d+)?$/i.exec(s);
  if (v6) return v6[1];
  if (/^[\da-f]*:[\da-f:.]*:[\da-f:.]*(%\w+)?$/i.test(s)) return s;
  const m = /^([\w.-]+?)(?::\d+)?$/.exec(s);
  return m && !/^COM\d+$/i.test(m[1]) ? m[1] : "";
}

// ---- how a terminal is doing ----
/** The same word everywhere: tab, session list, status bar and the list of open terminals. */
export type Status = "wait" | "connecting" | "again" | "closed" | "connected";
export const statusOf = (p: { state: "connecting" | "connected" | "closed"; again: boolean }, waits: boolean): Status =>
  waits ? "wait" : p.state === "closed" && p.again ? "again" : p.state;
const NEEDS: Status[] = ["wait", "connecting", "again", "closed", "connected"], HAS: Status[] = ["wait", "connected", "connecting", "again", "closed"];
/** Of several panes in a tab, the one that needs the user most. */
export const worst = (l: Status[]): Status => NEEDS.find((s) => l.includes(s)) ?? "closed";
/** Of several terminals of one session: open is open, whatever the others do. */
export const best = (l: Status[]): Status => HAS.find((s) => l.includes(s)) ?? "closed";

/** Moves one element. Both are places in the list as it is before. */
export function moveTo<T>(list: T[], from: number, to: number): T[] {
  if (from < 0 || from >= list.length || from === to) return list;
  const rest = list.filter((_, i) => i !== from);
  rest.splice(Math.max(0, Math.min(rest.length, to)), 0, list[from]);
  return rest;
}

/** The time in an answer to a ping, of any of the programs that are used. */
export function pingTime(line: string): string {
  const m = /[=<](\d+(?:[.,]\d+)?)\s?ms\b/.exec(line);
  return m ? `${line[m.index] === "<" ? "<" : ""}${m[1]}` : "";
}

export interface Sample { at: number; done: number }
/** How long is left in seconds, judged by the last ten; -1 when it cannot be told. still is how long nothing has come. */
export function pace(seen: Sample[], total: number, now: number): { left: number; still: number } {
  const last = seen.at(-1);
  if (!last) return { left: -1, still: 0 };
  const from = seen.find((x) => now - x.at <= 10_000) ?? last, time = now - from.at, moved = last.done - from.done;
  return { still: Math.floor((now - last.at) / 1000), left: total > 0 && time >= 3000 && moved > 0 ? Math.max(0, (total - last.done) * time / moved / 1000) : -1 };
}

/** How a network of this length can be divided. The networks of IPv6 end at /64, unless it is smaller itself. */
export function divisions(bits: number, width: number): { bits: number; parts: bigint; hosts: bigint }[] {
  const last = width === 128 && bits < 64 ? 64 : width, out = [];
  for (let n = bits + 1; n <= last; n++) {
    const size = 1n << BigInt(width - n);
    out.push({ bits: n, parts: 1n << BigInt(n - bits), hosts: width === 32 && n < 31 ? size - 2n : size });
  }
  return out;
}

/** A question a terminal waits for an answer to. Its number is never used again. */
export interface Ask { pane: string; id: number; q: Question }
export const putAsk = (all: Ask[], a: Ask): Ask[] => (all.some((x) => x.pane === a.pane && x.id === a.id) ? all : [...all, a]);

/** All that are selected, when this one is. While something is searched for, only those that are found, as the others cannot be seen. */
export function chosenWith<T extends { id: string }>(one: T, picked: Map<string, T>, hits: T[] | null): T[] {
  if (!picked.has(one.id)) return [one];
  const found = hits && new Set(hits.map((x) => x.id)), all = [...picked.values()].filter((x) => !found || found.has(x.id));
  return all.length > 1 ? all : [one];
}
