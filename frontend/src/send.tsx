// Sending a change to equipment: write it, see all that will be sent, agree to
// it, and see what became different.
import { Events } from "@wailsio/runtime";
import { useEffect, useRef, useState } from "react";
import { api, message, type ConfigChange, type ChangePlan } from "./api";
import { t, terr } from "./i18n";
import { Modal, Row } from "./ui";

/** How it goes outlives the panel. */
export function useChanges(): [ConfigChange[], () => void] {
  const [list, setList] = useState<ConfigChange[]>([]);
  useEffect(() => Events.On("change", (e) => {
    const x = e.data as ConfigChange;
    setList((all) => (all.some((c) => c.run === x.run) ? all.map((c) => (c.run === x.run ? x : c)) : [...all.filter((c) => c.term !== x.term || c.state === "running"), x]));
  }), []);
  return [list, () => setList((all) => all.filter((c) => c.state === "running"))];
}

export function Changes({ list, clear, title, compare }: { list: ConfigChange[]; clear: () => void; title: (term: string) => string; compare: (c: ConfigChange) => void }) {
  if (!list.length) return null;
  const step = (c: ConfigChange) => ({ waiting: t("Waits for the one before…"), before: t("Reading the configuration first…"), sending: t("Sending the lines…"), keeping: t("Saving on the equipment…"), after: t("Reading the configuration again…") })[c.step];
  const end = (c: ConfigChange) => c.state === "done" ? (c.same ? t("Sent, but no difference is seen") : t("Sent")) : c.state === "stopped" ? t("Stopped") : t("Failed");
  // What the user must know about how the equipment was left.
  const left = (c: ConfigChange) => c.state === "running" || c.state === "done" || !c.before ? "" : c.undone ? t("Nothing was changed.") : c.after ? (c.same ? t("No difference is seen in the configuration.") : t("{n} of {m} lines are sent, and may be in effect. See the changes.", { n: c.lines, m: c.total }))
    : t("{n} of {m} lines were sent. Look in the terminal: it may still be in the configuration, or ask something.", { n: c.lines, m: c.total });
  return <section className="changes" aria-label={t("Changes sent")}><ul className="runs reads">{list.map((c) => <li key={c.run}>
    <div className="head"><span role="status"><b>{title(c.term) || c.name}</b> · {c.state === "running" ? step(c) : end(c)}</span>{c.state === "running" ? <button onClick={() => void api.stopConfigs([c.run])}>{t("Stop")}</button> : c.before && c.after && !c.same && <button onClick={() => compare(c)}>{t("See changes")}</button>}</div>
    {c.state === "running" && c.step === "sending" && <div className="part"><progress max={Math.max(1, c.total)} value={c.lines} aria-label={title(c.term) || c.name} /><small>{t("Sent {n} of {m} lines", { n: c.lines, m: c.total })}</small></div>}
    {c.error && <p className="error" role="alert">{c.error.split("\n").map((l, i) => <span key={i}>{terr(l)}<br /></span>)}</p>}
    {left(c) && <p className="note">{left(c)}</p>}
    {c.said.length > 0 && <details><summary>{t("What the equipment answered ({n})", { n: c.said.length })}</summary><pre>{c.said.join("\n\n")}</pre></details>}</li>)}</ul>
    <div className="acts"><button disabled={list.every((c) => c.state === "running")} onClick={clear}>{t("Clear results")}</button></div></section>;
}

