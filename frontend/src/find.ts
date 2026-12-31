// Finds a pattern in a terminal. A regular expression can take for ever on an
// unlucky line and cannot be interrupted. It therefore runs in a worker, which
// can be stopped, and gets a part of the text at a time.
import type { IBufferLine, Terminal } from "@xterm/xterm";
import type { Hits } from "./logic";

const PART = 500; // lines at a time
const LIMIT = 1000; // ms for one part
const WHOLE = 5000; // ms for a search that finds nothing
const TRIES = 5; // when the terminal gets another size
const COUNT = 300, MOST = 1000; // ms, and how many are counted

/** What the worker is asked: to find one, or to count them. Places are in the text of a line, never in cells. */
export type Ask = { lines: string[]; pattern: string } & ({ back: boolean; min: number; max: number } | { most: number; mark: { line: number; from: number } | null });
/** The line, the place in it, and how long it is. */
export type Match = [number, number, number];
export type Answer = Match | Hits | null;

function* all(text: string, find: RegExp) { for (const m of text.matchAll(find)) if (m[0]) yield m; }
/** The first in the lines, or the last in the first line that has one, that begins from min and before max. */
export function seek(lines: string[], pattern: string, back: boolean, min = 0, max = Infinity): Match | null {
  const find = new RegExp(pattern, "gi");
  for (let i = 0; i < lines.length; i++) {
    let hit: Match | null = null;
    for (const m of all(lines[i], find)) {
      if (m.index >= max) break;
      if (m.index < min) continue;
      hit = [i, m.index, m[0].length];
      if (!back) break;
    }
    if (hit) return hit;
  }
  return null;
}
/** How many there are, but not more than most, and the number of the marked one; 0 when it is not among them. */
export function count(lines: string[], pattern: string, most: number, mark: { line: number; from: number } | null): Hits {
  const find = new RegExp(pattern, "gi");
  let n = 0, at = 0;
  for (let i = 0; i < lines.length; i++) for (const m of all(lines[i], find)) {
    if (n >= most) return { n, at, more: true };
    n++;
    if (mark?.line === i && mark.from === m.index) at = n;
  }
  return { n, at, more: false };
}
export const answer = (a: Ask): Answer => ("most" in a ? count(a.lines, a.pattern, a.most, a.mark) : seek(a.lines, a.pattern, a.back, a.min, a.max));

/**
 * The text of one of the rows of a line. A wide character that does not fit at
 * the end goes to the next row and leaves an empty cell, which nobody wrote.
 * Empty cells after the last row are left out too, so that $ is the end of the text.
 */
function rowText(rows: IBufferLine[], y: number, cols: number): string {
  const next = rows[y + 1];
  if (!next) return rows[y].translateToString(true);
  const last = rows[y].getCell(cols - 1), gap = last?.getCode() === 0 && last.getWidth() === 1 && next.getCell(0)?.getWidth() === 2;
  return rows[y].translateToString(false, 0, gap ? cols - 1 : cols);
}
/** The row that holds a place, and how much text is in the rows before it. The last row takes what is after it. */
function rowAt(rows: IBufferLine[], cols: number, place: number): [number, number] {
  let y = 0, before = 0;
  for (; y < rows.length - 1; y++) {
    const n = rowText(rows, y, cols).length;
    if (before + n > place) break;
    before += n;
  }
  return [y, before];
}
/** The cell that shows a place in the text, and the one after it. Only the row it is in is read cell by cell. */
function cellAt(rows: IBufferLine[], cols: number, place: number): [number, number] {
  let [y, at] = rowAt(rows, cols, place), cell: [number, number] = [y * cols, y * cols + 1];
  for (let x = 0; x < cols && at <= place; x++) {
    const c = rows[y].getCell(x), w = c?.getWidth();
    if (!c || !w) continue; // the second half of a wide character
    cell = [y * cols + x, y * cols + x + w];
    at += c.getChars().length || 1;
  }
  return cell;
}
/** The place in the text of the first character that begins at a cell or after it. */
function placeAt(rows: IBufferLine[], cols: number, cell: number): number {
  const y = Math.min(Math.floor(cell / cols), rows.length - 1);
  let at = 0;
  for (let i = 0; i < y; i++) at += rowText(rows, i, cols).length;
  for (let x = 0; x < cols && y * cols + x < cell; x++) {
    const c = rows[y].getCell(x);
    if (c?.getWidth()) at += c.getChars().length || 1;
  }
  return at;
}

export interface Found { ok: boolean; /** It took too long and was given up. */ slow: boolean; hits: Hits | null }

export class PatternSearch {
  private worker: Worker | null = null;
  private turn = 0;
  private running = "";
  private before = ""; // the pattern that was searched for last
  private marked = false; // this search has marked what it found
  private give: (() => void) | null = null; // ends the wait for the worker

  /** select marks what was found: column, row and number of cells. */
  constructor(private x: Terminal, private select: (col: number, row: number, cells: number) => void) {}

  /** Ends what is running. */
  stop() {
    this.turn++;
    this.running = "";
    this.give?.();
  }
  private quit() {
    this.worker?.terminate();
    this.worker = null;
  }

  /** null when it took too long, or was stopped. */
  private ask<T extends Answer>(a: Ask, limit: number): Promise<{ v: T } | null> {
    const w = this.worker ??= new Worker(new URL("./find.worker.ts", import.meta.url), { type: "module" });
    return new Promise((done) => {
      const end = (v: { v: T } | null) => { clearTimeout(timer); this.give = null; if (!v) this.quit(); done(v); };
      const timer = setTimeout(end, limit, null);
      this.give = () => end(null);
      w.onmessage = (e: MessageEvent<T>) => end({ v: e.data });
      w.onerror = () => end(null);
      w.postMessage(a);
    });
  }

