// Drawings of what the network tools measure.
import { useState } from "react";
import type { NetSpeed } from "./api";
import { locale, t } from "./i18n";
import { bits, ceiling, columns, deviation, labelText, loss, mean, millis, netName, percent, shown, speedWords, type Column, type Hop, type Watched } from "./watch";

const WIDE = 1000, HIGH = 100, PARTS = 240;

/** A line over time. Text is not in the drawing, as that is stretched to the room there is. */
export function Plot({ list, unit, tell, name, left, right, live }: { list: Column[]; unit: (n: number) => string; tell: (c: Column) => string; name: string; left: string; right: string; /** The newest point is marked while it goes on. */ live?: boolean }) {
  const [at, setAt] = useState<number | null>(null); // the time of the chosen point, as the columns move while it is measured
  const most = ceiling(Math.max(0, ...list.map((c) => c.high)));
  const x = (c: Column) => (c.x * WIDE).toFixed(1), y = (n: number) => (HIGH - (n / most) * HIGH).toFixed(1);
  const runs: Column[][] = [[]];
  for (const c of list) { if (c.mid === null) runs.push([]); else runs.at(-1)!.push(c); }
  const lines = runs.filter((r) => r.length);
  const last = list.length - 1, index = at === null ? -1 : list.reduce((best, c, i) => (Math.abs(c.at - at) < Math.abs((list[best]?.at ?? Infinity) - at) ? i : best), 0), picked = list[index];
  const choose = (i: number) => setAt(list[Math.max(0, Math.min(last, i))]?.at ?? null);
  const near = (e: React.PointerEvent<HTMLElement>) => {
    const box = e.currentTarget.getBoundingClientRect(), want = (e.clientX - box.left) / box.width;
    choose(list.reduce((best, c, i) => (Math.abs(c.x - want) < Math.abs((list[best]?.x ?? 9) - want) ? i : best), 0));
  };
  const key = (e: React.KeyboardEvent) => {
    const now = index < 0 ? last : index, lost = (from: number, step: number) => { let i = from; while (list[i] && !list[i].lost) i += step; return list[i] ? i : now; };
    const to = { ArrowLeft: now - 1, ArrowDown: now - 1, ArrowRight: now + 1, ArrowUp: now + 1, Home: 0, End: last, PageUp: lost(now - 1, -1), PageDown: lost(now + 1, 1) }[e.key]; // by page to what was lost
    if (to === undefined) return;
    e.preventDefault();
    choose(to);
  };
  return (
    <figure className="plot">
      <div className="plot-top"><span>{unit(most)}</span><span className="plot-told" aria-hidden="true">{picked ? tell(picked) : ""}</span></div>
      <div className="plot-area" role="slider" tabIndex={0} aria-label={`${name}. ${t("Use the arrow keys to read the points.")}`} aria-valuemin={0} aria-valuemax={Math.max(0, last)} aria-valuenow={Math.max(0, index < 0 ? last : index)} aria-valuetext={picked || list[last] ? tell(picked ?? list[last]) : ""} onFocus={() => choose(last)} onPointerMove={near} onPointerLeave={() => setAt(null)} onBlur={() => setAt(null)} onKeyDown={key}>
        <span className="plot-half" aria-hidden="true">{unit(most / 2)}</span>
        <svg viewBox={`0 0 ${WIDE} ${HIGH}`} preserveAspectRatio="none" aria-hidden="true">
          <line className="plot-grid" x1={0} x2={WIDE} y1={0} y2={0} /><line className="plot-grid" x1={0} x2={WIDE} y1={HIGH / 2} y2={HIGH / 2} /><line className="plot-grid" x1={0} x2={WIDE} y1={HIGH} y2={HIGH} />
          {list.filter((c) => c.lost).map((c) => <line key={c.x} className="plot-lost" x1={x(c)} x2={x(c)} y1={0} y2={c.mid === null ? HIGH : Math.max(12, (c.lost / c.sent) * HIGH)} />)}
          {lines.map((r) => <path key={r[0].x} className="plot-under" d={`M${x(r[0])} ${HIGH}L${r.map((c) => `${x(c)} ${y(c.mid!)}`).join("L")}L${x(r.at(-1)!)} ${HIGH}Z`} />)}
          {lines.map((r) => <path key={r[0].x} className="plot-band" d={`M${r.map((c) => `${x(c)} ${y(c.high)}`).join("L")}L${r.toReversed().map((c) => `${x(c)} ${y(c.low)}`).join("L")}Z`} />)}
          {lines.map((r) => <path key={r[0].x} className={r.length === 1 ? "plot-line one" : "plot-line"} d={`M${r.map((c) => `${x(c)} ${y(c.mid!)}`).join("L")}${r.length === 1 ? "h0" : ""}`} />)}
          {live && list[last]?.mid != null && <path className="plot-line now" d={`M${x(list[last])} ${y(list[last].mid!)}h0`} />}
          {picked && <line className="plot-cross" x1={x(picked)} x2={x(picked)} y1={0} y2={HIGH} />}
        </svg>
      </div>
      <figcaption><span>{left}</span>{list.some((c) => c.lost) && <span className="plot-key"><i />{t("No answer")}</span>}<span>{right}</span></figcaption>
    </figure>
  );
}

const clock = (at: number) => new Date(at).toLocaleTimeString(locale());

