// Writes down what a terminal shows, so that another window can show the same.
// The result is text and codes that a terminal of the same size turns into the
// same screen, history and modes.
import type { IBuffer, IBufferCell, IBufferLine, Terminal } from "@xterm/xterm";

const CSI = "\x1b[";

/** Keeps a fixed-width terminal cursor visible after local or remote output. */
export function cursorScrollLeft(left: number, viewport: number, cell: number, column: number): number {
  const x = column * cell;
  if (x < left) return Math.max(0, x - 4 * cell);
  if (x + 2 * cell > left + viewport) return x + 6 * cell - viewport;
  return left;
}

/** What xterm.js does not tell, noted as it goes by. */
export class Modes {
  private on = new Set<number>();
  private region = "";
  constructor(x: Terminal) {
    // Shapes of mouse reports, and a cursor that is hidden.
    const NOTED = [25, 1005, 1006, 1015, 1016];
    const note = (set: boolean) => (p: (number | number[])[]) => {
      for (const n of p) if (typeof n === "number") {
        if (NOTED.includes(n)) { if (set === (n !== 25)) this.on.add(n); else this.on.delete(n); }
        if (n === 47 || n === 1047 || n === 1049) this.region = "";
      }
      return false; // xterm.js does the work
    };
    x.parser.registerCsiHandler({ prefix: "?", final: "h" }, note(true));
    x.parser.registerCsiHandler({ prefix: "?", final: "l" }, note(false));
    x.parser.registerCsiHandler({ final: "r" }, (p) => { this.region = p.join(";"); return false; });
    const reset = () => { this.on.clear(); this.region = ""; return false; };
    x.parser.registerEscHandler({ final: "c" }, reset);
    x.parser.registerCsiHandler({ intermediates: "!", final: "p" }, reset);
    x.onResize(() => { this.region = ""; });
  }
  get scrolling() { return this.region && /[1-9]/.test(this.region) ? `${CSI}${this.region}r` : ""; }
  get codes() { return [...this.on].map((n) => `${CSI}?${n}${n === 25 ? "l" : "h"}`).join(""); }
}

function pen(c: IBufferCell): string {
  const out: (number | string)[] = [0];
  if (c.isBold()) out.push(1);
  if (c.isDim()) out.push(2);
  if (c.isItalic()) out.push(3);
  if (c.isUnderline()) out.push(4);
  if (c.isBlink()) out.push(5);
  if (c.isInverse()) out.push(7);
  if (c.isInvisible()) out.push(8);
  if (c.isStrikethrough()) out.push(9);
  if (c.isOverline()) out.push(53);
  const colour = (n: number, palette: boolean, rgb: boolean, base: number) => {
    if (rgb) out.push(`${base + 8};2;${(n >> 16) & 255};${(n >> 8) & 255};${n & 255}`);
    else if (palette) out.push(n < 8 ? base + n : n < 16 ? base + 52 + n : `${base + 8};5;${n}`);
  };
  colour(c.getFgColor(), c.isFgPalette(), c.isFgRGB(), 30);
  colour(c.getBgColor(), c.isBgPalette(), c.isBgRGB(), 40);
  return `${CSI}${out.join(";")}m`;
}
const PLAIN = `${CSI}0m`;

/** One line. A full one must reach the edge, so that the next goes on from it. */
function row(line: IBufferLine, cols: number, full: boolean, spare: IBufferCell): string {
  let end = cols;
  const blank = (i: number) => { const c = line.getCell(i, spare); return !c || (!c.getChars() && c.getWidth() !== 0 && pen(c) === PLAIN); };
  if (!full) while (end > 0 && blank(end - 1)) end--;
  let out = "", now = PLAIN;
  for (let i = 0; i < end; i++) {
    const c = line.getCell(i, spare);
    if (c && !c.getWidth()) continue; // the second half of a wide one
    const p = c ? pen(c) : PLAIN;
    if (p !== now) { out += p; now = p; }
    out += c?.getChars() || " ";
  }
  if (now !== PLAIN) out += PLAIN;
  // A line that begins while a colour is on is filled with it.
  return end < cols ? `${out}${CSI}K` : out;
}