  /** Marks the next or the previous one. null when another search took its place. */
  async find(pattern: string, back: boolean): Promise<Found | null> {
    const what = `${back} ${pattern}`;
    if (this.running === what) return null; // a key that is held down
    this.stop();
    const turn = this.turn, again = this.before === pattern;
    this.running = what;
    this.before = pattern;
    this.marked = false;
    try {
      // Once more when the terminal got another size meanwhile, as the lines are then in other rows.
      for (let i = 0; i < TRIES; i++) {
        const r = await this.once(turn, pattern, back, again && !this.marked);
        if (turn !== this.turn) return null;
        if (r) return r;
      }
      return { ok: false, slow: true, hits: null };
    } finally {
      if (turn === this.turn) this.running = "";
    }
  }

  /** null when the text has moved in a way that cannot be followed. */
  private async once(turn: number, pattern: string, back: boolean, again: boolean): Promise<Found | null> {
    const x = this.x, b = x.buffer.active, cols = x.cols;
    // Shows how far the text has moved while the worker was looking.
    const at = b.baseY + b.cursorY, pin = x.registerMarker(0);
    const moved = () => (pin ? pin.line - at : 0);
    const valid = () => turn === this.turn && x.buffer.active === b && x.cols === cols && !(pin && pin.line < 0);
    const row = (y: number) => b.getLine(y + moved());
    const first = (y: number) => { while (y > 0 && row(y)?.isWrapped) y--; return y; };
    const rowsOf = (y: number) => { const all: IBufferLine[] = []; for (let l = row(y); l && (!all.length || l.isWrapped); l = row(++y)) all.push(l); return all; };
    const text = (rows: IBufferLine[]) => rows.map((_, i) => rowText(rows, i, cols)).join("");
    /** The text between two lines, a part at a time. */
    function* parts(from: number, to: number) {
      const step = from <= to ? 1 : -1;
      for (let y = from; step * (to - y) >= 0;) {
        const part: { y: number; text: string }[] = [];
        while (part.length < PART && step * (to - y) >= 0) {
          const start = first(y), rows = rowsOf(start);
          if (rows.length) part.push({ y: start, text: text(rows) });
          y = step > 0 ? start + Math.max(1, rows.length) : start - 1;
        }
        yield part;
      }
    }
    const until = Date.now() + WHOLE;
    let hit: { y: number; from: number; start: number; size: number } | null = null, slow = false;
    /** Looks from one line to another. True when there is nothing more to look for. */
    const look = async (from: number, to: number, back: boolean, min = 0, max = Infinity): Promise<boolean> => {
      for (let part of parts(from, to)) while (part.length) {
        const left = until - Date.now();
        const a = left > 0 ? await this.ask<Match | null>({ lines: part.map((l) => l.text), pattern, back, min, max }, Math.min(LIMIT, left)) : null;
        if (!valid()) return true;
        if (!a) return slow = true;
        if (!a.v) break;
        const [i, place, size] = a.v, { y, text: was } = part[i], rows = rowsOf(y);
        if (text(rows) === was) {
          const start = cellAt(rows, cols, place)[0];
          hit = { y, from: place, start, size: cellAt(rows, cols, place + size - 1)[1] - start };
          return true;
        }
        part = part.slice(i + 1); // written over since then
      }
      return false;
    };
    try {
      const old = x.getSelectionPosition(), last = b.length - 1;
      // From the end of the one that is marked, or from its start when more was typed.
      const from = old ? (back || !again ? old.start : old.end) : back ? { x: cols, y: last } : { x: 0, y: 0 };
      const line = first(Math.min(from.y, last)), rows = rowsOf(line), edge = placeAt(rows, cols, (from.y - line) * cols + from.x);
      // First the line it is in, then the rest that way, and then around.
      if (!(back && old && !again && await look(line, line, false, edge)) && !(await look(line, line, back, back ? 0 : edge, back ? edge : Infinity))
        && !((back ? line > 0 : line + rows.length <= last) && await look(back ? line - 1 : line + rows.length, back ? 0 : last, back))) await look(back ? last : 0, line, back);
      if (!valid()) return null;
      if (slow) return { ok: false, slow, hits: null };
      const h = hit as { y: number; from: number; start: number; size: number } | null;
      if (!h) { x.clearSelection(); return { ok: false, slow, hits: null }; }
      this.select(h.start % cols, h.y + Math.floor(h.start / cols) + moved(), h.size);
      this.marked = true;
      // How many there are, and which one is marked.
      const hits: Hits = { n: 0, at: 0, more: false }, end = Date.now() + COUNT;
      for (const part of parts(0, last)) {
        const mark = part.findIndex((l) => l.y === h.y), left = end - Date.now();
        const a = left > 0 ? await this.ask<Hits>({ lines: part.map((l) => l.text), pattern, most: MOST - hits.n, mark: mark < 0 ? null : { line: mark, from: h.from } }, left) : null;
        if (!valid()) return null;
        if (a?.v.at) hits.at = hits.n + a.v.at;
        hits.n += a?.v.n ?? 0;
        if (!a || a.v.more) { hits.more = true; break; }
      }
      return { ok: true, slow, hits };
    } finally { pin?.dispose(); }
  }
  dispose() { this.stop(); this.quit(); }
}

/** Searches and shows the result. The one from before goes away at once, as it does not belong to this pattern. */
export async function findAndShow(search: Pick<PatternSearch, "find">, pattern: string, back: boolean, show: (r: Found) => void) {
  show({ ok: true, slow: false, hits: null });
  const r = await search.find(pattern, back);
  if (r) show(r);
}
