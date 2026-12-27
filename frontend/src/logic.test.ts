import { expect, test } from "vitest";
import type { Tree } from "./api";
import { fill, hostOf, variables, bytes, joinPath, keyOf, keyText, layoutSize, literal, mappable, matches, unescape, parentPath, cleanPaste, findRow, flatten, folderPaths, lineCount, measure, panes, parseQuick, readLayout, remove, retryDelay, runsOnPaste, saveLayout, setRatio, showHidden, split, type Layout } from "./logic";

test("split, measure and remove panes", () => {
  let l: Layout = { pane: "1" };
  l = split(l, "1", "2", "row");
  l = split(l, "2", "3", "col");
  expect(panes(l)).toEqual(["1", "2", "3"]);
  const m = measure(l);
  expect(m.rects["3"]).toEqual({ x: 0.5, y: 0.5, w: 0.5, h: 0.5 });
  expect(m.dividers).toHaveLength(2);
  expect(measure(setRatio(l, "b", 0.25)).rects["2"].h).toBeCloseTo(0.25);
  expect(measure(setRatio(l, "", 5)).rects["1"].w).toBeCloseTo(0.9);
  expect(remove(l, "2")).toEqual({ dir: "row", ratio: 0.5, a: { pane: "1" }, b: { pane: "3" } });
  expect(remove({ pane: "1" }, "1")).toBeNull();
});

test("quick connect addresses", () => {
  expect(parseQuick("admin@core1:2222")).toEqual({ user: "admin", host: "core1", port: 2222 });
  expect(parseQuick("me@corp@host")).toEqual({ user: "me@corp", host: "host", port: 0 });
  expect(parseQuick("2001:db8::1")).toEqual({ user: "", host: "2001:db8::1", port: 0 });
  expect(parseQuick("x@[2001:db8::1]:22")).toEqual({ user: "x", host: "2001:db8::1", port: 22 });
  expect(parseQuick("ssh://a@b/")).toEqual({ user: "a", host: "b", port: 0 });
  for (const bad of ["", "a b", "h:99999", "h:0", "user@"]) expect(parseQuick(bad)).toBeNull();
});

test("paste safety", () => {
  expect(cleanPaste("a\x1b[201~b\x03\tc\n")).toBe("a[201~b\tc\n");
  expect(lineCount("a\r\nb\n")).toBe(2);
  expect(runsOnPaste("reload\n")).toBe(true);
  expect(runsOnPaste("reload")).toBe(false);
});

const f = (id: string, parentId: string, sessionCount = 0) => ({ id, parentId, name: id, settings: {}, sessionCount });
test("tree flattening", () => {
  const tree: Tree = { folders: [f("a", "", 1), f("b", "a", 100_000)], rootCount: 2, favorites: [], recent: [] };
  const n = { fav: "F", recent: "R", all: "S" };
  expect(flatten(tree, new Set(), n)).toHaveLength(1);
  const rows = flatten(tree, new Set(["$all", "a"]), n);
  expect(rows.map((r) => (r.kind === "session" ? r.key : r.id))).toEqual(["$all", "a", "b", "a:0", ":0", ":1"]);
  const t0 = performance.now();
  expect(flatten(tree, new Set(["$all", "a", "b"]), n)).toHaveLength(100_006);
  expect(performance.now() - t0).toBeLessThan(200);
  expect(folderPaths(tree.folders)[1].path).toBe("a / b");
});

test("the cursor stays on its session when the list changes", () => {
  const n = { fav: "F", recent: "R", all: "S" }, open = new Set(["$recent", "$all"]);
  const item = (id: string) => ({ id, folderId: "", name: id, host: "", protocol: "ssh", favorite: false });
  const root = ["a", "b", "c"], idOf = (list: string[]) => (r: { list?: string; index?: number }) => (r.list === "" ? list[r.index!] : undefined);
  const before = flatten({ folders: [], rootCount: 3, favorites: [], recent: [] }, open, n);
  const cur = { at: 3, key: ":2", list: "", id: "c" };
  expect(findRow(before, cur, idOf(root) as never)).toBe(3);
  const after = flatten({ folders: [], rootCount: 3, favorites: [], recent: [item("c")] }, open, n);
  expect(findRow(after, cur, idOf(root) as never)).toBe(5);
  const moved = flatten({ folders: [], rootCount: 4, favorites: [], recent: [] }, open, n);
  expect(findRow(moved, cur, idOf(["0", ...root]) as never)).toBe(4);
  expect(findRow(moved.slice(0, 2), cur, () => undefined)).toBe(1);
});

test("hidden characters are shown", () => {
  expect(showHidden("a\u202eb\u200bæ")).toBe("a‹U+202E›b‹U+200B›æ");
});

