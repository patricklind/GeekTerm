// What is known of a host, or of every step on the way to it, while it is asked
// again and again: numbers, what to draw, and what it means in plain words.
import type { NetEcho, NetFound, NetLabel, NetSpeed } from "./api";
import { locale, t } from "./i18n";

/** One packet; ms is null when nothing came back. */
export interface Point { at: number; ms: number | null }
export interface Hop { hop: number; from: string[]; sent: number; lost: number; refused: number; last: number | null; best: number; worst: number; sum: number; squares: number; swing: number; jump: number; mpls: NetLabel[]; points: Point[] }
/** last: the step that is the host, or 0 while that is not known. */
export interface Watched { hops: Hop[]; last: number; names: Record<string, string>; nets: Record<string, { as: number; owner: string }> }

export const KEPT = 86_400, KEPT_HOP = 3_600; // points of a host for a day, and of each step for an hour, at one a second

export const nothing = (): Watched => ({ hops: [], last: 0, names: {}, nets: {} });

export function learn(w: Watched, x: NetFound): void {
  if (x.name) w.names[x.address] = x.name;
  if (x.as) w.nets[x.address] = { as: x.as, owner: x.owner };
}

/** Changes w, as there can be many thousand points. */
export function add(w: Watched, e: NetEcho): void {
  w.last = e.last;
  let h = w.hops.find((x) => x.hop === e.hop);
  if (!h) {
    h = { hop: e.hop, from: [], sent: 0, lost: 0, refused: 0, last: null, best: Infinity, worst: 0, sum: 0, squares: 0, swing: 0, jump: 0, mpls: [], points: [] };
    w.hops.push(h);
    w.hops.sort((a, b) => a.hop - b.hop);
  }
  // The first stays first, so that a name does not change while it is read.
  if (e.from && !h.from.includes(e.from)) { h.from.push(e.from); if (h.from.length > 4) h.from.splice(1, 1); }
  // One that says that the host cannot be reached has not brought the packet there.
  const ms = e.state === "answer" || e.state === "step" ? e.ms : null;
  h.sent++;
  if (e.state === "refused") h.refused++;
  if (ms === null) h.lost++;
  else {
    if (h.last !== null) h.jump = Math.max(h.jump, Math.abs(ms - h.last));
    if (h.last !== null) h.swing += (Math.abs(ms - h.last) - h.swing) / Math.min(16, h.sent - h.lost - 1 || 1);
    h.last = ms; h.sum += ms; h.squares += ms * ms; h.best = Math.min(h.best, ms); h.worst = Math.max(h.worst, ms);
  }
  if (ms !== null && e.from === h.from[0]) h.mpls = e.mpls ?? []; // of the one that is shown, when there are several
  // That nothing came is known later than the answers after it.
  let i = h.points.length;
  while (i > 0 && h.points[i - 1].at > e.at) i--;
  h.points.splice(i, 0, { at: e.at, ms });
  if (h.points.length > (e.hop ? KEPT_HOP : KEPT) * 1.1) h.points.splice(0, h.points.length - (e.hop ? KEPT_HOP : KEPT));
}

export const loss = (h: Hop) => (h.sent ? (100 * h.lost) / h.sent : 0);
export const mean = (h: Hop) => (h.sent > h.lost ? h.sum / (h.sent - h.lost) : null);

/** The standard deviation, which needs two answers. */
export function deviation(h: Hop): number | null {
  const n = h.sent - h.lost;
  return n > 1 ? Math.sqrt(Math.max(0, (h.squares - (h.sum * h.sum) / n) / (n - 1))) : null;
}
export const netName = (n: { as: number; owner: string } | undefined) => (n ? `AS${n.as}${n.owner ? ` ${n.owner}` : ""}` : "");
export const labelText = (l: NetLabel) => `${l.label} (TC ${l.class}, TTL ${l.ttl})`;

/** The steps to show: up to the host, or to the last that has answered. The first is there when none has. */
export function shown(w: Watched): Hop[] {
  const end = w.last || Math.max(1, ...w.hops.filter((h) => h.from.length).map((h) => h.hop));
  return w.hops.filter((h) => h.hop <= end);
}

const digits = (n: number, most: number) => n.toLocaleString(locale(), { maximumFractionDigits: most });
export const millis = (n: number | null) => (n === null || !Number.isFinite(n) ? "–" : digits(n, n < 10 ? 1 : 0));
export const percent = (n: number) => `${n > 0 && n < 1 ? "<1" : digits(n, 0)} %`;
export const bits = (n: number) => (n >= 1e9 ? `${digits(n / 1e9, 2)} Gbit/s` : n >= 1e6 ? `${digits(n / 1e6, n < 1e8 ? 1 : 0)} Mbit/s` : `${digits(n / 1e3, 0)} kbit/s`);

export interface Column { x: number; mid: number | null; low: number; high: number; sent: number; lost: number; at: number }

