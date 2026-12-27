// Copies the selected terminal text with its colours, for documents and mail.
import type { IBufferCell, ITheme, Terminal } from "@xterm/xterm";

const NAMES = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"] as const;
const BRIGHT = ["brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"] as const;
const hex = (n: number) => `#${(n & 0xffffff).toString(16).padStart(6, "0")}`;

/** The colour for a number in the 256-colour palette. */
export function palette(n: number, theme: ITheme): string {
  if (n < 8) return theme[NAMES[n]]!;
  if (n < 16) return theme[BRIGHT[n - 8]]!;
  if (n > 231) return hex((8 + (n - 232) * 10) * 0x010101);
  const step = (x: number) => (x ? 55 + x * 40 : 0), i = n - 16;
  return hex((step(Math.floor(i / 36)) << 16) | (step(Math.floor(i / 6) % 6) << 8) | step(i % 6));
}
const safe = (s: string) => s.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`);

function style(c: IBufferCell, theme: ITheme): string {
  let fg = c.isFgRGB() ? hex(c.getFgColor()) : c.isFgPalette() ? palette(c.getFgColor(), theme) : theme.foreground!;
  let bg = c.isBgRGB() ? hex(c.getBgColor()) : c.isBgPalette() ? palette(c.getBgColor(), theme) : theme.background!;
  if (c.isInverse()) [fg, bg] = [bg, fg];
  if (c.isInvisible()) fg = bg;
  const line = [c.isUnderline() && "underline", c.isStrikethrough() && "line-through"].filter(Boolean).join(" ");
  return [fg !== theme.foreground && `color:${fg}`, bg !== theme.background && `background-color:${bg}`, c.isBold() && "font-weight:bold", c.isItalic() && "font-style:italic", c.isDim() && "opacity:.6", line && `text-decoration:${line}`].filter(Boolean).join(";");
}

/** The selection as text and HTML, or null when it is not one running text. */
export function coloured(x: Terminal, theme: ITheme): { text: string; html: string } | null {
  const p = x.getSelectionPosition(), b = x.buffer.active;
  if (!p) return null;
  let html = "", text = "";
  for (let y = p.start.y; y <= p.end.y; y++) {
    const line = b.getLine(y);
    if (!line) return null;
    const from = y === p.start.y ? p.start.x : 0;
    let to = y === p.end.y ? p.end.x : line.length;
    // Only cells that were never written are left out. One such is at the end
    // of a line that goes on because a wide character did not fit.
    to = Math.min(to, from + line.translateToString(true, from, to).length + wide(line, from, to));
    if (y > p.start.y && !line.isWrapped) { html += "\n"; text += "\n"; }
    let run = "", now = "";
    const flush = () => { if (run) html += now ? `<span style="${now}">${safe(run)}</span>` : safe(run); run = ""; };
    for (let i = from; i < to; i++) {
      const c = line.getCell(i);
      if (!c || !c.getWidth()) continue;
      const s = style(c, theme), ch = c.getChars() || " ";
      if (s !== now) { flush(); now = s; }
      run += ch;
      text += ch;
    }
    flush();
  }
  // A block selection has another shape than the lines above.
  const same = (s: string) => s.replace(/\r/g, "").replace(/\u00a0/g, " ").replace(/[ \t]+$/gm, "");
  if (same(text) !== same(x.getSelection())) return null;
  return { text: x.getSelection(), html: `<pre style="font-family:monospace;color:${theme.foreground};background-color:${theme.background}">${html}</pre>` };
}
/** Columns that a line's text does not count: the second half of wide characters. */
function wide(line: { getCell(i: number): IBufferCell | undefined }, from: number, to: number) {
  let n = 0;
  for (let i = from; i < to; i++) { const c = line.getCell(i); if (c && !c.getWidth()) n++; }
  return n;
}
