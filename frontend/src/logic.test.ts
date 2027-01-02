import { expect, test } from "vitest";
import type { Tree } from "./api";
import type { Question } from "./term";
import { putAsk, around, arrange, beside, divisions, grow, place, roomy, shift, spotAt, swap, best, moveTo, pace, pingTime, statusOf, worst, fill, hostOf, variables, bytes, joinPath, keyOf, keyText, layoutSize, literal, mappable, matches, risks, unescape, parentPath, cleanPaste, findRow, flatten, folderPaths, lineCount, measure, panes, holdsPassword, parseQuick, readLayout, remove, retryDelay, runsOnPaste, saveLayout, setRatio, showHidden, split, treePositions, credentialUsernameHint, countAll, countHits, splitAddress, foldersFor, quickHits, readForward, splitTarget, tooOld, writeForward, type Layout } from "./logic";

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

const both = (a: Layout, b: Layout, dir: "row" | "col" = "row"): Layout => ({ dir, ratio: 0.5, a, b });
const one = (pane: string): Layout => ({ pane });

test("a terminal is put beside another or beside all", () => {
  const l = both(one("1"), one("2"));
  expect(panes(place(l, one("3"), { at: "2", side: "left" }))).toEqual(["1", "3", "2"]);
  expect(measure(place(l, one("3"), { at: "1", side: "bottom" })).rects["3"]).toEqual({ x: 0, y: 0.5, w: 0.5, h: 0.5 });
  // Beside all of them it gets a third, as the others.
  const m = measure(place(l, one("3"), { at: "", side: "right" })).rects;
  for (const id of ["1", "2", "3"]) expect(m[id].w).toBeCloseTo(1 / 3);
  expect(measure(place(l, both(one("3"), one("4")), { at: "", side: "left" })).rects["3"].w).toBeCloseTo(0.25);
  expect(measure(place(l, one("3"), { at: "", side: "top" })).rects["3"]).toEqual({ x: 0, y: 0, w: 1, h: 0.5 });
  expect(panes(swap(l, "1", "2"))).toEqual(["2", "1"]);
  expect(around([m["1"], m["2"]]).w).toBeCloseTo(2 / 3);
});

test("terminals are arranged with equal room", () => {
  for (let n = 1; n <= 9; n++) {
    const ids = Array.from({ length: n }, (_, i) => `${i}`), l = arrange(ids, "grid"), r = Object.values(measure(l).rects);
    expect(panes(l)).toEqual(ids);
    expect(r.reduce((sum, x) => sum + x.w * x.h, 0)).toBeCloseTo(1);
    expect(new Set(r.map((x) => x.h.toFixed(6))).size).toBe(1);
  }
  const long = arrange(Array.from({ length: 40 }, (_, i) => `${i}`), "row");
  expect(Object.values(measure(long).rects).every((r) => Math.abs(r.w - 1 / 40) < 1e-9)).toBe(true);
  expect(measure(arrange(["1", "2", "3"], "row")).rects["2"].w).toBeCloseTo(1 / 3);
  expect(measure(arrange(["1", "2", "3"], "col")).rects["3"].h).toBeCloseTo(1 / 3);
});

test("a terminal is moved and sized with the keyboard", () => {
  const l = both(one("1"), both(one("2"), one("3"), "col")), r = measure(l).rects;
  expect([beside(r, "1", "right"), beside(r, "3", "left"), beside(r, "3", "top"), beside(r, "1", "left")]).toEqual(["2", "1", "2", ""]);
  expect(panes(shift(l, "3", "left"))).toEqual(["3", "2", "1"]);
  // At the edge it takes the whole side, and then it can go no further.
  const down = shift(l, "1", "bottom");
  expect(measure(down).rects["1"]).toEqual({ x: 0, y: expect.closeTo(2 / 3), w: 1, h: expect.closeTo(1 / 3) });
  expect(shift(down, "1", "bottom")).toBe(down);
  expect(shift(one("1"), "1", "left")).toEqual(one("1"));
  expect(measure(grow(l, "3", "col", 0.05)).rects["3"].h).toBeCloseTo(0.55);
  expect(measure(grow(l, "3", "row", 0.05)).rects["3"].w).toBeCloseTo(0.55);
  expect(grow(l, "1", "col", 0.05)).toEqual(l);
});

