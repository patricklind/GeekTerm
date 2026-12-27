// Scripts: a list, an editor and what each run printed.
import { Clipboard, Events } from "@wailsio/runtime";
import { useEffect, useRef, useState } from "react";
import { api, message, type Script, type ScriptEvent } from "./api";
import { t, terr } from "./i18n";
import { isRisky } from "./logic";
import { Icon, Modal } from "./ui";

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

const EXAMPLE = `# ${"show version"}\nout = run("show version")\nprint(out)\nsave(session.name + "_" + now() + ".txt", out)\n`;
const none: Script = { id: "", name: "", source: "" };
let taping = ""; // the terminal that is being recorded
// What is being written is kept while the panel is closed.
let kept: { at: Script; name: string; source: string } | null = null;

export function ScriptsPanel({ runs, clear, terms, now, show, started, onClose }: { runs: Run[]; clear: () => void; terms: { run: string; title: string }[]; now: string; show: (term: string) => void; started: () => void; onClose: () => void }) {
  const [list, setList] = useState<Script[]>([]), [at, setAt] = useState<Script>(kept?.at ?? none), [name, setName] = useState(kept?.name ?? ""), [source, setSource] = useState(kept?.source ?? EXAMPLE);
  const [every, setEvery] = useState(false), [ask, setAsk] = useState<{ title: string; submit: string; danger: boolean; body: string; run: () => Promise<void> | void } | null>(null), [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  // A terminal's name goes with it when it is closed, but not from its result.
  const titles = useRef<Record<string, string>>({});
  for (const x of terms) titles.current[x.run] = x.title;
  const dirty = name !== at.name || source !== (at.id ? at.source : EXAMPLE);
  const [tape, setTape] = useState(taping);
  const record = (on: string) => { taping = on; setTape(on); };
  const state = useRef({ at, name, source });
  state.current = { at, name, source };
  const load = () => api.scripts().then((l) => { setList(l); return l; });
  const open = (x: Script) => { setAt(x); setName(x.name); setSource(x.id ? x.source : EXAMPLE); setErr(""); };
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
  const save = async () => {
    const x = await api.saveScript({ id: at.id, name, source }, at.source);
    setAt(x);
    setName(x.name);
    setSource(x.source);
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
    const risky = isRisky(x.source.replace(/["'()\\]/g, "\n"));
    if (to.length < 2 && !risky) return go();
    setAsk({ title: to.length < 2 ? t("Run “{name}” in {to}?", { name: x.name, to: titles.current[to[0]] }) : t("Run “{name}” in {n} terminals?", { name: x.name, n: to.length }), submit: t("Run"), danger: risky,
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
    const use = () => { setAt(none); setName(""); setSource(got); };
    if (dirty) setAsk({ title: t("Discard the changes to the script?"), submit: t("Discard"), danger: true, body: t("The recording takes its place."), run: use });
    else use();
  });
  const live = runs.filter((r) => r.state === "running");
  const states = { running: t("Running"), done: t("Finished"), failed: t("Failed"), stopped: t("Stopped") };
  const help: [string, string][] = [['run("show version", timeout=60)', t("sends a command, turns the pages and gives the answer")], ['send("conf t\\n")', t("types a text; {n} is Enter", { n: "\\n" })], ['wait(["#", ">"], timeout=30)', t("waits for one of the texts; gives None if it does not come")],
    ["send_password()", t("answers a question for a password from the session's credentials")], ['find(r"^(\\S+) +up", text)', t("finds every match of a pattern")], ['save("name.txt", text)', t("saves a file in GeekTerm's own folder")], ["print(text)", t("shows a text here")], ["sleep(2)", t("waits")], ["now()", t("date and time for a file name")], ["session.name, session.host", t("the name and address of the session")]];
  return (
    <aside className="files scripts" aria-label={t("Scripts")}>
      <header><strong>{t("Scripts")}</strong><button aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button></header>
      <div className="where"><select aria-label={t("Script")} value={at.id} onChange={(e) => pick(e.target.value)}><option value="">{t("New script")}</option>{list.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}</select>
        <button disabled={!at.id} onClick={() => setAsk({ title: t("Delete the script “{name}”?", { name: at.name }), submit: t("Delete"), danger: true, body: t("This cannot be undone."), run: async () => { await api.deleteScript(at.id); open(none); await load(); } })}>{t("Delete")}</button></div>
      <div className="where"><input aria-label={t("Name")} placeholder={t("Name")} maxLength={64} value={name} spellCheck={false} onChange={(e) => setName(e.target.value)} /><button disabled={!dirty || !name.trim() || busy} onClick={() => void guard(async () => { await save(); })}>{t("Save")}</button></div>
      <div className="acts">{tape ? <><b className="rec" role="status">● {t("Recording {name}", { name: titles.current[tape] ?? "" })}</b><button className="primary" disabled={busy} onClick={() => void finish()}>{t("Stop recording")}</button></>
        : <button disabled={!now || busy} title={t("Do it once in the terminal, and get a script that does the same. Passwords are not recorded, but what you write in a command is.")} onClick={() => void begin()}>{t("Record")}</button>}</div>
      <textarea data-area="" className="mono" aria-label={t("Script")} value={source} spellCheck={false} autoCapitalize="off" onKeyDown={tab} onChange={(e) => setSource(e.target.value)} />
      {err && <p className="error" role="alert">{err.split("\n").map((l, i) => <span key={i}>{l}<br /></span>)}</p>}
      <div className="where"><select aria-label={t("Run in")} value={every ? "all" : ""} onChange={(e) => setEvery(e.target.value === "all")}><option value="">{t("This terminal")}</option><option value="all">{t("All connected terminals ({n})", { n: terms.length })}</option></select>
        <button className="primary" disabled={busy || !to.length || !name.trim()} title={dirty ? t("It is saved first, and then it runs.") : undefined} onClick={() => void start()}>{t("Run")}</button></div>
      <details><summary>{t("What a script can do")}</summary>
        <p className="note">{t("They are written in Starlark, which looks like Python. They cannot open files, start programs or use the network.")} {t("Typing in the terminal stops the script.")}</p>
        <p className="note">{t("Scripts are saved unprotected on this computer. Do not write passwords in them; use {f}.", { f: "send_password()" })}</p>
        <dl>{help.map(([a, b]) => <div key={a}><dt><code>{a}</code></dt><dd>{b}</dd></div>)}</dl></details>
      {runs.length > 0 && <div className="acts"><b>{t("Results")}</b>{live.length > 1 && <button onClick={() => void api.stopScripts(live.map((r) => r.run))}>{t("Stop all")}</button>}<button disabled={live.length === runs.length} onClick={clear}>{t("Clear results")}</button></div>}
      <ul className="runs">{runs.map((r) => <li key={r.run}><div className="head"><span><b>{r.name}</b> · {titles.current[r.term] ?? "–"} · {states[r.state]}</span>
        {terms.some((x) => x.run === r.term) && <button onClick={() => show(r.term)}>{t("Show")}</button>}{r.text && <button aria-label={t("Copy output")} onClick={() => void Clipboard.SetText(r.text)}>{t("Copy")}</button>}{r.state === "running" && <button onClick={() => void api.stopScripts([r.run])}>{t("Stop")}</button>}</div>
        {r.error && r.state !== "running" && <p className={r.state === "failed" ? "error" : "note"} role="status">{terr(r.error)}</p>}{r.text && <pre tabIndex={0}>{r.text}{r.cut && `\n${t("The output is cut off here.")}`}</pre>}</li>)}</ul>
      {ask && <Modal key={ask.title} title={ask.title} submit={ask.submit} danger={ask.danger} onClose={() => setAsk(null)} onSubmit={async () => { await ask.run(); setAsk(null); }}>{ask.body.split("\n").map((l, i) => <p key={i} className={ask.danger && i === 0 ? "error" : "note"}>{l}</p>)}</Modal>}
    </aside>
  );
}
