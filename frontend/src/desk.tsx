// The workspace: named layouts, the list of open terminals, keys and the scratchpad.
import { useEffect, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { api, message, type KeyMap, type NamedLayout } from "./api";
import { has, offFor } from "./features";
import { t } from "./i18n";
import { keyOf, keyText, layoutSize, mappable, matches, type Status } from "./logic";
import { given, joinEnter, splitEnter, takenBy } from "./shortcuts";
import type { State } from "./term";
import { Icon, Modal, Row, statusText } from "./ui";

// ---- named layouts ----
export function LayoutsDialog({ now, open, onClose }: { now: string; open: (layout: string, connect: boolean) => void; onClose: () => void }) {
  const [list, setList] = useState<NamedLayout[] | null>(null), [name, setName] = useState(""), [saving, setSaving] = useState(false), [drop, setDrop] = useState(""), [err, setErr] = useState("");
  const load = () => api.layouts().then(setList, (e) => { setList([]); setErr(message(e)); });
  useEffect(() => { void load(); }, []);
  const same = (list ?? []).some((x) => x.name.toLowerCase() === name.trim().toLowerCase());
  if (drop) return (
    <Modal key="drop" title={t("Delete the layout “{name}”?", { name: drop })} submit={t("Delete")} danger onClose={() => setDrop("")} onSubmit={async () => { await api.deleteLayout(drop); await load(); setDrop(""); }}>
      <p>{t("This cannot be undone.")}</p>
    </Modal>
  );
  if (saving) return (
    <Modal key="save" title={t("Save the tabs in this window")} submit={same ? t("Replace") : t("Save")} danger={same} disabled={!name.trim()} onClose={() => setSaving(false)} onSubmit={async () => { await api.keepLayout({ name, layout: now }, same); await load(); setSaving(false); }}>
      <Row label={t("Name")} hint={same ? t("A layout with this name is replaced.") : undefined}><input data-first="" required maxLength={64} value={name} onChange={(e) => setName(e.target.value)} /></Row>
      <p className="note">{t("Tabs, panes and which sessions they show are saved, but nothing that was typed or shown in them.")}</p>
    </Modal>
  );
  const go = (x: NamedLayout, connect: boolean) => { onClose(); open(x.layout, connect); };
  return (
    <Modal key="list" title={t("Layouts")} wide onClose={onClose}>
      {err && <p className="error" role="alert">{err}</p>}
      {list?.length === 0 && <p className="note">{t("Save the tabs you use together, and open them all at once.")}</p>}
      <ul className="list keys">{list?.map((x) => <li key={x.name}><span><b>{x.name}</b><small>{layoutSize(x.layout) === 1 ? t("1 terminal") : t("{n} terminals", { n: layoutSize(x.layout) })}</small></span>
        <div><button type="button" aria-label={`${t("Open and connect")}: ${x.name}`} onClick={() => go(x, true)}>{t("Open and connect")}</button><button type="button" aria-label={`${t("Open without connecting")}: ${x.name}`} onClick={() => go(x, false)}>{t("Open without connecting")}</button><button type="button" aria-label={`${t("Delete")}: ${x.name}`} onClick={() => setDrop(x.name)}>{t("Delete")}</button></div></li>)}</ul>
      <button type="button" disabled={!now || !list} onClick={() => { setErr(""); setName(""); setSaving(true); }}>{t("Save this window…")}</button>
    </Modal>
  );
}

// ---- open terminals ----
export interface OpenPane { id: string; title: string; detail: string; state: State; again: boolean; status: Status }
export type Act = "connect" | "disconnect" | "close";
export function OpenDialog({ panes: given, show, act, onClose }: { panes: OpenPane[]; show: (id: string) => void; act: (a: Act, ids: string[]) => void; onClose: () => void }) {
  const [q, setQ] = useState(""), [only, setOnly] = useState<"" | State>(""), [picked, setPicked] = useState<Set<string>>(new Set());
  const [step, setStep] = useState<{ a: Act; ids: string[] } | null>(null);
  // Those with the same name get a number, or nobody could tell them apart.
  const panes = given.map((p, i) => ({ ...p, title: given.some((x) => x !== p && x.title === p.title) ? `${p.title} (${given.slice(0, i + 1).filter((x) => x.title === p.title).length})` : p.title }));
  const up = (p: OpenPane) => p.state !== "closed" || p.again;
  const names = { connecting: t("Connecting"), connected: t("Connected"), closed: t("Disconnected") };
  const text = (p: OpenPane) => statusText()[p.status];
  const seen = panes.filter((p) => (!only || p.state === only) && matches(q, `${p.title} ${p.detail}`));
  // Only what is in sight is acted on, so a filter never hides what happens.
  const chosen = seen.filter((p) => picked.has(p.id));
  const all = seen.length > 0 && chosen.length === seen.length;
  const flip = (id: string) => setPicked((s) => { const n = new Set(s); if (!n.delete(id)) n.add(id); return n; });
  const start = (a: Act) => {
    const ids = chosen.filter((p) => (a === "connect" ? p.state === "closed" : a === "disconnect" ? up(p) : true)).map((p) => p.id);
    if (a === "connect" || !chosen.some((p) => p.state === "connected")) act(a, ids);
    else setStep({ a, ids });
  };
  if (step) return (
    <Modal key="ask" title={step.a === "close" ? (step.ids.length === 1 ? t("Close 1 terminal?") : t("Close {n} terminals?", { n: step.ids.length })) : step.ids.length === 1 ? t("Disconnect 1 terminal?") : t("Disconnect {n} terminals?", { n: step.ids.length })} submit={step.a === "close" ? t("Close") : t("Disconnect")} danger onClose={() => setStep(null)} onSubmit={() => { act(step.a, step.ids); setStep(null); }}>
      <p>{t("The connections will be dropped.")}</p><p className="note">{panes.filter((p) => step.ids.includes(p.id)).map((p) => p.title).join(", ")}</p>
    </Modal>
  );
  return (
    <Modal key="list" title={t("Open terminals")} wide onClose={onClose}>
      <div className="split"><input data-first="" type="search" aria-label={t("Filter")} placeholder={t("Filter")} value={q} spellCheck={false} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); if (seen[0]) show(seen[0].id); } }} />
        <select aria-label={t("Status")} value={only} onChange={(e) => setOnly(e.target.value as "" | State)}><option value="">{t("All")}</option>{(["connected", "connecting", "closed"] as const).map((s) => <option key={s} value={s}>{names[s]}</option>)}</select></div>
      <label className="pickall"><input type="checkbox" aria-label={t("Choose all")} disabled={!seen.length} checked={all} ref={(el) => { if (el) el.indeterminate = chosen.length > 0 && !all; }} onChange={() => setPicked(new Set(all ? [] : seen.map((p) => p.id)))} /> {t("Choose all")} · {t("{n} of {m} chosen", { n: chosen.length, m: seen.length })}</label>
      <ul className="list open">{seen.map((p) => <li key={p.id}><input type="checkbox" aria-label={`${p.title}, ${text(p)}`} checked={picked.has(p.id)} onChange={() => flip(p.id)} />
        <i className={`dot ${p.status}`} role="img" aria-label={text(p)} /><span><b>{p.title}</b>{p.detail && p.detail !== p.title && <small>{p.detail}</small>}{p.status !== "connected" && <small>{text(p)}</small>}</span>
        <button type="button" aria-label={`${t("Show")}: ${p.title}`} onClick={() => show(p.id)}>{t("Show")}</button></li>)}</ul>
      <div className="acts"><button type="button" disabled={!chosen.some((p) => p.state === "closed")} onClick={() => start("connect")}>{t("Connect")}</button>
        <button type="button" disabled={!chosen.some(up)} onClick={() => start("disconnect")}>{t("Disconnect")}</button>
        <button type="button" disabled={!chosen.length} onClick={() => start("close")}>{t("Close")}</button></div>
    </Modal>
  );
}

