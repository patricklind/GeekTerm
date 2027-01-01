import { beforeEach, expect, test } from "vitest";
import type { NetEcho, NetSpeed } from "./api";
import { setLanguage } from "./i18n";
import { add, bits, ceiling, columns, deviation, KEPT_HOP, learn, loss, mean, millis, nothing, percent, plotText, plotWords, shown, speedWords, wayText, wayWords, type Watched } from "./watch";

beforeEach(() => { globalThis.document ??= { documentElement: {} } as Document; setLanguage("en"); });

const echo = (hop: number, at: number, ms: number | null, more: Partial<NetEcho> = {}): NetEcho => ({ at, round: at, hop, last: 0, from: ms === null ? "" : `10.0.0.${hop}`, ms: ms ?? 0, state: ms === null ? "lost" : "step", ...more });
/** A way where each step loses so many of 20. */
const made = (lost: number[], last = lost.length): Watched => {
  const w = nothing();
  for (let i = 0; i < 20; i++) lost.forEach((n, h) => add(w, echo(h + 1, i * 1000, i < 20 - n ? 10 + h : null, { last })));
  return w;
};

test("loss, average and order are right, also when a loss is known late", () => {
  const w = nothing();
  add(w, echo(0, 1000, 10)); add(w, echo(0, 3000, 30)); add(w, echo(0, 2000, null)); add(w, echo(0, 4000, 0, { state: "refused" }));
  const [h] = w.hops;
  expect([h.sent, h.lost, h.refused, loss(h), mean(h), h.best, h.worst]).toEqual([4, 2, 1, 50, 20, 10, 30]);
  expect(h.points.map((p) => p.at)).toEqual([1000, 2000, 3000, 4000]);
  expect(h.points.map((p) => p.ms)).toEqual([10, null, 30, null]);
});

test("what is kept has an end, and the numbers are still of everything", () => {
  const w = nothing(), n = KEPT_HOP * 1.2;
  for (let i = 0; i < n; i++) add(w, echo(1, i * 1000, 5));
  expect(w.hops[0].points.length).toBeLessThanOrEqual(KEPT_HOP * 1.1);
  expect(w.hops[0].points.at(-1)!.at).toBe((n - 1) * 1000);
  expect(w.hops[0].sent).toBe(n);
});

test("steps after the last that answered are not shown until the host is found", () => {
  expect(shown(made([0, 0, 20, 20], 0)).map((h) => h.hop)).toEqual([1, 2]);
  expect(shown(made([0, 20, 0], 3)).map((h) => h.hop)).toEqual([1, 2, 3]);
  expect(shown(nothing())).toEqual([]);
  expect(shown(made([20, 20, 20], 0)).map((h) => h.hop)).toEqual([1]);
  expect(wayWords(made([20, 20, 20], 0), "sw1")).toEqual(["sw1 does not answer; check the address, the network or the VPN"]);
});

test("the way is explained by where the loss begins", () => {
  expect(wayWords(made([0, 0, 0]), "sw1")).toEqual(["All packets reach sw1."]);
  const seldom = wayWords(made([0, 10, 0]), "sw1");
  expect(seldom[0]).toBe("All packets reach sw1.");
  expect(seldom[1]).toContain("not a fault when the last step answers");
  expect(wayWords(made([0, 5, 5, 5]), "sw1")[0]).toMatch(/^25 % of the packets to sw1 are lost, from step 2 \(10\.0\.0\.2\)/);
  // A step that loses, while the next does not, is not where it begins.
  expect(wayWords(made([8, 0, 5]), "sw1")[0]).toContain("from step 3 ");
  // One that never answers says nothing of those around it.
  expect(wayWords(made([0, 5, 20, 5]), "sw1")[0]).toContain("from step 2 ");
  expect(wayWords(made([0, 0, 20], 0), "sw1")[0]).toContain("The last step that answers is 2 (10.0.0.2)");
  expect(wayWords(made([0, 0, 20], 3), "sw1")[0]).toContain("sw1 does not answer");
  const few = nothing();
  add(few, echo(1, 0, 5, { last: 1 }));
  expect(wayWords(few, "sw1")).toEqual([]);
});

test("the graph is explained", () => {
  const of = (ms: (number | null)[]) => { const w = nothing(); ms.forEach((x, i) => add(w, echo(0, i * 1000, x))); return plotWords(w.hops[0], "sw1"); };
  expect(of([1, 2])).toEqual([]);
  expect(of(Array(12).fill(5))).toEqual(["sw1 answered every time."]);
  expect(of([null, ...Array(9).fill(5)])).toEqual(["sw1 answered 9 of 10 times. 10 % was lost."]);
  expect(of(Array(10).fill(null))[0]).toContain("may ignore ping");
  expect(of([5, 200, 5, 200, 5, 200, 5, 200, 5, 200])[1]).toContain("varies a lot");
});

