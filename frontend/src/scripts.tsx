// Scripts: a list, the steps or the code of one, and what each run printed.
import { Events } from "@wailsio/runtime";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, message, type Script, type ScriptEvent } from "./api";
import { t, terr } from "./i18n";
import { EMPTY, fresh, MAX_SECONDS, isOwn, isRiskyScript, nameFor, read, unfinished, write, type Plan, type Step } from "./steps";
import { announce } from "./spoken";
import { ContextMenu, CopyButton, Icon, Modal, type MenuAt } from "./ui";

export interface Run { run: string; term: string; name: string; state: ScriptEvent["state"]; text: string; error: string; cut: boolean }
const KEEP = 50, SHOWN = 200_000;

/** The runs outlive the panel, so that closing it loses nothing. */
export function useRuns(): [Run[], () => void] {
  const [runs, setRuns] = useState<Run[]>([]);
  useEffect(() => Events.On("script", (e) => {
    const x = e.data as ScriptEvent;
    setRuns((all) => {
      const old = all.find((r) => r.run === x.run), text = (old?.text ?? "") + x.line;
      const now: Run = { run: x.run, term: x.term, name: x.name, state: x.state, error: x.error, text: text.slice(0, SHOWN), cut: (old?.cut ?? false) || text.length > SHOWN };
      if (old) return all.map((r) => (r === old ? now : r));
      const list = [now, ...all];
      return list.filter((r, i) => i < KEEP || r.state === "running");
    });
  }), []);
  return [runs, () => setRuns((all) => all.filter((r) => r.state === "running"))];
}

const BLANK = write(EMPTY);
const none: Script = { id: "", name: "", source: "" };
let taping = ""; // the terminal that is being recorded
// What is being written is kept while the panel is closed.
let kept: { at: Script; name: string; source: string; plan: Plan | null } | null = null;