// ---- keys ----
export const ACTIONS: [string, string][] = [["copy", "Copy"], ["paste", "Paste"], ["find", "Find"], ["clear", "Clear screen and history"], ["reconnect", "Reconnect"], ["disconnect", "Disconnect"], ["break", "Send Break"], ["log", "Start or stop log"], ["log-pause", "Pause or resume log"],
  ["files", "Files"], ["scratchpad", "Scratchpad"], ["scripts", "Scripts"], ["configs", "Configurations"], ["network", "Network tools"], ["measure", "Ping graph, MTR and iperf3"], ["update", "Look for a new version"], ["report", "Report a bug"], ["command-bar", "Command line"], ["split-right", "Split right"], ["split-down", "Split down"], ["next-pane", "Next pane"], ["pane-alone", "Show the terminal alone, or all"], ["pane-left", "Move the terminal left"], ["pane-right", "Move the terminal right"], ["pane-up", "Move the terminal up"], ["pane-down", "Move the terminal down"], ["pane-tab", "Move the terminal to a tab of its own"], ["pane-window", "Move the terminal to a window of its own"], ["wider", "Make the terminal wider"], ["narrower", "Make the terminal narrower"], ["taller", "Make the terminal taller"], ["shorter", "Make the terminal shorter"], ["arrange-grid", "Arrange the terminals as a grid"], ["arrange-row", "Arrange the terminals side by side"], ["arrange-col", "Arrange the terminals on top of each other"], ["undo-move", "Undo the move of a terminal"], ["panel-side", "Move the panel to the other side"], ["next-area", "Next area"], ["edit-session", "Edit this session"], ["settings", "Settings"], ["palette", "Command palette"], ["next-tab", "Next tab"], ["prev-tab", "Previous tab"], ["tab-left", "Move tab left"], ["tab-right", "Move tab right"],
  ["sidebar", "Toggle session list"], ["search", "Search sessions"], ["open-list", "Open terminals"], ["layouts", "Layouts"], ["quick", "Quick connect"], ["local", "Local terminal"], ["new-session", "New session"], ["lock", "Lock GeekTerm"], ["data", "Data on this computer"], ["sync", "Synchronise with other computers"], ["welcome", "First steps"]];