/** One column for each piece of the time, so that a day is drawn as fast as a minute. */
export function columns(points: Point[], from: number, to: number, n: number): Column[] {
  const out: Column[] = [], width = Math.max(1, to - from) / n;
  let i = 0;
  while (i < points.length && points[i].at < from) i++;
  while (i < points.length && points[i].at <= to) {
    const k = Math.min(n - 1, Math.floor((points[i].at - from) / width)), end = from + (k + 1) * width, at = points[i].at;
    let sum = 0, some = 0, lost = 0, low = Infinity, high = 0;
    do {
      const { ms } = points[i];
      if (ms === null) lost++;
      else { sum += ms; some++; low = Math.min(low, ms); high = Math.max(high, ms); }
      i++;
    } while (i < points.length && points[i].at <= to && (points[i].at < end || k === n - 1));
    out.push({ x: (k + 0.5) / n, mid: some ? sum / some : null, low: some ? low : 0, high, sent: some + lost, lost, at });
  }
  return out;
}

/** A round number that all of it is under. */
export function ceiling(most: number): number {
  if (!(most > 0)) return 1;
  const ten = 10 ** Math.floor(Math.log10(most));
  return [1, 2, 4, 5, 10].map((x) => x * ten).find((x) => x >= most * 1.05) ?? 20 * ten;
}

const ENOUGH = 10; // packets, before anything is said

export function plotWords(h: Hop | undefined, host: string): string[] {
  if (!h || h.sent < ENOUGH) return [];
  if (h.lost === h.sent) return [t("No answer. It may be off, or it may ignore ping, as many devices do. Try Ports.")];
  const out = [h.lost ? t("{host} answered {n} of {count} times. {loss} was lost.", { host, n: (h.sent - h.lost).toLocaleString(locale()), count: h.sent.toLocaleString(locale()), loss: percent(loss(h)) }) : t("{host} answered every time.", { host })];
  if (h.swing > 30) out.push(t("The time varies a lot, which can be heard in calls and felt in games and terminals."));
  return out;
}

/** Where the loss begins, which is what people look for. A step that loses while the next do not only answers seldom. */
export function wayWords(w: Watched, host: string): string[] {
  const list = shown(w), end = list.at(-1);
  if (!end || list[0].sent < ENOUGH) return [];
  if (list.every((h) => h.sent === h.lost)) return [t("{0} does not answer; check the address, the network or the VPN", { 0: host })];
  const name = (h: Hop) => (h.from[0] ? `${h.hop} (${w.names[h.from[0]] || h.from[0]})` : String(h.hop));
  if (!w.last || end.refused === end.sent || end.lost === end.sent) return [t("{host} does not answer. The last step that answers is {step}. The fault can be there or after it, or {host} ignores ping.", { host, step: name(list.filter((h) => h.sent > h.lost).at(-1)!) })];
  if (end.sent < ENOUGH) return [];
  const bad = (h: Hop) => loss(h) >= Math.max(1, loss(end) / 2);
  if (!end.lost) return [t("All packets reach {host}.", { host }), ...(list.some((h) => h.lost) ? [t("Some steps do not answer every time. That is common, and not a fault when the last step answers every time.")] : [])];
  let first = end;
  for (const h of list.toReversed()) { if (h.from.length === 0) continue; if (!bad(h)) break; first = h; }
  return [t("{loss} of the packets to {host} are lost, from step {step}. The fault is likely there, or on the line just before it.", { loss: percent(loss(end)), host, step: name(first) })];
}

export function speedWords(s: NetSpeed): string[] {
  const out: string[] = [];
  if (s.packets > 0) out.push(s.lost ? t("{loss} of the packets were lost. The connection cannot carry this speed, or it is not stable.", { loss: percent((100 * s.lost) / s.packets) }) : t("No packets were lost."), t("The time between packets varies by {n} ms.", { n: digits(s.jitter, 2) }));
  if (s.resent > 0) out.push(t("Packets sent again: {n}", { n: s.resent.toLocaleString(locale()) }));
  return out;
}

/** For a spreadsheet, or a mail to whoever runs the network. A name that is not one could be a formula there. */
export function wayText(w: Watched): string {
  const name = (h: Hop) => { const x = w.names[h.from[0]] ?? ""; return /^\w[\w.-]*$/.test(x) ? x : ""; };
  const row = (h: Hop) => [h.hop, h.from[0] ?? "*", name(h), netName(w.nets[h.from[0]]), h.mpls.map(labelText).join(" + "), h.sent, h.lost, percent(loss(h)), millis(h.last), millis(mean(h)), millis(h.best), millis(h.sent > h.lost ? h.worst : null), millis(h.swing), millis(deviation(h)), millis(h.sent > h.lost ? h.jump : null)];
  return [[t("Step"), t("Address"), t("Name"), "ASN", "MPLS", t("Sent"), t("Lost"), t("Loss"), t("Last answer"), t("Average"), t("Fastest"), t("Slowest"), t("Variation"), t("Standard deviation"), t("Largest variation")], ...shown(w).map(row)].map((r) => r.join("\t")).join("\n");
}

export const plotText = (h: Hop) => h.points.map((p) => `${new Date(p.at).toISOString()}\t${p.ms === null ? t("No answer") : p.ms}`).join("\n");