test("tabs survive a restart, and a damaged layout does no harm", () => {
  let n = 0;
  const uid = () => `n${++n}`;
  const pane = (spec: any) => ({ spec, title: "T", detail: "", plain: false, term: "live object", state: "connected" });
  const layout: Layout = { dir: "row", ratio: 0.3, a: { pane: "p1" }, b: { pane: "p2" } };
  const json = saveLayout({ current: "p3", tabs: [{ id: "p1", layout, focus: "p2" }, { id: "p3", layout: { pane: "p3" }, focus: "p3" }],
    panes: { p1: pane({ sessionId: "a" }), p2: pane({ local: true }), p3: pane({ quick: { host: "h", port: 0, user: "u" } }), gone: pane({ local: true }) } });
  expect(json).not.toContain("live object");
  const s = readLayout(json, uid);
  expect(s.tabs).toEqual([{ id: "n1", layout: { ...layout, a: { pane: "n1" }, b: { pane: "n2" } }, focus: "n2" }, { id: "n3", layout: { pane: "n3" }, focus: "n3" }]);
  expect(s.current).toBe("n3");
  expect(s.panes.n3.spec).toEqual({ quick: { host: "h", port: 0, user: "u" } });
  const p = { p: { spec: { local: true } } };
  for (const bad of ["", "null", "5", "[]", '{"tabs":5}', '{"tabs":[null,{}]}', JSON.stringify({ tabs: [{ layout: { pane: "x" } }, { layout: { pane: "__proto__" } }], panes: p })]) expect(readLayout(bad, uid).tabs).toEqual([]);
  // One pane of two is unknown; the same pane is used twice.
  const half = readLayout(JSON.stringify({ tabs: [{ layout: { dir: "col", ratio: 9, a: { pane: "p" }, b: { pane: "x" } } }, { layout: { pane: "p" } }], panes: p }), uid);
  expect(half.tabs).toHaveLength(1);
  expect("pane" in half.tabs[0].layout).toBe(true);
});

test("attempts to reconnect get further apart", () => {
  expect([0, 1, 5, 6, 99].map((x) => retryDelay(x, 0))).toEqual([1, 2, 30, 60, 60]);
  expect(retryDelay(0, 1)).toBeCloseTo(1.3);
});

test("file sizes and paths on the server", () => {
  expect([0, 999, 1000, 1536, 10 * 1024, 5 * 1024 ** 3].map(bytes)).toEqual(["0 B", "999 B", "1.0 kB", "1.5 kB", "10 kB", "5.0 GB"]);
  expect([joinPath("/", "a"), joinPath("/a/", "b")]).toEqual(["/a", "/a/b"]);
  expect(["/a/b", "/a", "/", "/a/b/", ""].map(parentPath)).toEqual(["/a", "/", "/", "/a", ""]);
});

test("keys are named by their place, and typing is left alone", () => {
  const ev = (code: string, mods = "", graph = false) => ({ code, ctrlKey: mods.includes("c"), altKey: mods.includes("a"), shiftKey: mods.includes("s"), metaKey: mods.includes("m"), isComposing: false, getModifierState: () => graph });
  expect(keyOf(ev("KeyA", "cs"))).toBe("Ctrl+Shift+KeyA");
  expect([keyOf(ev("ShiftLeft", "s")), keyOf(ev("Digit2", "ca", true)), keyOf({ ...ev("KeyA"), isComposing: true }), keyOf(ev(""))]).toEqual(["", "", "", ""]);
  expect(["KeyA", "Shift+KeyA", "Space", "Enter", "Backspace", "Tab", "Shift+Digit1"].some(mappable)).toBe(false);
  expect(["Ctrl+KeyA", "F5", "Shift+F12", "Numpad1", "NumpadEnter", "Alt+Digit1", "PageUp"].every(mappable)).toBe(true);
  expect([keyText("Alt+Meta+KeyA", true), keyText("Alt+Digit1", false), keyText("Shift+F5", false)]).toEqual(["Option+Cmd+A", "Alt+1", "Shift+F5"]);
});

test("texts for mapped keys and marked words", () => {
  expect(unescape(String.raw`show ver\r\e[A\t\\r\q`)).toBe("show ver\r\x1b[A\t\\r\\q");
  for (const s of ["Gi1/0/1 (up)", "a.b*c[1]", "$x^|\\{}+?"]) expect(new RegExp(`^${literal(s)}$`).test(s)).toBe(true);
  expect([matches("SW  lan", "sw1 core.lan"), matches("", "x"), matches("sw2", "sw1")]).toEqual([true, true, false]);
  expect([layoutSize('{"tabs":[{"layout":{"pane":"a"}}],"panes":{"a":{"spec":{"local":true}}}}'), layoutSize("x")]).toEqual([1, 0]);
});

test("variables in saved commands", () => {
  const text = "vlan {{vlan}}\n name {{ navn på vlan }}\n! {{session}} {{host}} {{.Names}} {{vlan}}";
  expect(variables(text)).toEqual(["vlan", "navn på vlan"]);
  expect(fill(text, { vlan: "10\nreload", "navn på vlan": "{{host}} $&", session: "sw1", host: "10.0.0.1" })).toBe("vlan 10 reload\n name {{host}} $&\n! sw1 10.0.0.1 {{.Names}} 10 reload");
  expect(fill("{{constructor}}", {})).toBe("{{constructor}}");
});

test("the host of a terminal", () => {
  for (const [x, want] of [["admin@10.0.0.1:22", "10.0.0.1"], ["sw1.lan", "sw1.lan"], ["a@b@sw1", "sw1"], ["[fe80::1%en0]:22", "fe80::1%en0"], ["2001:db8::1", "2001:db8::1"], ["/dev/cu.usb0", ""], ["COM3", ""], ["Local terminal", ""], ["", ""]])
    expect(hostOf(x)).toBe(want);
});