export const isAction = (a: string) => ACTIONS.some(([x]) => x === a);

/** What the key of a session or folder can do besides. */
export const SCRIPT = "run-script", USUAL = "as-usual";

const LABELS: Record<string, string> = Object.fromEntries([...ACTIONS, ["zoom-in", "Larger text"], ["zoom-out", "Smaller text"], ["close", "Close terminal"]]);
const taken = (key: string) => { const a = takenBy(key); return a && t("{key} is already used for {action}", { key: keyText(key), action: t(LABELS[a] ?? a) }); };

/** What a key types, with a box for the Enter at the end. */
function KeyWords({ value, set }: { value: string; set: (text: string) => void }) {
  const [own, setOwn] = useState(() => splitEnter(value)), now = joinEnter(own) === value ? own : splitEnter(value);
  const put = (x: typeof own) => { setOwn(x); set(joinEnter(x)); };
  return <>
    <input className="mono" style={{ flex: "1 1 120px", width: 0 }} required={!now.enter} maxLength={3990} aria-label={t("Text")} value={now.body} spellCheck={false} autoCapitalize="off" onChange={(e) => put({ ...now, body: e.target.value })} />
    <label style={{ order: 1, flex: "1 0 100%", display: "flex", gap: 8, alignItems: "center" }}><input type="checkbox" checked={now.enter} onChange={(e) => put({ ...now, enter: e.target.checked })} />{t("Press Enter afterwards")}</label>
  </>;
}

/** The list of keys, of the program or of a session or folder (own). */
export function KeyList({ list, set, own }: { list: KeyMap[]; set: (l: KeyMap[]) => void; own?: boolean }) {
  const [scripts, setScripts] = useState<string[]>([]), [no, setNo] = useState("");
  useEffect(() => { api.scripts().then((l) => setScripts(l.map((x) => x.name)), () => {}); }, []);
  const up = (i: number, p: Partial<KeyMap>) => set(list.map((x, k) => (k === i ? { ...x, ...p } : x)));
  const press = (e: React.KeyboardEvent<HTMLInputElement>, i: number) => {
    const key = keyOf(e.nativeEvent);
    // Tab and Escape keep their use in the dialog.
    if (!key || !mappable(key)) { if (!["Tab", "Escape", "Enter"].includes(e.key)) e.preventDefault(); return; }
    e.preventDefault();
    const why = taken(key);
    setNo(why);
    if (!why) up(i, { key });
  };
  const twice = (k: string) => k !== "" && list.filter((x) => x.key === k).length > 1;
  return <>
    <ul className="list rules">{list.map((x, i) => <li key={i} style={{ flexWrap: "wrap" }}>
      <input className="key" required aria-label={t("Key")} placeholder={t("Press keys")} value={keyText(x.key)} onChange={() => {}} onKeyDown={(e) => press(e, i)} ref={(el) => el?.setCustomValidity(twice(x.key) ? t("The same key is used twice") : "")} />
      <select aria-label={t("What it does")} value={x.menu} onChange={(e) => up(i, { menu: e.target.value, ...((e.target.value === SCRIPT) !== (x.menu === SCRIPT) && { text: "" }) })}><option value="">{t("Send text")}</option>{(has("scripts") || x.menu === SCRIPT) && <option value={SCRIPT}>{t("Run a script")}{!has("scripts") && ` (${t("turned off")})`}</option>}{own && <option value={USUAL}>{t("As usual")}</option>}{ACTIONS.filter(([v]) => v === x.menu || !offFor(v)).map(([v, n]) => <option key={v} value={v}>{t(n)}{offFor(v) && ` (${t("turned off")})`}</option>)}</select>
      {x.menu === SCRIPT ? <select className="wide" required aria-label={t("Script")} value={x.text} onChange={(e) => up(i, { text: e.target.value })}><option value="">{t("Select…")}</option>{x.text && !scripts.includes(x.text) && <option value={x.text}>{x.text} ({t("missing")})</option>}{scripts.map((n) => <option key={n} value={n}>{n}</option>)}</select>
        : x.menu ? <span /> : <KeyWords value={x.text} set={(text) => up(i, { text })} />}
      <button type="button" aria-label={`${t("Delete")}: ${keyText(x.key)}`} onClick={() => set(list.filter((_, k) => k !== i))}><Icon name="close" /></button>
      {taken(x.key) && <small style={{ order: 2, flex: "1 0 100%" }}>{taken(x.key)}. {t("This one has no effect.")}</small>}</li>)}</ul>
    {no && <p className="error" role="alert">{no}. {t("Press other keys.")}</p>}
    <button type="button" onClick={() => set([...list, { key: "", menu: "", text: "" }])}>{t("New key")}</button>
    <details><summary>{t("Built-in shortcuts")}</summary><ul className="list">{given().map(([a, k]) => <li key={a}><span>{t(LABELS[a] ?? a)}</span><kbd>{k}</kbd></li>)}</ul></details>
    <p className="note">{t("Do not write passwords here; they would be stored unprotected.")}</p>
    <details><summary>{t("Special characters")}</summary><p className="note">{t("In a text, {r} is Enter, {t} is Tab, {e} is Esc and {b} is a backslash.", { r: "\\r", t: "\\t", e: "\\e", b: "\\\\" })}</p></details>
  </>;
}