test("a day is drawn with few columns, and a loss in it is still seen", () => {
  const points = Array.from({ length: 86_400 }, (_, i) => ({ at: i * 1000, ms: i === 40_000 ? null : i === 50_000 ? 900 : 10 }));
  const list = columns(points, 0, 86_400_000, 240);
  expect(list).toHaveLength(240);
  expect(list.reduce((n, c) => n + c.lost, 0)).toBe(1);
  expect(Math.max(...list.map((c) => c.high))).toBe(900);
  expect(list.every((c, i) => c.x > 0 && c.x < 1 && (!i || c.x > list[i - 1].x))).toBe(true);
  expect(columns([{ at: 5, ms: null }], 0, 10, 2)).toEqual([{ x: 0.75, mid: null, low: 0, high: 0, sent: 1, lost: 1, at: 5 }]);
  // A little that is lost over a long time is not drawn as if all of it was.
  expect(columns([{ at: 1, ms: 5 }, { at: 2, ms: null }, { at: 3, ms: 5 }, { at: 4, ms: 5 }], 0, 10, 1)[0]).toMatchObject({ sent: 4, lost: 1 });
  expect(columns([], 0, 0, 10)).toEqual([]);
  expect(columns(points, 1000, 3000, 10).reduce((n, c) => n + (c.mid === null ? 0 : 1), 0)).toBe(3);
});

test("the scale has room above the highest", () => {
  for (const n of [0.3, 1, 7.9, 19, 20, 96, 1e9]) { expect(ceiling(n)).toBeGreaterThan(n); expect(ceiling(n)).toBeLessThan(n * 2.6); }
  expect(ceiling(0)).toBe(1);
  expect(ceiling(NaN)).toBe(1);
});

test("numbers are written as people do", () => {
  expect([bits(9.416e8), bits(1.5e9), bits(2.34e6), bits(5e4)]).toEqual(["942 Mbit/s", "1.5 Gbit/s", "2.3 Mbit/s", "50 kbit/s"]);
  expect([millis(1.26), millis(12.6), millis(null), millis(Infinity)]).toEqual(["1.3", "13", "–", "–"]);
  expect([percent(0), percent(0.02), percent(33.3)]).toEqual(["0 %", "<1 %", "33 %"]);
});

test("a speed test says what was lost", () => {
  const s: NetSpeed = { back: false, second: 10, bits: 1e8, done: true, bytes: 1, resent: -1, lost: 0, packets: 0, jitter: 0 };
  expect(speedWords(s)).toEqual([]);
  expect(speedWords({ ...s, resent: 12 })).toEqual(["Packets sent again: 12"]);
  expect(speedWords({ ...s, packets: 100, lost: 5, jitter: 0.123 })).toEqual([expect.stringMatching(/^5 % of the packets were lost/), "The time between packets varies by 0.12 ms."]);
  expect(speedWords({ ...s, packets: 100 })[0]).toBe("No packets were lost.");
});

test("what is copied fits a spreadsheet, and a name from DNS cannot add cells", () => {
  const w = made([0, 20, 0]);
  w.names["10.0.0.1"] = "gw.lan";
  const rows = wayText(w).split("\n").map((r) => r.split("\t"));
  expect(rows).toHaveLength(4);
  expect(rows.every((r) => r.length === 15)).toBe(true);
  expect(rows[1].slice(0, 8)).toEqual(["1", "10.0.0.1", "gw.lan", "", "", "20", "0", "0 %"]);
  expect(rows[2].slice(0, 2)).toEqual(["2", "*"]);
  w.names["10.0.0.1"] = "a\tb\n=cmd()";
  expect(wayText(w).split("\n")).toHaveLength(4);
  const p = nothing();
  add(p, echo(0, 0, 1.5)); add(p, echo(0, 1000, null));
  expect(plotText(p.hops[0])).toBe("1970-01-01T00:00:00.000Z\t1.5\n1970-01-01T00:00:01.000Z\tNo answer");
});

test("whose network, labels and more numbers are kept and copied", () => {
  const w = nothing(), mpls = [{ label: 24001, class: 5, ttl: 1 }, { label: 16, class: 0, ttl: 7 }];
  for (const [i, ms] of [10, 14, 12].entries()) add(w, echo(1, i * 1000, ms, { last: 1, mpls }));
  add(w, echo(1, 4000, null, { last: 1, mpls: null })); // a loss tells nothing of the labels
  learn(w, { address: "10.0.0.1", name: "gw.lan", as: 0, owner: "" });
  learn(w, { address: "10.0.0.1", name: "", as: 64500, owner: "EXAMPLE, DK" });
  const [h] = w.hops;
  expect([deviation(h), h.jump, h.lost]).toEqual([2, 4, 1]);
  const [head, row] = wayText(w).split("\n").map((x) => x.split("\t"));
  expect(row).toHaveLength(head.length);
  expect(row.slice(0, 7)).toEqual(["1", "10.0.0.1", "gw.lan", "AS64500 EXAMPLE, DK", "24001 (TC 5, TTL 1) + 16 (TC 0, TTL 7)", "4", "1"]);
  add(w, echo(1, 5000, 9, { last: 1 }));
  expect(h.mpls).toEqual([]); // the way has changed
  add(w, echo(1, 6000, 9, { last: 1, from: "10.0.0.9", mpls }));
  expect(h.mpls).toEqual([]); // that was another router at the same step
  const one = nothing();
  add(one, echo(1, 0, 5));
  expect(deviation(one.hops[0])).toBeNull();
});