function* rows(b: IBuffer, cols: number, from: number): Generator<string> {
  const spare = b.getNullCell();
  for (let y = from; y < b.length; y++) {
    const on = !!b.getLine(y + 1)?.isWrapped;
    yield row(b.getLine(y)!, cols, on, spare) + (on || y === b.length - 1 ? "" : "\r\n");
  }
}
function cursor(b: IBuffer, cols: number): string {
  if (b.cursorX < cols) return `${CSI}${b.cursorY + 1};${b.cursorX + 1}H`;
  // It waits after the last character, and only writing that puts it there.
  const line = b.getLine(b.baseY + b.cursorY)!, wide = line.getCell(cols - 1)?.getWidth() === 0, at = cols - (wide ? 2 : 1), c = line.getCell(at)!;
  return `${CSI}${b.cursorY + 1};${at + 1}H${pen(c)}${c.getChars() || " "}${PLAIN}`;
}

/** In parts of at most about this many characters. */
export function* screenOf(x: Terminal, modes: Modes, part = 256 * 1024, most = 40 << 20): Generator<string> {
  const main = x.buffer.normal, alt = x.buffer.active.type === "alternate" ? x.buffer.alternate : null, m = x.modes;
  // A very long history loses its oldest lines, but never in the middle of one.
  let from = 0;
  for (let y = main.length - 1, n = 0; y >= 0; y--) if ((n += main.getLine(y)!.translateToString(true).length + 8) > most / 8) { from = Math.min(y, main.baseY); break; }
  while (from > 0 && main.getLine(from)?.isWrapped) from--;
  let out = "";
  const pieces = function* () {
    yield* rows(main, x.cols, from);
    yield cursor(main, x.cols);
    if (alt) { yield `${CSI}?1049h${CSI}H`; yield* rows(alt, x.cols, 0); }
    if (modes.scrolling) yield modes.scrolling;
    if (alt || modes.scrolling) yield cursor(x.buffer.active, x.cols);
    const mouse = { none: 0, x10: 9, vt200: 1000, drag: 1002, any: 1003 }[m.mouseTrackingMode];
    yield [m.applicationCursorKeysMode && `${CSI}?1h`, m.applicationKeypadMode && "\x1b=", m.bracketedPasteMode && `${CSI}?2004h`, m.insertMode && `${CSI}4h`, m.sendFocusMode && `${CSI}?1004h`,
      m.reverseWraparoundMode && `${CSI}?45h`, mouse && `${CSI}?${mouse}h`, !m.wraparoundMode && `${CSI}?7l`].filter(Boolean).join("") + modes.codes;
  };
  for (const s of pieces()) {
    out += s;
    if (out.length > part) { yield out; out = ""; }
  }
  if (out) yield out;
}

/**
 * Tells when the equipment changes between 80 and 132 columns; 0 follows the
 * window again. It must say first that it wants to, as many programs send the
 * code for 80 columns out of habit.
 */
export function columnsOf(x: Terminal, to: (cols: number) => void) {
  let may = false;
  const change = (cols: number) => (p: (number | number[])[]) => {
    if (p.includes(40)) { may = cols === 132; if (!may) to(0); }
    if (p.includes(3) && may) {
      to(cols);
      // It counts on an empty screen. The history stays.
      const h = (x as unknown as { _core: { _inputHandler: { eraseInDisplay(p: { params: number[] }): void; cursorPosition(p: { params: number[]; length: number }): void } } })._core._inputHandler;
      h.eraseInDisplay({ params: [2] });
      h.cursorPosition({ params: [1, 1], length: 2 });
    }
    return false; // the rest of the code is for xterm.js
  };
  x.parser.registerCsiHandler({ prefix: "?", final: "h" }, change(132));
  x.parser.registerCsiHandler({ prefix: "?", final: "l" }, change(80));
  x.parser.registerEscHandler({ final: "c" }, () => { may = false; to(0); return false; });
}