export function MappingDialog({ initial, onClose }: { initial: KeyMap[]; onClose: () => void }) {
  const [list, setList] = useState(initial);
  return (
    <Modal title={t("Keys")} wide guard onClose={onClose} onSubmit={async () => { await api.saveKeys(list, initial); onClose(); }}>
      <p className="note">{t("Make a key in the terminal send a text or choose something in the menu. Click the first field and press the keys. Shortcuts that are already in the menu are taken first.")} {t("A session or folder can have keys of its own, which go before these.")}</p>
      <KeyList list={list} set={setList} />
    </Modal>
  );
}

// ---- scratchpad ----
let draft: string | null = null; // what could not be saved
export function Scratchpad({ can, send, onError, onClose }: { can: boolean; onError: (e: unknown) => void; send: (text: string) => void; onClose: () => void }) {
  const [text, setText] = useState(""), [ready, setReady] = useState(false), [err, setErr] = useState("");
  const now = useRef(""), saved = useRef(""), box = useRef<HTMLTextAreaElement>(null), timer = useRef(0), open = useRef(true);
  const busy = useRef(0), queue = useRef(Promise.resolve());
  const store = () => {
    const v = now.current;
    if (v === saved.current) return;
    const before = saved.current;
    saved.current = v;
    busy.current++;
    // One at a time, so that an older text never lands last.
    queue.current = queue.current.then(() => api.saveScratchpad(v)).then(() => { draft = null; setErr(""); }, (e) => {
      draft = now.current;
      if (saved.current === v) saved.current = before;
      if (open.current) setErr(message(e)); else onError(e);
    }).finally(() => { busy.current--; });
  };
  useEffect(() => {
    // Another window may have changed it; what is being typed here is kept.
    const load = () => api.scratchpad().then((v) => {
      if (!busy.current && now.current === saved.current) { now.current = saved.current = v; setText(v); }
      if (draft !== null) { now.current = draft; setText(draft); store(); }
      setReady(true);
    }, (e) => setErr(message(e)));
    open.current = true;
    void load();
    const off = Events.On("changed", (e) => { if (e.data === "scratchpad" && !busy.current && draft === null) void load(); });
    addEventListener("pagehide", store);
    return () => { off(); removeEventListener("pagehide", store); open.current = false; clearTimeout(timer.current); store(); };
  }, []);
  // Not before: a field that is still disabled cannot take the focus.
  useEffect(() => { if (ready) box.current?.focus(); }, [ready]);
  // The first change is saved at once, and those that follow together.
  const edit = (v: string) => {
    now.current = v;
    setText(v);
    if (timer.current) return;
    store();
    timer.current = window.setTimeout(() => { timer.current = 0; store(); }, 500);
  };
  const pick = () => {
    const b = box.current!, a = b.selectionStart, z = b.selectionEnd;
    if (a !== z) return send(text.slice(a, z));
    const from = text.lastIndexOf("\n", a - 1) + 1, to = text.indexOf("\n", a);
    send(text.slice(from, to < 0 ? undefined : to));
  };
  return (
    <aside className="files pad" aria-label={t("Scratchpad")}>
      <header><strong>{t("Scratchpad")}</strong><button disabled={!can || !text} title={t("Pastes the selected text, or the line with the cursor")} onClick={pick}>{t("Paste in terminal")}</button><button aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button></header>
      {err && <p className="error" role="alert">{err}</p>}
      <textarea ref={box} data-area="" className="mono" aria-label={t("Scratchpad")} disabled={!ready} value={text} spellCheck={false} onChange={(e) => edit(e.target.value)} onBlur={store} />
      <p className="note">{t("Saved as you type, unprotected on this computer. Do not write passwords here.")}</p>
    </aside>
  );
}