test("where the pointer lets go", () => {
  const l = both(one("1"), one("2")), r = measure(l).rects, at = (x: number, y: number) => spotAt(r, x, y, 1000, 600);
  expect(at(5, 300)).toEqual({ at: "", side: "left" });
  expect(at(60, 300)).toEqual({ at: "1", side: "left" });
  expect(at(250, 300)).toEqual({ at: "1", side: "middle" });
  expect(at(520, 300)).toEqual({ at: "2", side: "left" });
  expect(at(750, 560)).toEqual({ at: "2", side: "bottom" });
  expect(at(750, 596)).toEqual({ at: "", side: "bottom" });
  expect(at(-1, 5)).toBeNull();
  // One terminal has no other edge than its own.
  expect(spotAt({ 1: { x: 0, y: 0, w: 1, h: 1 } }, 5, 300, 1000, 600)).toEqual({ at: "1", side: "left" });
  const half = measure(place(l, one("3"), { at: "1", side: "left" })).rects;
  expect([roomy(r, half, 1000, 600), roomy(r, half, 900, 600), roomy(half, half, 300, 100)]).toEqual([true, false, true]);
});

test("quick connect addresses", () => {
  expect(parseQuick("admin@core1:2222")).toEqual({ user: "admin", host: "core1", port: 2222 });
  expect(parseQuick("me@corp@host")).toEqual({ user: "me@corp", host: "host", port: 0 });
  expect(parseQuick("2001:db8::1")).toEqual({ user: "", host: "2001:db8::1", port: 0 });
  expect(parseQuick("x@[2001:db8::1]:22")).toEqual({ user: "x", host: "2001:db8::1", port: 22 });
  expect(parseQuick("ssh://a@b/")).toEqual({ user: "a", host: "b", port: 0 });
  for (const bad of ["", "a b", "h:99999", "h:0", "user@", "ssh -v h", "ssh a@b reload", "ssh h -p 0", "me too@h", "host/path", "a:secret@h", "a:secret@b@h", "ssh a:secret@h", "ssh://a:secret@h:22", "a%3Asecret@h", "ssh://a%3asecret@h", "[not an IPv6 address]", "[::1]extra"]) expect(parseQuick(bad)).toBeNull();
  expect(parseQuick("ssh -l a:b h")).toEqual({ user: "a:b", host: "h", port: 0 });
  for (const s of ["a:secret@h", " ssh://a:secret@h:22", "ssh a:secret@h"]) expect(holdsPassword(s)).toBe(true);
  for (const s of ["", "a@h:22", "ssh://a@h:22", "2001:db8::1", "x@[2001:db8::1]:22", "ssh -p 22 a@h"]) expect(holdsPassword(s)).toBe(false);
  expect(parseQuick("ssh a@b:2022")).toEqual({ user: "a", host: "b", port: 2022 });
  expect(parseQuick("ssh -p 2022 a@b")).toEqual({ user: "a", host: "b", port: 2022 });
  expect(parseQuick(" ssh  -l root b -p 22 ")).toEqual({ user: "root", host: "b", port: 22 });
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

test("virtualized session tree positions count the full logical sibling groups", () => {
  const item = (id: string) => ({ id, folderId: "", name: id, host: "", protocol: "ssh", favorite: false });
  const tree: Tree = {
    folders: [f("a", "", 2), f("b", "a", 0), f("c", "a", 0)],
    rootCount: 600, favorites: [item("fav1"), item("fav2")], recent: [],
  };
  const rows = flatten(tree, new Set(["$fav", "$all", "a"]), { fav: "Favorites", recent: "Recent", all: "Sessions" });
  const positions = treePositions(rows);
  const at = (predicate: (r: (typeof rows)[number]) => boolean) => rows.findIndex(predicate);
  const favorite = at((r) => r.kind === "session" && r.list === "$fav" && r.index === 1);
  const rootFolder = at((r) => r.kind === "folder" && r.id === "a");
  const childFolder = at((r) => r.kind === "folder" && r.id === "c");
  const folderSession = at((r) => r.kind === "session" && r.list === "a" && r.index === 0);
  const lastRootSession = at((r) => r.kind === "session" && r.list === "" && r.index === 599);
  expect(positions[favorite]).toEqual({ level: 2, posinset: 2, setsize: 2 });
  expect(positions[rootFolder]).toEqual({ level: 2, posinset: 1, setsize: 601 });
  expect(positions[childFolder]).toEqual({ level: 3, posinset: 2, setsize: 4 });
  expect(positions[folderSession]).toEqual({ level: 3, posinset: 3, setsize: 4 });
  expect(positions[lastRootSession]).toEqual({ level: 2, posinset: 601, setsize: 601 });
});

test("credential profile user-name hints show the effective source", () => {
  expect(credentialUsernameHint({ name: "Router", username: "netadmin", usernameRef: "" })).toEqual({ kind: "value", value: "netadmin" });
  expect(credentialUsernameHint({ name: "Router", username: "", usernameRef: "vault://ops/user#name" })).toEqual({ kind: "profile", name: "Router" });
  expect(credentialUsernameHint({ name: "Router", username: "", usernameRef: "" })).toBeUndefined();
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

test("one word for how a terminal is doing", () => {
  expect(statusOf({ state: "connected", again: false }, true)).toBe("wait");
  expect(statusOf({ state: "closed", again: true }, false)).toBe("again");
  expect(statusOf({ state: "connecting", again: true }, false)).toBe("connecting");
  expect(statusOf({ state: "closed", again: false }, false)).toBe("closed");
  expect(worst(["connected", "closed", "again"])).toBe("again");
  expect(worst(["connected", "wait"])).toBe("wait");
  expect(best(["closed", "connected", "connecting"])).toBe("connected");
  expect(worst([])).toBe("closed");
});

test("tabs can be moved", () => {
  const l = ["a", "b", "c"];
  expect(moveTo(l, 0, 2)).toEqual(["b", "c", "a"]);
  expect(moveTo(l, 2, 0)).toEqual(["c", "a", "b"]);
  expect(moveTo(l, 0, -1)).toEqual(l);
  expect(moveTo(l, 2, 9)).toEqual(l);
  expect(moveTo(l, -1, 0)).toBe(l);
});

test("the time of a ping", () => {
  expect(pingTime("64 bytes from 10.0.0.1: icmp_seq=0 ttl=64 time=12.345 ms")).toBe("12.345");
  expect(pingTime("Svar fra 10.0.0.1: byte=32 tid<1ms TTL=128")).toBe("<1");
  expect(pingTime("Reply from 10.0.0.1: bytes=32 time=4ms TTL=57")).toBe("4");
  expect(pingTime("Request timeout for icmp_seq 3")).toBe("");
  expect(pingTime("round-trip min/avg/max/stddev = 1.1/2.2/3.3/0.4 ms")).toBe("");
});

test("how long a transfer has left", () => {
  const seen = [{ at: 0, done: 0 }, { at: 2000, done: 200 }, { at: 5000, done: 500 }];
  expect(pace(seen, 1000, 5000)).toEqual({ left: 5, still: 0 });
  expect(pace(seen, 1000, 17_000)).toEqual({ left: -1, still: 12 });
  expect(pace(seen.slice(0, 2), 1000, 2000).left).toBe(-1); // too early to tell
  expect(pace(seen, 0, 5000).left).toBe(-1); // nobody knows how large it is
  expect(pace([], 10, 0)).toEqual({ left: -1, still: 0 });
});

test("finds what ought not to be in a public report", () => {
  for (const s of ["ssh to 10.0.0.1 stops", "at 192.168.1.254:22.", "ping 172.31.1.5"]) expect(risks(s)).toEqual(["address"]);
  for (const s of ["password: hunter2", "enable secret 5 $1$abcd", "snmp-server community pub1ic RO", "-----BEGIN " + "OPENSSH PRIVATE KEY-----", "Token=abc"]) expect(risks(s)).toEqual(["secret"]);
  for (const s of ["", "GeekTerm 0.4.1 on 127.0.1.1", "1.2.3.4.5", "999.1.1.1", "it asks for a password twice", "the key does not work", "the password dialog closes"]) expect(risks(s)).toEqual([]);
});

test("how a network can be divided", () => {
  const d = divisions(24, 32);
  expect(d.map((x) => x.bits)).toEqual([25, 26, 27, 28, 29, 30, 31, 32]);
  expect(d[1]).toEqual({ bits: 26, parts: 4n, hosts: 62n });
  expect(d.slice(-2).map((x) => x.hosts)).toEqual([2n, 1n]);
  expect(divisions(0, 32).at(-1)!.parts).toBe(4294967296n);
  expect(divisions(32, 32)).toEqual([]);
  expect(divisions(48, 128).at(-1)).toEqual({ bits: 64, parts: 65536n, hosts: 2n ** 64n });
  expect(divisions(64, 128)).toHaveLength(64);
});

test("an address with more than the host is taken apart", () => {
  expect(splitAddress("admin@sw1:2222")).toEqual({ user: "admin", host: "sw1", port: 2222 });
  expect(splitAddress(" ssh -p 2022 a@b ")).toEqual({ user: "a", host: "b", port: 2022 });
  expect(splitAddress("ssh sw1")).toEqual({ user: "", host: "sw1", port: 0 });
  for (const plain of ["", "sw1", "10.0.0.1", "2001:db8::1", "user@", "h:99999", "ssh", "admin:secret@sw1", "ssh admin:secret@sw1", "ssh -l a:b sw1", "ssh -l a%3Ab sw1"]) expect(splitAddress(plain)).toBeNull();
  expect(splitAddress("admin@blåbær.example:22")).toEqual({ user: "admin", host: "blåbær.example", port: 22 });
});

test("a folder counts the sessions below it", () => {
  const f = (id: string, parentId: string, sessionCount: number) => ({ id, parentId, name: id, settings: {}, sessionCount });
  expect([...countAll([f("a", "", 0), f("b", "a", 2), f("c", "b", 3), f("d", "", 1)])]).toEqual([["a", 5], ["b", 5], ["c", 3], ["d", 1]]);
  expect(countAll([f("a", "b", 1), f("b", "a", 1)]).size).toBe(2); // a loop ends
});

test("hits are counted, and the marked one is found", () => {
  const lines = [{ row: 0, text: "up up" }, { row: 1, text: "0123456789up" }, { row: 3, text: "UP" }];
  expect(countHits(lines, 10, /up/gi)).toEqual({ n: 4, at: 0, more: false });
  expect(countHits(lines, 10, /up/gi, { x: 3, y: 0 }).at).toBe(2);
  expect(countHits(lines, 10, /up/gi, { x: 0, y: 2 }).at).toBe(3); // on the second row of a long line
  expect(countHits(lines, 10, /up/gi, undefined, 2)).toEqual({ n: 2, at: 0, more: true });
  expect(countHits(lines, 10, /x*/g).n).toBe(0);
  expect(countHits(lines, 10, /up/gi, undefined, 9, 0).more).toBe(true);
  expect(countHits(lines, 10, /up/gi, undefined, 9, Infinity, 10)).toEqual({ n: 3, at: 0, more: true }); // one line is too long
});

test("a question that comes again after a move is not shown twice", () => {
  const q = { kind: "auth" } as Question, one = putAsk([], { pane: "a", id: 7, q });
  expect(putAsk(one, { pane: "a", id: 7, q })).toBe(one);
  expect(putAsk(one, { pane: "a", id: 8, q })).toHaveLength(2);
  expect(putAsk(one, { pane: "b", id: 7, q })).toHaveLength(2);
});
test("a port forward in fields is stored as it was", () => {
  for (const s of ["L 8080:intranet:80", "R 2222:localhost:22", "D 1080", "L 8443:[2001:db8::1]:443", "L :localhost:"]) expect(writeForward(readForward(s)!)).toBe(s);
  expect(readForward("L 8443:[2001:db8::1]:443")).toEqual({ kind: "L", port: "8443", host: "2001:db8::1", to: "443" });
  // These say more than the fields do, or are not right, and are left as they are written.
  for (const s of ["L 0.0.0.0:8080:intranet:80", "D 0.0.0.0:1080", "l 8080:intranet:80", "L  8080:intranet:80", "L 80:[sw1]:80", "L 8080", "X 1", "", "L 80:a b:80"]) expect(readForward(s)).toBeNull();
});
test("a session with just the name that was typed comes first", () => {
  const of = (...names: string[]) => names.map((name) => ({ name }));
  expect(quickHits(of("core-sw10", "core-sw1"), " Core-SW1 ")).toEqual({ list: of("core-sw1", "core-sw10"), at: 0, several: false });
  expect(quickHits(of("sw1", "sw1"), "sw1")).toMatchObject({ at: -1, several: true });
  expect(quickHits(of("sw10"), "sw1")).toMatchObject({ at: -1, several: false });
  expect(quickHits(of("sw1"), "")).toMatchObject({ at: -1, several: false });
  expect(quickHits(of(..."abcdefgh"), "h").list.map((x) => x.name)).toEqual([..."habcde"]);
});
test("a folder is not offered itself or what is inside it", () => {
  const f = (id: string, parentId = "") => ({ id, parentId, name: id, settings: {}, sessionCount: 0 });
  const all = [f("a"), f("b", "a"), f("c", "b"), f("d")];
  expect(foldersFor(all, "a").map((x) => x.id)).toEqual(["d"]);
  expect(foldersFor(all, "c").map((x) => x.id).sort()).toEqual(["a", "b", "d"]);
  expect(foldersFor(all)).toHaveLength(4);
});
test("knows a refusal of old encryption", () => {
  expect(tooOld("sw1:22 only has old encryption that is turned off as insecure; if the equipment cannot be updated, choose Advanced > Allow legacy algorithms in the session")).toBe(true);
  expect(tooOld("the equipment only has an old TLS version; if it cannot be updated, choose Advanced > Allow old TLS versions in the session")).toBe(true);
  expect(tooOld("jump:22 only has old encryption that is turned off as insecure; if the equipment cannot be updated, allow it under Advanced in the session of that jump host")).toBe(false);
  expect(tooOld("the connection was refused")).toBe(false);
});

test("a port in the address of a forward goes to its own field", () => {
  expect(splitTarget("10.0.0.5:443")).toEqual({ host: "10.0.0.5", to: "443" });
  for (const s of ["web", "2001:db8::1", "::1", "web:"]) expect(splitTarget(s), s).toBeNull();
});

test("terminals that close at the same moment leave no empty tab", async () => {
  const { withoutPane } = await import("./logic");
  const two = { id: "t1", layout: { dir: "row" as const, ratio: 0.5, a: { pane: "p1" }, b: { pane: "p2" } }, focus: "p2", max: "p2" }, other = { id: "t2", layout: { pane: "p3" }, focus: "p3" };
  const one = withoutPane([two, other], "t1", "p2");
  expect(one).toEqual({ tabs: [{ id: "t1", layout: { pane: "p1" }, focus: "p1", max: undefined }, other], current: "t1" });
  expect(withoutPane(one.tabs, one.current, "p1")).toEqual({ tabs: [other], current: "t2" });
  expect(withoutPane([other], "t2", "p3")).toEqual({ tabs: [], current: "" });
  expect(withoutPane([other], "t2", "p9")).toEqual({ tabs: [other], current: "t2" });
});
test("what a search hides is not done anything to", async () => {
  const { chosenWith } = await import("./logic");
  const [a, b, c] = ["a", "b", "c"].map((id) => ({ id })), picked = new Map([a, b, c].map((x) => [x.id, x]));
  expect(chosenWith(a, picked, null)).toEqual([a, b, c]);
  expect(chosenWith(a, picked, [a, c])).toEqual([a, c]);
  expect(chosenWith(a, picked, [a])).toEqual([a]);
  expect(chosenWith(c, new Map([["a", a]]), null)).toEqual([c]);
});
