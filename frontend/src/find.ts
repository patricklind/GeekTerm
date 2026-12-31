// Finds a pattern in a terminal. A regular expression can take for ever on an
// unlucky line and cannot be interrupted. It therefore runs in a worker, which
// can be stopped, and gets a part of the text at a time.
import type { IBufferLine, Terminal } from "@xterm/xterm";
import type { Hits } from "./logic";

const PART = 500; // lines at a time
const LIMIT = 1000; // ms for one part
const WHOLE = 5000; // ms for a search that finds nothing
const COUNT = 300, MOST = 1000; // ms, and how many are counted

/** Where something is found in a line: the place in the text, and how long it is. */
export type Match = [number, number];
/** All in each line, but not more than most of them. */
export function findIn(lines: string[], pattern: string, most = MOST): Match[][] {
  const find = new RegExp(pattern, "gi");
  return lines.map((text) => {
    const out: Match[] = [];
    for (const m of text.matchAll(find)) { if (m[0]) out.push([m.index, m[0].length]); if (out.length >= most) break; }
    return out;
  });
}

/** The visible cells of a line that may take several rows: where the text of each begins, its place and its width. */
function* cells(rows: IBufferLine[], cols: number) {
  let at = 0;
  for (let y = 0; y < rows.length; y++) for (let x = 0; x < cols; x++) {
    const c = rows[y].getCell(x), w = c?.getWidth();
    if (!c || !w) continue; // the second half of a wide character
    yield { at, place: y * cols + x, w };
    at += c.getChars().length || 1;
  }
}

export interface Found { ok: boolean; /** It took too long and was given up. */ slow: boolean; hits: Hits | null }

export class PatternSearch {
  private worker: Worker | null = null;
  private turn = 0;
  private running = "";
  private before = ""; // the pattern that was searched for last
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
  private ask(lines: string[], pattern: string, limit: number): Promise<Match[][] | null> {
    const w = this.worker ??= new Worker(new URL("./find.worker.ts", import.meta.url), { type: "module" });
    return new Promise((done) => {
      const end = (v: Match[][] | null) => { clearTimeout(timer); this.give = null; if (!v) this.quit(); done(v); };
      const timer = setTimeout(end, limit, null);
      this.give = () => end(null);
      w.onmessage = (e: MessageEvent<Match[][]>) => end(e.data);
      w.onerror = () => end(null);
      w.postMessage({ lines, pattern });
    });
  }

  /** Marks the next or the previous one. null when another search took its place. */
  async find(pattern: string, back: boolean): Promise<Found | null> {
    const what = `${back} ${pattern}`;
    if (this.running === what) return null; // a key that is held down
    this.stop();
    const turn = this.turn, x = this.x, b = x.buffer.active, cols = x.cols;
    this.running = what;
    // Shows how far the text has moved while the worker was looking.
    const at = b.baseY + b.cursorY, pin = x.registerMarker(0);
    const moved = () => (pin ? pin.line - at : 0);
    const valid = () => turn === this.turn && x.buffer.active === b && x.cols === cols && !(pin && pin.line < 0);
    const row = (y: number) => b.getLine(y + moved());
    const first = (y: number) => { while (y > 0 && row(y)?.isWrapped) y--; return y; };
    const rowsOf = (y: number) => { const all: IBufferLine[] = []; for (let l = row(y); l && (!all.length || l.isWrapped); l = row(++y)) all.push(l); return all; };
    // Without the empty cells after the text, so that $ is the end of it.
    const text = (rows: IBufferLine[]) => rows.map((l, i) => l.translateToString(i === rows.length - 1)).join("");
    const placed = (rows: IBufferLine[], [from, size]: Match) => {
      let start = -1, end = -1;
      for (const c of cells(rows, cols)) { if (c.at <= from) start = c.place; if (c.at >= from + size) break; end = c.place + c.w; }
      return { start, size: end - start };
    };
    /** Reads parts of the text in one direction and gives each line to see, until that says it is enough. */
    const read = async (from: number, to: number, until: number, see: (y: number, rows: IBufferLine[], found: Match[]) => boolean): Promise<"found" | "end" | "slow" | null> => {
      const step = from <= to ? 1 : -1;
      for (let y = from; step * (to - y) >= 0;) {
        const part: { y: number; text: string }[] = [];
        while (part.length < PART && step * (to - y) >= 0) {
          const start = first(y), rows = rowsOf(start);
          if (rows.length) part.push({ y: start, text: text(rows) });
          y = step > 0 ? start + Math.max(1, rows.length) : start - 1;
        }
        const left = until - Date.now(), all = left > 0 ? await this.ask(part.map((l) => l.text), pattern, Math.min(LIMIT, left)) : null;
        if (!valid()) return null;
        if (!all) return "slow";
        for (let i = 0; i < part.length; i++) {
          if (!all[i].length) continue;
          const rows = rowsOf(part[i].y);
          if (text(rows) === part[i].text && see(part[i].y, rows, all[i])) return "found";
        }
      }
      return "end";
    };
    try {
      const old = x.getSelectionPosition(), again = this.before === pattern, last = b.length - 1;
      this.before = pattern;
      // From the end of the one that is marked, or from its start when more was typed.
      const from = old ? (back || !again ? old.start : old.end) : back ? { x: cols, y: last } : { x: 0, y: 0 };
      const line = first(Math.min(from.y, last)), limit = (from.y - line) * cols + from.x;
      let hit: { start: number; size: number; y: number } | null = null;
      const take = (dir: boolean, ok: (place: number) => boolean) => (y: number, rows: IBufferLine[], found: Match[]) => {
        for (const m of dir ? found.toReversed() : found) {
          const p = placed(rows, m);
          if (ok(p.start)) { hit = { ...p, y }; return true; }
        }
        return false;
      };
      const until = Date.now() + WHOLE, all = () => true;
      let how: Awaited<ReturnType<typeof read>> = "end";
      if (back && old && !again) how = await read(line, line, until, take(false, (p) => p >= limit));
      if (how === "end") how = await read(line, line, until, take(back, back ? (p) => p < limit : (p) => p >= limit));
      if (how === "end" && (back ? line > 0 : line < last)) how = back ? await read(line - 1, 0, until, take(true, all)) : await read(line + rowsOf(line).length, last, until, take(false, all));
      if (how === "end") how = back ? await read(last, line, until, take(true, all)) : await read(0, line, until, take(false, all));
      if (!how) return null;
      if (how === "slow") return { ok: false, slow: true, hits: null };
      const h = hit as { start: number; size: number; y: number } | null;
      if (!h) { x.clearSelection(); return { ok: false, slow: false, hits: null }; }
      const start = h.y * cols + h.start;
      this.select(start % cols, Math.floor(start / cols) + moved(), h.size);
      // How many there are, and which one is marked.
      const hits: Hits = { n: 0, at: 0, more: false };
      const counted = await read(0, last, Date.now() + COUNT, (y, rows, found) => {
        for (const m of found) {
          if (hits.n >= MOST) { hits.more = true; return true; }
          hits.n++;
          if (y * cols + (y > h.y ? 0 : y === h.y ? placed(rows, m).start : 0) <= start) hits.at = hits.n;
        }
        return false;
      });
      if (!counted) return turn === this.turn ? { ok: true, slow: false, hits: null } : null;
      return { ok: true, slow: false, hits: counted === "slow" ? { ...hits, more: true } : hits };
    } finally {
      pin?.dispose();
      if (turn === this.turn) this.running = "";
    }
  }
  dispose() { this.stop(); this.quit(); }
}
