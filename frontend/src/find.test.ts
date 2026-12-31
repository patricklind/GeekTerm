import { afterEach, expect, test, vi } from "vitest";
import { answer, count, findAndShow, PatternSearch, seek, type Ask, type Found } from "./find";
import { countHits } from "./logic";

// A real terminal that is not drawn, and a worker that answers when it is told to.
vi.stubGlobal("window", globalThis);
vi.stubGlobal("self", globalThis);
vi.stubGlobal("document", { createElement: () => ({ style: {}, getContext: () => null }), documentElement: { style: {} }, addEventListener() {} });
const { Terminal } = await import("@xterm/xterm");
let stuck = false, ended = 0, asked = 0;
vi.stubGlobal("Worker", class {
  onmessage: ((e: unknown) => void) | null = null;
  private over = false;
  postMessage(m: Ask) { asked++; if (!stuck) queueMicrotask(() => { if (!this.over) this.onmessage?.({ data: answer(m) }); }); }
  terminate() { this.over = true; ended++; }
});
afterEach(() => { stuck = false; ended = asked = 0; vi.useRealTimers(); });

const screen = async (text: string, cols = 20) => {
  const x = new Terminal({ cols, rows: 5, scrollback: 5000, allowProposedApi: true });
  const write = (s: string) => new Promise<void>((done) => x.write(s, done));
  await write(text.replaceAll("\n", "\r\n"));
  // Selecting needs a terminal that is drawn, so it is kept here instead.
  let mark: { from: number; to: number } | null = null;
  const spot = (n: number) => ({ x: n % cols, y: Math.floor(n / cols) });
  Object.assign(x, {
    select: (c: number, r: number, n: number) => { mark = { from: r * cols + c, to: r * cols + c + n }; },
    clearSelection: () => { mark = null; }, hasSelection: () => !!mark,
    getSelectionPosition: () => mark ? { start: spot(mark.from), end: spot(mark.to) } : undefined,
    getSelection: () => { let out = ""; for (let i = mark?.from ?? 0; i < (mark?.to ?? 0); i++) { const c = x.buffer.active.getLine(spot(i).y)!.getCell(spot(i).x)!; if (c.getWidth()) out += c.getChars() || " "; } return out; },
  });
  return { x, write, search: new PatternSearch(x, (c, r, n) => x.select(c, r, n)) };
};

test("goes through what a pattern finds in both directions, and around", async () => {
  const { x, search } = await screen("port1 up\nport22 down\nport3 up");
  const step = async (back: boolean, pattern = "port\\d+") => { const r = await search.find(pattern, back); return [x.getSelection(), r?.hits?.at, r?.hits?.n]; };
  expect(await step(true)).toEqual(["port3", 3, 3]);
  expect(await step(true)).toEqual(["port22", 2, 3]);
  expect(await step(true)).toEqual(["port1", 1, 3]);
  expect(await step(true)).toEqual(["port3", 3, 3]);
  expect(await step(false)).toEqual(["port1", 1, 3]);
  expect(await step(false)).toEqual(["port22", 2, 3]);
  // More is typed: what is marked grows.
  expect(await step(true, "port\\d+ d")).toEqual(["port22 d", 1, 1]);
  expect(await search.find("nothing", true)).toEqual({ ok: false, slow: false, hits: null });
  expect(x.hasSelection()).toBe(false);
});

test("several on one line, a line over several rows, and wide characters", async () => {
  const { x, search } = await screen(`a1 a2 a3\n${"x".repeat(18)}b12345\n日本 c7 日`);
  const all = async (pattern: string, n: number) => { const out: string[] = []; for (let i = 0; i < n; i++) { await search.find(pattern, false); out.push(x.getSelection()); } return out; };
  expect(await all("a\\d", 4)).toEqual(["a1", "a2", "a3", "a1"]);
  expect(await all("b\\d+", 1)).toEqual(["b12345"]);
  expect(await all("c\\d", 1)).toEqual(["c7"]);
  expect(await all("本", 1)).toEqual(["本"]);
});

test("finds the right place when there is much, and while output comes", async () => {
  const { x, write, search } = await screen(Array.from({ length: 4000 }, (_, i) => `line ${i}`).join("\n"));
  const r = search.find("line 17$", false);
  await write("\r\nmore");
  expect((await r)?.ok).toBe(true);
  expect(x.getSelection()).toBe("line 17");
  expect((await search.find("line \\d+", true))?.hits).toMatchObject({ n: 1000, more: true });
});

test("a pattern that takes too long is stopped and the window goes on", async () => {
  const { search } = await screen("a".repeat(60));
  stuck = true;
  vi.useFakeTimers();
  const r = search.find("(a+)+$x", true);
  await vi.advanceTimersByTimeAsync(1000);
  expect(await r).toEqual({ ok: false, slow: true, hits: null });
  expect(ended).toBe(1);
});

test("a new search takes the place of the one that runs, and a held key does not", async () => {
  const { x, search } = await screen("one two");
  stuck = true;
  const slow = search.find("(o+)+$x", true);
  expect(await search.find("(o+)+$x", true)).toBeNull();
  expect([asked, ended]).toEqual([1, 0]);
  stuck = false;
  const quick = search.find("tw.", true);
  expect(await slow).toBeNull();
  expect((await quick)?.ok).toBe(true);
  expect(x.getSelection()).toBe("two");
  expect(ended).toBe(1);
});