export function ScriptsPanel({ runs, clear, terms, where, now, show, started, onClose }: { runs: Run[]; clear: () => void; terms: { run: string; title: string; /** The prompt has another name than it should. */ off?: boolean }[]; /** Names the production equipment among them. */ where?: (runs: string[]) => ReactNode; now: string; show: (term: string) => void; started: () => void; onClose: () => void }) {
  const [list, setList] = useState<Script[]>([]), [at, setAt] = useState<Script>(kept?.at ?? none), [name, setName] = useState(kept?.name ?? ""), [source, setSource] = useState(kept?.source ?? BLANK);
  // The steps, or null when the code is shown. The code is always what is saved.
  const [plan, setPlan] = useState<Plan | null>(kept ? kept.plan : EMPTY);
  const change = (x: Plan) => { setPlan(x); setSource(write(x)); };
  const [every, setEvery] = useState(false), [ask, setAsk] = useState<{ title: string; submit: string; danger: boolean; on?: string[]; body: string; run: () => Promise<void> | void } | null>(null), [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  // A terminal's name goes with it when it is closed, but not from its result.
  const titles = useRef<Record<string, string>>({});
  for (const x of terms) titles.current[x.run] = x.title;
  const dirty = name !== at.name || source !== (at.id ? at.source : BLANK);
  const [tape, setTape] = useState(taping);
  const record = (on: string) => { taping = on; setTape(on); };
  const state = useRef({ at, name, source, plan });
  state.current = { at, name, source, plan };
  const load = () => api.scripts().then((l) => { setList(l); return l; });
  const open = (x: Script) => { setAt(x); setName(x.name); const code = x.id ? x.source : BLANK; setSource(code); setPlan(x.id ? read(code) : EMPTY); setErr(""); };
  useEffect(() => {
    load().then((l) => { if (!kept && l.length) open(l[0]); }, (e) => setErr(message(e)));
    const off = Events.On("changed", (e) => { if (e.data === "scripts") void load().catch(() => {}); });
    return () => { off(); kept = state.current; };
  }, []);
  const pick = (id: string) => {
    const x = list.find((y) => y.id === id) ?? none;
    if (dirty) setAsk({ title: t("Discard the changes to the script?"), submit: t("Discard"), danger: true, body: t("This cannot be undone."), run: () => open(x) });
    else open(x);
  };
  const guard = async (f: () => Promise<void>) => {
    setErr("");
    setBusy(true);
    try { await f(); } catch (e) { setErr(message(e)); } finally { setBusy(false); }
  };
  // A script that got no name is called after its first command.
  const called = name.trim() || nameFor(plan ?? { steps: [], save: false }, list.filter((x) => x.id !== at.id).map((x) => x.name), t("Script"));
  const save = async () => {
    const x = await api.saveScript({ id: at.id, name: called, source }, at.source);
    setAt(x);
    setName(x.name);
    if (x.source !== source) { setSource(x.source); setPlan((old) => old && read(x.source)); }
    await load();
    return x;
  };
  const to = every ? terms.map((x) => x.run) : now ? [now] : [];
  const start = () => guard(async () => {
    const x = dirty || !at.id ? await save() : at;
    const go = async () => {
      const bad = Object.entries(await api.startScript(x.id, to));
      if (bad.length) setErr(bad.map(([id, e]) => `${titles.current[id] ?? id}: ${terr(e)}`).join("\n"));
      else started();
    };
    const risky = isRiskyScript(x.source);
    if (to.length < 2 && !risky && !terms.some((y) => y.off && to.includes(y.run))) return go();
    setAsk({ title: to.length < 2 ? t("Run “{name}” in {to}?", { name: x.name, to: titles.current[to[0]] }) : t("Run “{name}” in {n} terminals?", { name: x.name, n: to.length }), submit: t("Run"), danger: risky, on: to,
      body: (risky ? t("The command may restart equipment or delete something.") + "\n" : "") + to.map((id) => titles.current[id]).join(", "), run: go });
  });
  const tab = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    // Enter keeps the indent. Tab is left alone, or the keyboard could not get out.
    if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
    const b = e.currentTarget, line = source.slice(source.lastIndexOf("\n", b.selectionStart - 1) + 1, b.selectionStart);
    const indent = /^ */.exec(line)![0] + (/:\s*$/.test(line) ? "    " : "");
    if (!indent) return;
    e.preventDefault();
    document.execCommand("insertText", false, "\n" + indent);
  };
  const begin = () => guard(async () => { await api.recordScript(now); record(now); started(); });
  const finish = () => guard(async () => {
    const id = tape;
    record("");
    const got = await api.stopRecording(id);
    if (!got) return setErr(t("Nothing was recorded."));
    const use = () => { setAt(none); setName(""); setSource(got); setPlan(read(got)); };
    if (dirty) setAsk({ title: t("Discard the changes to the script?"), submit: t("Discard"), danger: true, body: t("The recording takes its place."), run: use });
    else use();
  });
  const empty = plan ? unfinished(plan) : 0;
  const missing = plan ? (!empty ? "" : plan.steps.length === 1 && plan.steps[0].kind === "commands" ? t("Write at least one command.") : t("Step {n} is empty. Fill it in or remove it.", { n: empty })) : source.trim() ? "" : t("Write at least one command.");
  const live = runs.filter((r) => r.state === "running");
  // Someone who works with steps has not heard of send_password().
  const told = (r: Run) => { const x = list.find((y) => y.name === r.name); return /use send_password\(\)$/.test(r.error) && x && read(x.source) ? t("The equipment asked for a password. Add the step “{step}” after the command.", { step: t("Enter the saved password") }) : terr(r.error.replace(/^line \d+: fail: /, "")); };
  const states = { running: t("Running"), done: t("Finished"), failed: t("Failed"), stopped: t("Stopped") };
  const help: [string, string][] = [['run("show version", timeout=60)', t("sends a command, turns the pages and gives the answer")], ['send("conf t\\n")', t("types a text; {n} is Enter", { n: "\\n" })], ['wait(["#", ">"], timeout=30)', t("waits for one of the texts; gives None if it does not come")],
    ["send_password()", t("answers a question for a password from the session's credentials")], ['find(r"^(\\S+) +up", text)', t("finds every match of a pattern")], ['save("name.txt", text)', t("saves a file in GeekTerm's own folder")], ["print(text)", t("shows a text here")], ["sleep(2)", t("waits")], ["now()", t("date and time for a file name")], ["session.name, session.host", t("the name and address of the session")]];
  return (
    <aside className="files scripts" aria-label={t("Scripts")}>
      <header><strong>{t("Scripts")}</strong><button aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button></header>
      <div className="where"><select aria-label={t("Script")} value={at.id} onChange={(e) => pick(e.target.value)}><option value="">{t("New script")}</option>{list.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}</select>
        <button disabled={!at.id} onClick={() => setAsk({ title: t("Delete the script “{name}”?", { name: at.name }), submit: t("Delete"), danger: true, body: t("This cannot be undone."), run: async () => { await api.deleteScript(at.id); open(none); await load(); } })}>{t("Delete")}</button></div>
      <div className="where"><input aria-label={t("Name")} placeholder={plan && !plan.steps.some((x) => x.kind === "commands" && x.text.trim()) ? t("Name") : t("Name, or else “{name}”", { name: called })} maxLength={64} value={name} spellCheck={false} onChange={(e) => setName(e.target.value)} /><button disabled={!dirty || !!missing || busy} aria-describedby="script-why" onClick={() => void guard(async () => { await save(); })}>{t("Save")}</button></div>
      {plan ? <><Steps plan={plan} change={change} empty={missing ? empty : 0} />{at.id && plan && source === at.source && !isOwn(source) && <p className="note why">{t("This script was made as code. If you change a step, it is written anew: every answer is shown, all of them are saved in one file if you chose that, and a change that is refused stops it.")}</p>}</> : <textarea data-area="" className="mono" aria-label={t("Code")} value={source} spellCheck={false} autoCapitalize="off" onKeyDown={tab} onChange={(e) => setSource(e.target.value)} />}
      {err && <p className="error" role="alert">{err.split("\n").map((l, i) => <span key={i}>{l}<br /></span>)}</p>}
      <div className="where"><select aria-label={t("Run in")} value={every ? "all" : ""} onChange={(e) => setEvery(e.target.value === "all")}><option value="">{t("This terminal")}</option><option value="all">{t("All connected terminals ({n})", { n: terms.length })}</option></select>
        <button className="primary" disabled={busy || !to.length || !!missing} aria-describedby="script-why" title={dirty ? t("It is saved first, and then it runs.") : undefined} onClick={() => void start()}>{t("Run")}</button></div>
      {(missing || !to.length) && <p className="note why" id="script-why">{missing || (terms.length ? t("The terminal in front is not connected. Choose another one, or all of them.") : t("Connect a terminal, and then you can run it there."))}</p>}
      <div className="acts">{tape ? <><b className="rec" role="status">● {t("Recording {name}", { name: titles.current[tape] ?? "" })}</b><button className="primary" disabled={busy} onClick={() => void finish()}>{t("Stop recording")}</button></>
        : <button disabled={!now || busy} aria-describedby={every && !now ? "tape-why" : undefined} title={t("Do it once in the terminal, and get a script that does the same. Passwords are not recorded, but what you write in a command is.")} onClick={() => void begin()}>{t("Record what I do")}</button>}
        {plan ? <button className="link" onClick={() => setPlan(null)}>{t("Show the code")}</button> : read(source) ? <button className="link" onClick={() => setPlan(read(source))}>{t("Show as steps")}</button> : null}</div>
      {every && !now && to.length > 0 && <p className="note why" id="tape-why">{t("Choose a connected terminal to record in.")}</p>}
      {!plan && !read(source) && source.trim() && <p className="note why">{t("This script does more than the steps can show, so it is shown as code. It works as before.")}</p>}
      {!plan && <details><summary>{t("What a script can do")}</summary>
        <p className="note">{t("They are written in Starlark, which looks like Python. They cannot open files, start programs or use the network.")} {t("Typing in the terminal stops the script.")}</p>
        <p className="note">{t("Scripts are saved unprotected on this computer. Do not write passwords in them; use {f}.", { f: "send_password()" })}</p>
        <dl>{help.map(([a, b]) => <div key={a}><dt><code>{a}</code></dt><dd>{b}</dd></div>)}</dl></details>}
      {runs.length > 0 && <div className="acts"><b>{t("Results")}</b><button onClick={() => void api.showScriptFiles().catch((e) => setErr(message(e)))}>{t("Show saved files")}</button>{live.length > 1 && <button onClick={() => void api.stopScripts(live.map((r) => r.run))}>{t("Stop all")}</button>}<button disabled={live.length === runs.length} onClick={clear}>{t("Clear results")}</button></div>}
      <ul className="runs">{runs.map((r) => <li key={r.run}><div className="head"><span><b>{r.name}</b> · {titles.current[r.term] ?? "–"} · {states[r.state]}</span>
        {terms.some((x) => x.run === r.term) && <button onClick={() => show(r.term)}>{t("Show")}</button>}{r.text && <CopyButton text={r.text} label={t("Copy output")} onError={(e) => setErr(message(e))} />}{r.state === "running" && <button onClick={() => void api.stopScripts([r.run])}>{t("Stop")}</button>}</div>
        {r.error && r.state !== "running" && <p className={r.state === "failed" ? "error" : "note"} role="status">{told(r)}</p>}{r.text && <pre tabIndex={0}>{r.text}{r.cut && `\n${t("The output is cut off here.")}`}</pre>}</li>)}</ul>
      {ask && <Modal key={ask.title} title={ask.title} submit={ask.submit} danger={ask.danger} onClose={() => setAsk(null)} onSubmit={async () => { await ask.run(); setAsk(null); }}>{ask.on && where?.(ask.on)}{ask.body.split("\n").map((l, i) => <p key={i} className={ask.danger && i === 0 ? "error" : "note"}>{l}</p>)}</Modal>}
    </aside>
  );
}

