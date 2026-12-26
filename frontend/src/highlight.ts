// Colours words in terminal output. Only what is on screen is examined, so the
// cost does not grow with the amount of output or scrollback.
import type { IDisposable, IMarker, ITheme, Terminal } from "@xterm/xterm";
import type { Colour, Highlight } from "./api";

export interface Rule { re: RegExp; color: Colour }
export interface Span { from: number; to: number; color: Colour }

export function compile(list: Highlight[]): Rule[] {
  return list.flatMap(({ pattern, color, case: exact }) => {
    try { return [{ re: new RegExp(pattern, exact ? "g" : "gi"), color }]; } catch { return []; }
  });
}

/** Where the rules match. The first rule wins where two overlap. */
export function spans(text: string, rules: Rule[]): Span[] {
  const out: Span[] = [];
  for (const { re, color } of rules) {
    re.lastIndex = 0;
    for (let m = re.exec(text); m; m = re.exec(text)) {
      if (!m[0]) { re.lastIndex++; continue; }
      const from = m.index, to = from + m[0].length;
      if (!out.some((s) => from < s.to && to > s.from)) out.push({ from, to, color });
    }
  }
  return out;
}

const MAX_LINE = 2000, MAX_MARKS = 500, SLOW = 150;

export class Highlighter {
  private rules: Rule[] = [];
  private theme: ITheme = {};
  private marks: IMarker[] = [];
  private timer = 0;
  private events: IDisposable[];

  constructor(private x: Terminal, private tooSlow: () => void) {
    const later = () => this.later();
    this.events = [x.onWriteParsed(later), x.onScroll(later), x.onResize(later), x.buffer.onBufferChange(later)];
  }

  set(p: { highlight: boolean; highlights: Highlight[] }, theme: ITheme) {
    this.rules = p.highlight ? compile(p.highlights) : [];
    this.theme = theme;
    this.clear();
    this.later();
  }
  dispose() {
    clearTimeout(this.timer);
    this.events.forEach((e) => e.dispose());
    this.clear();
  }

  private later() {
    if (!this.timer && this.rules.length) this.timer = window.setTimeout(() => { this.timer = 0; this.scan(); }, 80);
  }
  private clear() {
    this.marks.forEach((m) => m.dispose()); // takes the decorations along
    this.marks = [];
  }

  private scan() {
    this.clear();
    const b = this.x.buffer.active;
    if (b.type !== "normal") return; // full-screen programs have their own colours
    const began = performance.now(), end = Math.min(b.length, b.viewportY + this.x.rows);
    let y = b.viewportY;
    while (y > 0 && b.getLine(y)?.isWrapped) y--; // begin where the line begins
    while (y < end) {
      let last = y + 1;
      while (last < end && b.getLine(last)?.isWrapped) last++;
      let text = "";
      for (let i = y; i < last; i++) text += b.getLine(i)!.translateToString(i === last - 1);
      if (text.length <= MAX_LINE && text.trim()) {
        const found = spans(text, this.rules);
        if (found.length) this.paint(y, last, found);
      }
      if (performance.now() - began > SLOW) { this.rules = []; this.clear(); return this.tooSlow(); }
      if (this.marks.length > MAX_MARKS) return;
      y = last;
    }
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
