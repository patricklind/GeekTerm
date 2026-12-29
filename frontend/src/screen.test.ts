import { expect, test } from "vitest";
import { Terminal } from "@xterm/xterm";
import { columnsOf, cursorScrollLeft, Modes, screenOf } from "./screen";

const make = (cols = 20, rows = 6) => { const x = new Terminal({ cols, rows, scrollback: 5000, allowProposedApi: true }); return { x, m: new Modes(x) }; };
type Made = ReturnType<typeof make>;
const put = (a: Made, s: string) => new Promise<void>((r) => a.x.write(s, r));
/** Everything that can be seen, cell by cell. */
const look = ({ x, m }: Made) => {
  const cells = (b: typeof x.buffer.normal) => ({ length: b.length, base: b.baseY, at: [b.cursorX, b.cursorY], lines: Array.from({ length: b.length }, (_, y) => { const l = b.getLine(y)!; return [l.isWrapped, ...Array.from({ length: x.cols }, (_, i) => { const c = l.getCell(i)!; return [c.getChars() || " ", c.getWidth(), c.getFgColorMode(), c.getFgColor(), c.getBgColorMode(), c.getBgColor(), c.isBold(), c.isInverse(), c.isUnderline(), c.isDim(), c.isItalic(), c.isStrikethrough()].join(); })]; }) });
  return { kind: x.buffer.active.type, main: cells(x.buffer.normal), alt: x.buffer.active.type === "alternate" && cells(x.buffer.alternate), modes: x.modes, codes: m.codes, region: m.scrolling };
};
const same = async (s: string, cols?: number, rows?: number) => {
  const a = make(cols, rows), b = make(cols, rows);
  await put(a, s);
  for (const part of screenOf(a.x, a.m, 50)) await put(b, part);
  expect(look(b)).toEqual(look(a));
  return [a, b] as const;
};

test("a fixed-width terminal follows a cursor moved by remote output", () => {
  expect(cursorScrollLeft(0, 320, 8, 50)).toBe(128);
  expect(cursorScrollLeft(128, 320, 8, 5)).toBe(8);
  expect(cursorScrollLeft(128, 320, 8, 20)).toBe(128);
});

test("plain text, history and the cursor", async () => {
  await same("");
  await same("one\r\ntwo\r\n\r\nprompt# ");
  await same(Array.from({ length: 40 }, (_, i) => `line ${i}`).join("\r\n") + "\r\n$ ");
  await same("a\r\nb\r\nc\x1b[2;5Hx\x1b[1;1H");
  await same("gap:\x1b[10Cend");
});
test("long lines go on, and can be made wider again", async () => {
  const [a, b] = await same("x".repeat(47) + "\r\nshort\r\n" + "y".repeat(20) + "\r\n" + "z".repeat(40));
  a.x.resize(60, 6); b.x.resize(60, 6);
  expect(look(b)).toEqual(look(a));
  await same("w".repeat(20)); // the cursor waits after the last one
  const [c, d] = await same("\x1b[31m" + "w".repeat(20));
  await put(c, "\x1b[0mn"); await put(d, "\x1b[0mn");
  expect(look(d)).toEqual(look(c));
});
test("colours and wide characters", async () => {
  await same("\x1b[1;31mred\x1b[0m \x1b[92;44mbright\x1b[0m \x1b[38;5;200;48;2;1;2;3mrgb\x1b[0;7;4;2;3;9mall\x1b[0m\r\nend");
  await same("\x1b[44m\x1b[2J\x1b[Hblue\x1b[0m\r\n" + "\x1b[41mlong one that goes over the edge\x1b[0m\r\n\r\n\r\n\r\n\r\nafter");
  await same("日本語 テスト\r\n" + "あ".repeat(10) + "\r\ne\u0301 👍 ok");
  await same("\x1b[45m" + Array.from({ length: 12 }, (_, i) => `p${i}`).join("\r\n") + "\x1b[0m");
});
test("a program on the whole screen", async () => {
  const [a, b] = await same("$ vim\r\n\x1b[?1049h\x1b[?1h\x1b=\x1b[?2004h\x1b[?1002h\x1b[?1006h\x1b[?25l\x1b[2J\x1b[Hfile\r\n~\r\n~\x1b[6;1H\x1b[7mstatus\x1b[0m\x1b[2;3H");
  await put(a, "\x1b[?1049l"); await put(b, "\x1b[?1049l");
  expect(look(b)).toEqual(look(a));
});
test("a part of the screen that scrolls", async () => {
  const [a, b] = await same("1\r\n2\r\n3\r\n4\r\n5\r\n6\x1b[2;4r\x1b[4;1H");
  await put(a, "\r\nnew\r\nmore"); await put(b, "\r\nnew\r\nmore");
  expect(look(b)).toEqual(look(a));
});
test("a very long history loses its oldest lines", async () => {
  const a = make(), b = make();
  await put(a, Array.from({ length: 3000 }, (_, i) => `line number ${i}`).join("\r\n"));
  for (const part of screenOf(a.x, a.m, 1000, 80_000)) await put(b, part);
  expect(b.x.buffer.normal.length).toBeLessThan(1000);
  expect(b.x.buffer.normal.getLine(b.x.buffer.normal.length - 1)!.translateToString(true)).toBe("line number 2999");
});

test("80 and 132 columns, for equipment that asks to", async () => {
  const a = make(100, 6), said: number[] = [];
  columnsOf(a.x, (n) => { said.push(n); if (n) a.x.resize(n, 6); });
  await put(a, "old\r\n\x1b[?3h\x1b[?3;4l"); // out of habit, as `reset` does
  expect(said).toEqual([]);
  expect(a.x.cols).toBe(100);
  await put(a, "\x1b[3;3H\x1b[?40h\x1b[?1;3hnew" + "x".repeat(120));
  expect(a.x.cols).toBe(132);
  const top = () => a.x.buffer.active.getLine(a.x.buffer.active.baseY)!.translateToString(true);
  expect(top()).toBe("new" + "x".repeat(120));
  await put(a, "\x1b[?3;1l80");
  expect([a.x.cols, top(), a.x.modes.applicationCursorKeysMode]).toEqual([80, "80", false]);
  await put(a, "\x1b[?40l\x1b[?3h");
  expect(said).toEqual([132, 80, 0]);
  await put(a, "\x1b[?40h\x1b[?3h\x1bc\x1b[?3h");
  expect(said).toEqual([132, 80, 0, 132, 0]);
});