/** What a script does, to fill in and choose. empty: the step that must be filled in. */
function Steps({ plan, change, empty }: { plan: Plan; change: (x: Plan) => void; empty: number }) {
  const box = useRef<HTMLDivElement>(null), { steps } = plan, [menu, setMenu] = useState<MenuAt | null>(null);
  const names: Record<Step["kind"], string> = { commands: t("Send commands"), wait: t("Wait until the terminal shows"), pause: t("Pause"), answer: t("Type an answer and press Enter"), key: t("Press one key, without Enter"), password: t("Enter the saved password") };
  const put = (i: number, x: Step) => change({ ...plan, steps: steps.map((s, j) => (j === i ? x : s)) });
  // To what is filled in, or the step itself; or to the button that was used.
  const focus = (i: number, button = "") => requestAnimationFrame(() => {
    const li = box.current?.querySelectorAll<HTMLElement>("li")[i];
    (li?.querySelector<HTMLElement>(button ? `[data-move="${button}"]:not(:disabled), [data-move]:not(:disabled)` : "textarea, input") ?? li)?.focus();
  });
  const move = (i: number, by: number) => {
    const l = [...steps];
    [l[i], l[i + by]] = [l[i + by], l[i]];
    change({ ...plan, steps: l });
    const at = i + by, way = by < 0 ? "up" : "down";
    focus(at, (way === "up" ? at > 0 : at < l.length - 1) ? way : "");
    announce(t("Step {n} was moved to place {m}", { n: i + 1, m: at + 1 }));
  };
  const remove = (i: number) => { change({ ...plan, steps: steps.filter((_, j) => j !== i) }); focus(Math.min(i, steps.length - 2)); announce(t("Step {n} was removed", { n: i + 1 })); };
  const add = (kind: Step["kind"]) => { change({ ...plan, steps: [...steps, fresh(kind)] }); focus(steps.length); };
  const field = (i: number, hint = false) => ({ "aria-label": t("Step {n}: {what}", { n: i + 1, what: names[steps[i].kind] }), "aria-invalid": (steps.length > 1 && empty === i + 1) || undefined, "aria-describedby": [hint && `step-hint-${i}`, empty === i + 1 && "script-why"].filter(Boolean).join(" ") || undefined, spellCheck: false, autoCapitalize: "off" });
  const hint = (i: number, text: string) => <small className="note" id={`step-hint-${i}`}>{text}</small>;
  const seconds = (x: Extract<Step, { seconds: number }>, i: number, label: string) => <label className="secs"><span>{label}</span><input type="number" aria-label={`${t("Step {n}: {what}", { n: i + 1, what: names[x.kind] })}, ${t("seconds")}`} min={0} max={MAX_SECONDS} value={x.seconds} onChange={(e) => put(i, { ...x, seconds: Number(e.target.value) })} />{t("seconds")}</label>;
  return <div className="recipe" ref={box}>
    <ol role="list">{steps.map((x, i) => <li key={i} tabIndex={-1} aria-label={t("Step {n}: {what}", { n: i + 1, what: names[x.kind] })}>
      <div className="head"><b>{steps.length > 1 && `${i + 1}. `}{names[x.kind]}</b>{steps.length > 1 && <>
        <button data-move="up" aria-label={t("Move step {n} up", { n: i + 1 })} title={t("Move up")} disabled={!i} onClick={() => move(i, -1)}>↑</button><button data-move="down" aria-label={t("Move step {n} down", { n: i + 1 })} title={t("Move down")} disabled={i === steps.length - 1} onClick={() => move(i, 1)}>↓</button>
        <button aria-label={t("Remove step {n}", { n: i + 1 })} title={t("Remove")} onClick={() => remove(i)}><Icon name="close" /></button></>}</div>
      {x.kind === "commands" ? <><textarea data-area={i ? undefined : ""} className="mono" {...field(i, !i)} rows={Math.min(14, Math.max(i ? 2 : 5, x.text.split("\n").length + 1))} value={x.text} placeholder={t("One on each line, such as {a}", { a: "show version" })} onChange={(e) => put(i, { ...x, text: e.target.value })} />{!i && hint(i, t("Write one command on each line, as you would in the terminal. GeekTerm waits for the answer to each, and stops if a change is refused. If the last one asks something, add a step that answers."))}</>
        : x.kind === "wait" ? <><input className="mono" {...field(i)} value={x.text} onChange={(e) => put(i, { ...x, text: e.target.value })} />{seconds(x, i, t("for at most"))}</>
        : x.kind === "pause" ? seconds(x, i, t("for"))
        : x.kind === "answer" ? <><input className="mono" {...field(i, true)} value={x.text} onChange={(e) => put(i, { ...x, text: e.target.value })} />{hint(i, t("GeekTerm waits for the question first. Do not write a password here: choose “{step}”.", { step: names.password }))}</>
        : x.kind === "key" ? <><input className="mono one" {...field(i, true)} maxLength={1} value={x.text} onChange={(e) => put(i, { ...x, text: e.target.value })} />{hint(i, t("For questions such as [confirm] or (y/n)."))}</>
        : hint(i, t("When the equipment asks for a password, it gets the one that is saved for the session."))}</li>)}</ol>
    <label className="check"><input type="checkbox" checked={plan.save} onChange={(e) => change({ ...plan, save: e.target.checked })} />{t("Save the answers in a file")}</label>
    <button className="add" aria-haspopup="menu" onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); setMenu({ x: r.left, y: r.bottom + 2, items: (Object.keys(names) as Step["kind"][]).map((k) => ({ label: names[k], run: () => add(k) })) }); }}>{t("Add a step…")}</button>
    {menu && <ContextMenu at={menu} onClose={() => setMenu(null)} />}
  </div>;
}