test("nothing is counted without end", () => {
  expect(count(["b", "aaaa", ""], "a*", 2, { line: 1, from: 0 })).toEqual({ n: 1, at: 1, more: false });
  expect(count(["aaaa"], "a", 2, null)).toEqual({ n: 2, at: 0, more: true });
  expect(count(["aa"], "a", 2, null)).toEqual({ n: 2, at: 0, more: false });
  expect(seek(["", "b"], "a*", true)).toBeNull();
  expect(countHits([{ row: 0, text: "aaaa" }], 10, /a/g, undefined, 2).more).toBe(true);
});

test("a long line with many hits is not read cell by cell for each of them", async () => {
  const { x, search } = await screen(("hit" + "x".repeat(17)).repeat(1500), 100);
  const b = x.buffer.active, get = b.getLine.bind(b);
  let cells = 0;
  Object.assign(b, { getLine: (y: number) => {
    const l = get(y);
    if (l) { const cell = l.getCell.bind(l); Object.assign(l, { getCell: (n: number) => { cells++; return cell(n); } }); }
    return l;
  } });
  // The line has 30000 cells. Going through it once would be fine, but not once for each hit.
  for (const back of [true, true, false]) { cells = 0; expect((await search.find("hit", back))?.ok).toBe(true); expect(cells).toBeLessThan(60000); }
});

test("more hits on one line than are counted are all reached, and it says that there are more", async () => {
  const { x, search } = await screen("ab".repeat(1500));
  const place = () => { const p = x.getSelectionPosition()!.start; return p.y * 20 + p.x; };
  expect((await search.find("ab", true))?.hits).toEqual({ n: 1000, at: 0, more: true });
  expect(place()).toBe(2998);
  await search.find("ab", true);
  expect(place()).toBe(2996);
  expect((await search.find("ab", false))?.hits).toMatchObject({ n: 1000, more: true });
  expect(place()).toBe(2998);
  expect((await search.find("ab", false))?.hits).toEqual({ n: 1000, at: 1, more: true });
  expect(place()).toBe(0);
});

test("searches again when the terminal gets another size meanwhile", async () => {
  const { x, search } = await screen("one two\nthree");
  const r = search.find("t\\w+", false);
  x.resize(30, 5);
  expect(await r).toEqual({ ok: true, slow: false, hits: { n: 2, at: 1, more: false } });
});

test("a wide character that did not fit at the end of a row leaves no space in the text", async () => {
  for (const [out, cols, pattern, marked, start, end] of [
    ["abcde日本 x", 6, "e日", "e 日", 4, 8], // the empty cell is between them on the screen
    ["abcd日本 x", 7, "日本", "日 本", 4, 9],
    ["ab日本cd", 5, "日本", "日 本", 2, 7],
    ["abcde日本 x", 6, "本 x", "本 x", 8, 12],
  ] as const) for (const back of [true, false]) {
    const { x, search } = await screen(out, cols);
    const r = await search.find(pattern, back), p = x.getSelectionPosition();
    expect(r, out).toEqual({ ok: true, slow: false, hits: { n: 1, at: 1, more: false } });
    expect([x.getSelection(), p && p.start.y * cols + p.start.x, p && p.end.y * cols + p.end.x], out).toEqual([marked, start, end]);
  }
  // On from one that is marked after the empty cell, and a space that was written stays.
  const { x, search } = await screen("abcde日1日2", 6);
  const at = async (back: boolean) => { await search.find("日\\d", back); return x.getSelection(); };
  expect([await at(false), await at(false), await at(true), await at(true)]).toEqual(["日1", "日2", "日1", "日2"]);
  expect((await (await screen("abcde 日", 6)).search.find("e 日", false))?.ok).toBe(true);
});

test("goes on to the next one when only the width changes meanwhile", async () => {
  const { x, search } = await screen("p1\np2\np3\np4", 80);
  const step = async (back: boolean, cols: number) => { const r = search.find("p\\d", back); x.resize(cols, 5); return [(await r)?.hits?.at, x.getSelectionPosition()?.start.y]; };
  expect(await step(false, 80)).toEqual([1, 0]);
  expect(await step(false, 90)).toEqual([2, 1]);
  expect(await step(false, 80)).toEqual([3, 2]);
  expect(await step(true, 90)).toEqual([2, 1]);
  // After it is marked, while they are counted, it stays there.
  const select = x.select.bind(x);
  Object.assign(x, { select: (c: number, r: number, n: number) => { select(c, r, n); if (x.cols === 90) x.resize(80, 5); } });
  expect((await search.find("p\\d", false))?.hits?.at).toBe(3);
});

test("the result from before is gone while a new search runs", async () => {
  const shown: Found[] = [], show = (r: Found) => { shown.push(r); };
  let done = (_: Found | null) => {};
  const search = { find: () => new Promise<Found | null>((d) => { done = d; }) };
  const nothing = { ok: true, slow: false, hits: null }, found = { ok: true, slow: false, hits: { n: 1, at: 1, more: false } };
  const run = findAndShow(search, "a", true, show);
  expect(shown).toEqual([nothing]);
  done(found);
  await run;
  expect(shown).toEqual([nothing, found]);
  const other = findAndShow(search, "a", true, show);
  done(null); // another took its place and shows its own
  await other;
  expect(shown).toEqual([nothing, found, nothing]);
});
