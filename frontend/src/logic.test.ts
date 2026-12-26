import { expect, test } from "vitest";
import type { Tree } from "./api";
import { cleanPaste, findRow, flatten, folderPaths, lineCount, measure, panes, parseQuick, remove, runsOnPaste, setRatio, showHidden, split, type Layout } from "./logic";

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