/** span is in minutes, 0 for all of it. now stands still when it has ended. */
export function HopPlot({ hop, span, now, name, live }: { hop: Hop; span: number; now: number; name: string; live?: boolean }) {
  const first = hop.points[0]?.at ?? now, end = Math.max(now, hop.points.at(-1)?.at ?? 0);
  const from = span ? Math.max(first, end - span * 60_000) : first, to = Math.max(end, from + 60_000); // the first minute is filled from the left
  const list = columns(hop.points, from, to, PARTS);
  const tell = (c: Column) => `${clock(c.at)}: ${c.mid === null ? t("No answer") : c.high - c.low >= 1 ? t("{n} ms, from {low} to {high}", { n: millis(c.mid), low: millis(c.low), high: millis(c.high) }) : `${millis(c.mid)} ms`}${c.lost && c.mid !== null ? `, ${t("{n} lost", { n: c.lost })}` : ""}`;
  return <Plot list={list} unit={(n) => `${millis(n)} ms`} tell={tell} name={name} left={clock(from)} right={clock(to)} live={live} />;
}

export function HopFacts({ hop }: { hop: Hop }) {
  const some = hop.sent > hop.lost;
  return <dl className="tiles">{[[t("Loss"), percent(loss(hop)), hop.lost > 0], [t("Average"), `${millis(mean(hop))} ms`], [t("Fastest"), `${millis(some ? hop.best : null)} ms`], [t("Slowest"), `${millis(some ? hop.worst : null)} ms`], [t("Variation"), `${millis(hop.swing)} ms`], [t("Sent"), hop.sent.toLocaleString(locale())]].map(([k, x, bad]) => <div key={String(k)}><dt>{k}</dt><dd className={bad ? "bad" : undefined}>{x}</dd></div>)}</dl>;
}

export function Way({ way, picked, pick, more }: { way: Watched; picked: number; /** the columns for those who know them */ more?: boolean; pick: (hop: number) => void }) {
  const slowest = Math.max(0.1, ...shown(way).map((h) => mean(h) ?? 0));
  return (
    <table className="way"><thead><tr><th scope="col"><span aria-hidden="true">#</span><span className="hear">{t("Step")}</span></th><th scope="col">{t("Address")}</th><th scope="col">{t("Loss")}</th>{more && <th scope="col">{t("Lost")}</th>}<th scope="col" className="extra">{t("Sent")}</th><th scope="col" className="extra">{t("Last answer")}</th><th scope="col">{t("Average")}</th><th scope="col" className="extra">{t("Fastest")}</th><th scope="col">{t("Slowest")}</th><th scope="col" className="extra">{t("Variation")}</th>{more && <><th scope="col">{t("Standard deviation")}</th><th scope="col">{t("Largest variation")}</th></>}</tr></thead>
      <tbody>{shown(way).map((h) => {
        const name = way.names[h.from[0]], net = netName(way.nets[h.from[0]]), some = h.sent > h.lost, spread = deviation(h);
        return <tr key={h.hop} className={h.hop === picked ? "on" : undefined}>
          <th scope="row">{h.hop}</th>
          <td><button type="button" aria-pressed={h.hop === picked} onClick={() => pick(h.hop)}><span className="hear">{t("Step {n}", { n: h.hop })} </span>{h.from[0] ? <><span className="mono">{h.from[0]}</span>{name && <small>{name}</small>}{net && <small>{net}</small>}{h.mpls.length > 0 && <small>MPLS {h.mpls.map(labelText).join(" + ")}</small>}{h.from.length > 1 && <small>{t("also {list}", { list: h.from.slice(1).join(", ") })}</small>}</> : <span className="dim">{t("No answer")}</span>}</button></td>
          <td className={h.lost ? "loss" : undefined}>{percent(loss(h))}</td>{more && <td>{h.lost.toLocaleString(locale())}</td>}<td className="extra">{h.sent.toLocaleString(locale())}</td><td className="extra">{h.last === null ? "–" : `${millis(h.last)} ms`}</td><td>{some ? <>{millis(mean(h))} ms<i className="bar" style={{ width: `${Math.max(4, ((mean(h) ?? 0) / slowest) * 100)}%` }} /></> : "–"}</td><td className="extra">{some ? `${millis(h.best)} ms` : "–"}</td><td>{some ? `${millis(h.worst)} ms` : "–"}</td><td className="extra">{some ? `${millis(h.swing)} ms` : "–"}</td>{more && <><td>{spread === null ? "–" : `${millis(spread)} ms`}</td><td>{some ? `${millis(h.jump)} ms` : "–"}</td></>}
        </tr>;
      })}</tbody></table>
  );
}

/** One way of a speed test: the number, how it went, and what was seen. */
export function SpeedResult({ back, list, seconds, name }: { back: boolean; list: NetSpeed[]; seconds: number; name: string }) {
  const end = list.find((x) => x.done), steps = list.filter((x) => !x.done), now = end ?? steps.at(-1);
  if (!now) return null;
  const title = back ? t("From {name} to here (download)", { name }) : t("From here to {name} (upload)", { name });
  const cols = steps.map((x) => ({ x: Math.min(1, x.second / seconds), mid: x.bits, low: x.bits, high: x.bits, sent: 1, lost: 0, at: x.second }));
  return (
    <section className="speed">
      <h3>{title}</h3>
      <p className="speed-now"><b>{bits(now.bits)}</b> {!end && <span className="note">{t("so far")}</span>}</p>
      {cols.length > 1 && <Plot list={cols} unit={bits} name={title} live={!end} left="0 s" right={`${seconds} s`} tell={(c) => `${c.at.toLocaleString(locale(), { maximumFractionDigits: 1 })} s: ${bits(c.mid!)}`} />}
      {end && speedWords(end).map((x) => <p key={x}>{x}</p>)}
    </section>
  );
}
