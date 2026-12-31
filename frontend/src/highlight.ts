// Colours words in terminal output. Only what is on screen is examined, so the
// cost does not grow with the amount of output or scrollback.
import type { IDisposable, IMarker, ITheme, Terminal } from "@xterm/xterm";
import type { Colour, Highlight } from "./api";
import { literal } from "./logic";
import type { Span } from "./match";

// A regular expression can take for ever on an unlucky line and cannot be
// interrupted. It therefore runs in a worker, which can be stopped.
const LIMIT = 1000;
let worker: Worker | null = null;
let rules: Highlight[] = [];
let kinds: Record<string, Highlight[]> = {}; // more, for each kind of equipment
let next = 0;
let slow = () => {};
const waiting = new Map<number, { done: (s: Span[][] | null) => void; timer: number }>();

/** The text that a pattern stands for, when it finds just that text; otherwise null. */
export function textOf(pattern: string): string | null {
  const s = pattern.replace(/\\([.*+?^${}()|[\]\\/])/g, "$1");
  return literal(s) === pattern ? s : null;
}

export const onSlowRule = (f: () => void) => { slow = f; };
export function setRules(list: Highlight[], more: Record<string, Highlight[]>) {
  if (JSON.stringify([list, more]) === JSON.stringify([rules, kinds])) return;
  rules = list;
  kinds = more;
  if (rules.length || Object.keys(kinds).length) worker?.postMessage({ id: 0, rules, kinds });
  else stop();
}
const any = (kind: string) => rules.length > 0 || !!kinds[kind]?.length;
function stop() {
  worker?.terminate();
  worker = null;
  for (const w of waiting.values()) { clearTimeout(w.timer); w.done(null); }
  waiting.clear();
}
function ask(lines: string[], kind: string): Promise<Span[][] | null> {
  if (!worker) {
    worker = new Worker(new URL("./match.worker.ts", import.meta.url), { type: "module" });
    worker.onmessage = (e: MessageEvent<{ id: number; found: Span[][] }>) => {
      const w = waiting.get(e.data.id);
      waiting.delete(e.data.id);
      // One slow request must not make those queued behind it look slow.
      for (const [id, x] of waiting) { clearTimeout(x.timer); x.timer = window.setTimeout(late, LIMIT, id); }
      if (w) { clearTimeout(w.timer); w.done(e.data.found); }
    };
    worker.onerror = stop;
    worker.postMessage({ id: 0, rules, kinds });
  }
  const id = ++next;
  worker.postMessage({ id, lines, kind });
  return new Promise((done) => waiting.set(id, { done, timer: window.setTimeout(late, LIMIT, id) }));
}
function late(id: number) {
  if (!waiting.has(id)) return;
  rules = [];
  kinds = {};
  stop();
  slow();
}

const MAX_LINE = 2000, MAX_MARKS = 1000;
interface Line { first: number; last: number; text: string }

export class Highlighter {
  /** The kind of equipment, which may have rules of its own. */
  kind = "";
  private theme: ITheme = {};
  private marks: IMarker[] = [];
  private timer = 0;
  private busy = false;
  private again = false;
  private gone = false;
  private events: IDisposable[];

  constructor(private x: Terminal) {
    const later = () => this.later();
    this.events = [x.onWriteParsed(later), x.onScroll(later), x.onResize(later), x.buffer.onBufferChange(later)];
  }

  /** Called when the theme or the rules may have changed. */
  refresh(theme: ITheme) {
    this.theme = theme;
    if (!any(this.kind)) this.clear();
    this.later();
  }
  dispose() {
    this.gone = true;
    clearTimeout(this.timer);
    this.events.forEach((e) => e.dispose());
    this.clear();
  }

  private later() {
    if (this.gone || !any(this.kind)) return;
    if (this.busy) this.again = true;
    else if (!this.timer) this.timer = window.setTimeout(() => { this.timer = 0; void this.scan(); }, 80);
  }
  private clear() {
    this.marks.forEach((m) => m.dispose()); // takes the decorations along
    this.marks = [];
  }

  private text(first: number, last: number) {
    let s = "";
    for (let y = first; y < last; y++) s += this.x.buffer.active.getLine(y)?.translateToString(y === last - 1) ?? "";
    return s;
  }
  private visible(): Line[] {
    const b = this.x.buffer.active, out: Line[] = [], end = Math.min(b.length, b.viewportY + this.x.rows);
    if (b.type !== "normal") return out; // full-screen programs have their own colours
    let y = b.viewportY;
    // Begin where the line begins, but do not follow a very long one back.
    for (let n = Math.ceil(MAX_LINE / this.x.cols); n > 0 && y > 0 && b.getLine(y)?.isWrapped; n--) y--;
    while (y < end) {
      let last = y + 1;
      while (last < end && b.getLine(last)?.isWrapped) last++;
      const text = this.text(y, last);
      if (text.trim()) out.push({ first: y, last, text: text.slice(0, 2 * MAX_LINE) });
      y = last;
    }
    return out;
  }

  private async scan() {
    const lines = this.visible(), b = this.x.buffer.active;
    if (!lines.length) return this.clear();
    this.busy = true;
    // Shows how far the text has moved while the worker was looking.
    const at = b.baseY + b.cursorY, pin = this.x.registerMarker(0);
    const found = await ask(lines.map((l) => l.text), this.kind);
    this.busy = false;
    if (this.gone) return;
    const moved = pin && pin.line >= 0 ? pin.line - at : null;
    pin?.dispose();
    this.clear();
    if (found && moved !== null && this.x.buffer.active === b) {
      // From the bottom, so that the newest lines come first.
      for (let i = lines.length - 1; i >= 0 && this.marks.length < MAX_MARKS; i--) {
        const first = lines[i].first + moved, last = lines[i].last + moved;
        if (found[i].length && first >= 0 && this.text(first, last).startsWith(lines[i].text)) this.paint(first, last, found[i]);
      }
    }
    if (this.again) { this.again = false; this.later(); }
  }

  /** Text positions are not columns: a wide character takes two. */
  private paint(first: number, last: number, found: Span[]) {
    const b = this.x.buffer.active;
    let at = 0;
    for (let y = first; y < last; y++) {
      const line = b.getLine(y)!;
      let run: { x: number; w: number; color: Colour } | null = null;
      const flush = () => { if (run) this.mark(y, run.x, run.w, run.color); run = null; };
      for (let x = 0; x < line.length; x++) {
        const cell = line.getCell(x)!, w = cell.getWidth();
        if (!w) continue;
        const color = found.find((s) => at >= s.from && at < s.to)?.color;
        if (run && run.color === color) run.w += w;
        else { flush(); if (color) run = { x, w, color }; }
        at += cell.getChars().length || 1;
      }
      flush();
    }
  }
  private mark(y: number, x: number, width: number, color: Colour) {
    const b = this.x.buffer.active, marker = this.x.registerMarker(y - b.baseY - b.cursorY);
    if (!marker) return;
    this.marks.push(marker);
    this.x.registerDecoration({ marker, x, width, foregroundColor: this.theme[color] });
  }
}