export function SendDialog({ terms, now, failed, starts, onClose }: { failed: (text: string) => void; /** Old results give way. */ starts: () => void; terms: { run: string; title: string }[]; now: string; onClose: () => void }) {
  const [every, setEvery] = useState(!now), [text, setText] = useState(""), [plans, setPlans] = useState<{ list: ChangePlan[]; /** What the plans are for. */ text: string } | null>(null), [err, setErr] = useState("");
  const [keep, setKeep] = useState(false), [sure, setSure] = useState(false), file = useRef<HTMLInputElement>(null), titles = useRef<Record<string, string>>({});
  for (const x of terms) titles.current[x.run] = x.title;
  const name = (id: string) => titles.current[id] ?? "–";
  if (plans) {
    const good = plans.list.filter((p) => p.plan), bad = plans.list.filter((p) => !p.plan), plan = good[0]?.plan, mixed = good.some((p) => p.plan!.kind !== plan?.kind);
    const why = new Map(plan?.risks.map((r) => [r.line, r.why]));
    return <Modal key="see" title={t("Send this to the equipment?")} wide className="config" cancel={t("Back")} submit={plan && !mixed ? (good.length === 1 ? t("Send to {name}", { name: name(good[0].term) }) : t("Send to {n} devices", { n: good.length })) : undefined} danger={why.size > 0} disabled={why.size > 0 && !sure}
      onClose={() => { setPlans(null); setSure(false); }} onSubmit={!plan || mixed ? undefined : async () => {
        starts();
        const bad = Object.entries(await api.sendChange(good.map((p) => ({ term: p.term, kind: p.plan!.kind, prompt: p.prompt })), plans.text, keep, sure));
        const texts = bad.map(([id, e]) => `${name(id)}: ${terr(e)}`);
        if (bad.length === good.length) throw new Error(texts.join(". "));
        failed(texts.join("\n"));
        onClose();
      }}>
      {bad.length > 0 && <div className="error" role="alert">{bad.map((p) => <p key={p.term}>{name(p.term)}: {terr(p.error)}</p>)}</div>}
      {mixed && <p className="error" role="alert">{t("This is equipment of different kinds, which take different commands. Send to one kind at a time.")}</p>}
      {plan && !mixed && <>
        <p><b>{plan.name}</b>: {good.map((p, i) => <span key={p.term}>{i > 0 && ", "}{name(p.term)} <code>{p.prompt}</code></span>)}</p>
        <div className="diff mono" tabIndex={0} data-first="" role="region" aria-label={t("All that is sent")}><table className="sends"><tbody>
          {plan.before.map((l, i) => <tr key={`b${i}`} className="own"><td /><td>{l}</td><td /></tr>)}
          {plan.lines.map((l, i) => <tr key={i} className={why.has(i) ? "minus" : undefined}><td>{i + 1}</td><td>{l}</td><td>{why.get(i) === "cut" ? t("may cut the connection") : why.get(i) === "lose" ? t("removes or restarts something") : why.get(i) === "certificate" ? t("imports or replaces a certificate") : ""}</td></tr>)}
          {plan.maybe && <tr className="own"><td /><td>{plan.maybe}</td><td>{t("only if the equipment waits for it")}</td></tr>}
          {plan.after.map((l, i) => <tr key={`a${i}`} className="own"><td /><td>{l}</td><td /></tr>)}
          {keep && plan.save && <tr className="own"><td /><td>{plan.save}</td><td /></tr>}</tbody></table></div>
        <p className="note">{t("GeekTerm reads the configuration, sends the lines one at a time, stops if one is refused, and reads it again.")} {plan.whole ? t("This equipment takes all of it or nothing.") : plan.maybe ? t("If the equipment waits for a commit, it takes all of it or nothing. Otherwise each line takes effect at once, and is not taken back.") : t("Each line takes effect at once, and is not taken back if a later one is refused.")} {good.length > 1 && t("The devices are taken one at a time, and the rest are left alone if one does not go well.")}</p>
        {plan.save && <Row label={t("Keep after a restart")} hint={t("Otherwise the change is gone when the equipment restarts. That can be a way back, if you lose the connection.")}><input type="checkbox" checked={keep} onChange={(e) => setKeep(e.target.checked)} /></Row>}
        {plan.byHand && <p className="note">{t("Save it on the equipment yourself afterwards, or the change is gone when it restarts.")}</p>}
        {why.size > 0 && <Row label={t("I have looked at the marked lines")} hint={t("GeekTerm only knows some dangerous commands. A line without a mark can also cut the connection.")}><input type="checkbox" checked={sure} onChange={(e) => setSure(e.target.checked)} /></Row>}
      </>}
    </Modal>;
  }
  const to = every ? terms.map((x) => x.run) : [now];
  return <Modal key="write" title={t("Send configuration")} wide className="config" submit={t("See what is sent…")} disabled={!text.trim() || !to.length} guard onClose={onClose} onSubmit={async () => { setErr(""); setPlans({ text, list: await api.planChange(to, text) }); }}
    extra={<button type="button" onClick={() => file.current?.click()}>{t("From a file…")}</button>}>
    {err && <p className="error" role="alert">{err}</p>}
    <Row label={t("Send to")}><select value={every ? "all" : ""} onChange={(e) => setEvery(e.target.value === "all")}>{now && <option value="">{name(now)}</option>}<option value="all">{t("All connected terminals ({n})", { n: terms.length })}</option></select></Row>
    <textarea data-first="" className="mono" aria-label={t("Lines to send")} placeholder={"interface Gi1/0/1\n description Uplink"} value={text} spellCheck={false} autoCapitalize="off" onChange={(e) => setText(e.target.value)} />
    <input ref={file} type="file" hidden onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (!f) return; if (f.size > 1 << 20) return setErr(t("The file is too large.")); void f.text().then((s) => { setErr(""); setText(s); }, (x) => setErr(message(x))); }} />
    <p className="note">{t("Write only the lines to change, as you would in the terminal. GeekTerm opens and closes the configuration itself. Nothing is sent before you have seen it and said yes.")} {t("If the session is logged, they are also in the log, which is not encrypted.")}</p>
  </Modal>;
}
