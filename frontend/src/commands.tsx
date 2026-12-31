// The command line, saved commands and highlighting rules.
import { useEffect, useRef, useState } from "react";
import { api, message, type Colour, type Command, type Highlight, type Preferences } from "./api";
import { t } from "./i18n";
import { textOf } from "./highlight";
import { literal, variables } from "./logic";
import { ContextMenu, Icon, Modal, Row, type MenuAt } from "./ui";

export type Scope = "pane" | "tab" | "all";
/** Some come with the kind of equipment, and are not saved. */
export type Offer = Command & { gear?: boolean };
/** In the order of their first command. */
export const commandFolders = (l: Command[]) => [...new Set(l.map((c) => c.folder).filter(Boolean))];

export function CommandBar({ commands, count, send, saved, edit, back, onClose }: { saved: (c: Command, scope: Scope) => void; commands: Command[]; count: (s: Scope) => number; /** sent is told when it is on its way, and whether it may be kept here. */ send: (text: string, ask: boolean, scope: Scope, sent: (keep: boolean) => void) => void; edit?: () => void; /** Gives the keyboard to the terminal. */ back: () => void; onClose: () => void }) {
  const [text, setText] = useState(""), [scope, setScope] = useState<Scope>("pane");
  // Kept in memory only: a password typed here by mistake must not be saved.
  const history = useRef<string[]>([]), at = useRef(0), input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current!.focus(), []);
  const off = !count(scope), [menu, setMenu] = useState<MenuAt | null>(null);
  const choose = (c: Command) => { input.current!.focus(); saved(c, scope); };
  const drop = (e: React.MouseEvent, name: string) => {
    const r = e.currentTarget.getBoundingClientRect();
    setMenu({ x: r.left, y: r.top, items: commands.filter((c) => c.folder === name).map((c) => ({ label: c.name, run: () => choose(c) })) });
  };
  // What is not sent, or not sent yet, stays in the field.
  const go = (all = text, ask = false) => {
    if (!off || ask) send(all, ask, scope, (keep) => {
      if (keep && all && !/[\r\n]/.test(all) && history.current.at(-1) !== all) history.current.push(all);
      at.current = history.current.length;
      setText("");
    });
  };
  // The field has one line and would join several into one command.
  const paste = (e: React.ClipboardEvent<HTMLInputElement>) => {
    const more = e.clipboardData.getData("text/plain").replace(/[\r\n]+$/, "");
    if (!/[\r\n]/.test(more)) return;
    e.preventDefault();
    const { selectionStart: a, selectionEnd: z } = e.currentTarget;
    go(text.slice(0, a ?? text.length) + more + text.slice(z ?? text.length), true);
  };
  const key = (e: React.KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return; // the keys belong to what is being written
    const step = e.key === "ArrowUp" ? -1 : e.key === "ArrowDown" ? 1 : 0;
    if (e.key === "Enter") { e.preventDefault(); go(); }
    if (e.key === "Escape") { e.preventDefault(); back(); }
    if (!step) return;
    e.preventDefault();
    at.current = Math.min(history.current.length, Math.max(0, at.current + step));
    setText(history.current[at.current] ?? "");
  };
  return (
    <div className="cmdbar" role="region" aria-label={t("Command line")}>
      <select aria-label={t("Send to")} value={scope} onChange={(e) => setScope(e.target.value as Scope)}>
        <option value="pane">{t("This terminal")}</option><option value="tab">{t("All in this tab")} ({count("tab")})</option><option value="all">{t("All open terminals")} ({count("all")})</option>
      </select>
      <input ref={input} className="mono" value={text} aria-label={t("Command")} placeholder={t("Command")} spellCheck={false} autoCapitalize="off" autoComplete="off" onChange={(e) => setText(e.target.value)} onKeyDown={key} onPaste={paste} />
      <button disabled={off} onClick={() => { input.current!.focus(); go(); }}>{t("Send")}</button>
      <div className="buttons">{commandFolders(commands).map((n) => <button key={`f${n}`} disabled={off} aria-haspopup="menu" onClick={(e) => drop(e, n)}><Icon name="folder" />{n}</button>)}{commands.map((c, i) => !c.folder && <button key={i} disabled={off} title={c.text} onClick={() => choose(c)}>{c.name}</button>)}</div>
      {menu && <ContextMenu at={menu} onClose={() => setMenu(null)} />}
      {edit && <button onClick={edit}>{t("Edit…")}</button>}
      <button aria-label={t("Close")} onClick={onClose}><Icon name="close" /></button>
    </div>
  );
}

// The values used last, until GeekTerm quits.
const last: Record<string, string> = {};
export function FillDialog({ command, go, onClose }: { command: Command; go: (values: Record<string, string>) => void; onClose: () => void }) {
  const names = variables(command.text), [v, setV] = useState<Record<string, string>>(() => Object.fromEntries(names.map((n) => [n, last[n] ?? ""])));
  return (
    <Modal title={command.name} submit={t("Continue")} onClose={onClose} onSubmit={() => { Object.assign(last, v); go(v); }}>
      <pre>{command.text}</pre>
      {names.map((n, i) => <Row key={n} label={n}><input data-first={i ? undefined : ""} className="mono" required maxLength={1000} value={v[n]} spellCheck={false} autoCapitalize="off" autoComplete="off" onFocus={(e) => e.target.select()} onChange={(e) => setV({ ...v, [n]: e.target.value })} /></Row>)}
    </Modal>
  );
}

function Move({ list, i, name, set }: { list: unknown[]; i: number; name: string; set: (l: never[]) => unknown }) {
  // The focus follows the item, so that the same key moves it again.
  const swap = async (e: React.MouseEvent, k: number) => {
    const ul = e.currentTarget.closest("ul")!, up = k < i, l = [...list];
    [l[i], l[k]] = [l[k], l[i]];
    await set(l as never[]);
    setTimeout(() => {
      const [a, b] = ul.children[k]?.querySelectorAll<HTMLButtonElement>("[data-move]") ?? [];
      (up ? (a?.disabled ? b : a) : (b?.disabled ? a : b))?.focus();
    });
  };
  return <><button type="button" data-move="" aria-label={`${t("Move up")}: ${name}`} disabled={i === 0} onClick={(e) => void swap(e, i - 1)}>↑</button><button type="button" data-move="" aria-label={`${t("Move down")}: ${name}`} disabled={i === list.length - 1} onClick={(e) => void swap(e, i + 1)}>↓</button></>;
}

export function CommandsDialog({ initial, onClose }: { initial: Command[]; onClose: () => void }) {
  const [list, setList] = useState(initial), [at, setAt] = useState(-1), [c, setC] = useState<Command | null>(null), [drop, setDrop] = useState(-1), [err, setErr] = useState("");
  const store = async (l: Command[]) => { await api.saveCommands(l); setList(l); setErr(""); };
  const quick = (l: Command[]) => store(l).catch((e) => setErr(message(e)));
  if (drop >= 0) return (
    <Modal key="drop" title={t("Delete the command “{name}”?", { name: list[drop].name })} submit={t("Delete")} danger onClose={() => setDrop(-1)} onSubmit={async () => { await store(list.filter((_, k) => k !== drop)); setDrop(-1); }}>
      <p>{t("This cannot be undone.")}</p>
    </Modal>
  );
  if (c) return (
    <Modal key="edit" title={at < 0 ? t("New command") : t("Edit command")} wide onClose={() => setC(null)} onSubmit={async () => { await store(at < 0 ? [...list, c] : list.map((x, i) => (i === at ? c : x))); setC(null); }}>
      <Row label={t("Name")}><input data-first="" required maxLength={64} value={c.name} onChange={(e) => setC({ ...c, name: e.target.value })} /></Row>
      <Row label={t("Folder")} hint={t("Commands with the same folder share one button. Leave it empty for a button of its own.")}><input maxLength={64} list="command-folders" value={c.folder} spellCheck={false} onChange={(e) => setC({ ...c, folder: e.target.value })} /></Row>
      <datalist id="command-folders">{commandFolders(list).map((n) => <option key={n} value={n} />)}</datalist>
      <Row label={t("Command")} hint={`${t("One command per line. Do not write passwords here; they would be stored unprotected.")} ${t("{a} asks for a value each time. {b} and {c} are the terminal's own.", { a: "{{vlan}}", b: "{{session}}", c: "{{host}}" })}`}><textarea required rows={5} className="mono" value={c.text} spellCheck={false} onChange={(e) => setC({ ...c, text: e.target.value })} /></Row>
      <Row label={t("Press Enter afterwards")}><input type="checkbox" checked={c.enter} onChange={(e) => setC({ ...c, enter: e.target.checked })} /></Row>
      <Row label={t("Always ask first")} hint={t("GeekTerm also asks before common commands that restart or delete, and before sending to several terminals.")}><input type="checkbox" checked={c.confirm} onChange={(e) => setC({ ...c, confirm: e.target.checked })} /></Row>
    </Modal>
  );
  return (
    <Modal key="list" title={t("Saved commands")} wide onClose={onClose}>
      {err && <p className="error" role="alert">{err}</p>}
      {!list.length && <p className="note">{t("Saved commands are shown as buttons in the command line.")}</p>}
      <ul className="list">{list.map((x, i) => <li key={i}><span><b>{x.folder && <span className="note">{x.folder} / </span>}{x.name}</b><small className="mono clip">{x.text}</small></span><Move list={list} i={i} name={x.name} set={quick} />
        <button type="button" aria-label={`${t("Edit…")}: ${x.name}`} onClick={() => { setAt(i); setC(x); }}>{t("Edit…")}</button><button type="button" aria-label={`${t("Delete")}: ${x.name}`} onClick={() => setDrop(i)}>{t("Delete")}</button></li>)}</ul>
      <button type="button" onClick={() => { setAt(-1); setC({ name: "", text: "", enter: true, confirm: false, folder: "" }); }}>{t("New command")}</button>
    </Modal>
  );
}

/** As many as the program stores. */
export const MAX_RULES = 100;
const COLOURS: [Colour, string][] = [["red", "Red"], ["yellow", "Yellow"], ["green", "Green"], ["cyan", "Cyan"], ["blue", "Blue"], ["magenta", "Magenta"]];
const broken = (p: string) => { try { new RegExp(p); return ""; } catch { return t("Not a valid regular expression"); } };

/** What is saved. A pattern that was only looked at as a text is still that pattern. */
export const patternOf = (h: { text: string | null; pattern: string }) => (h.text === null || h.text === (textOf(h.pattern) ?? h.pattern) ? h.pattern : literal(h.text));

/** What the rules that come with GeekTerm find, in words. They are as in internal/app/services.go. */
export const FINDS: Record<string, string> = {
  [String.raw`\b(administratively down|errors?|fail(ed|ure|s)?|down|denied|critical|err-disabled|notconnect|invalid|unreachable|timed out)\b`]: "Faults, such as “error”, “failed” and “down”",
  [String.raw`\b(warnings?|disabled|deprecated|flapping)\b`]: "Warnings, such as “warning” and “disabled”",
  [String.raw`\b(up|ok|connected|established|success(ful)?|enabled)\b`]: "What works, such as “up”, “ok” and “connected”",
  [String.raw`\b(\d{1,3}\.){3}\d{1,3}(/\d{1,2})?\b`]: "IP addresses",
  [String.raw`\b(GigabitEthernet|TenGigabitEthernet|TenGigE|FastEthernet|HundredGigE|Ethernet|Port-channel|Loopback|Vlan|Gi|Te|Fa|Eth|Po|Lo|Vl|[gx]e-|ae)\d+([/.:]\d+)*\b`]: "Names of interfaces, such as GigabitEthernet",
};

export function HighlightDialog({ prefs, onClose }: { prefs: Preferences; onClose: () => void }) {
  // A text is saved as the pattern that finds just that, which older versions know too.
  const [on, setOn] = useState(prefs.highlight), [list, setList] = useState<(Highlight & { text: string | null })[]>(() => prefs.highlights.map((h) => ({ ...h, text: textOf(h.pattern) })));
  const up = (i: number, p: Partial<Highlight & { text: string | null }>) => setList(list.map((x, k) => (k === i ? { ...x, ...p } : x)));
  return (
    <Modal title={t("Highlighting")} wide guard onClose={onClose} onSubmit={async () => { await api.changePreferences({ highlight: on, highlights: list.map(({ text, ...h }) => ({ ...h, pattern: patternOf({ ...h, text }) })) }); onClose(); }}>
      <Row label={t("Colour words in terminals")}><input data-first="" type="checkbox" checked={on} onChange={(e) => setOn(e.target.checked)} /></Row>
      <p className="note">{t("Write the word or text to colour. The first rule that matches decides the colour.")}</p>
      <ul className="list rules">{list.map((h, i) => { const finds = h.text === null && FINDS[h.pattern] ? t(FINDS[h.pattern]) : "", name = finds || (h.text ?? h.pattern); return <li key={i} style={{ flexWrap: "wrap" }}>
        {finds && <b style={{ flex: "1 0 100%" }}>{finds}</b>}
        <input className="mono" style={{ flex: "1 1 150px", width: 0 }} required aria-label={finds || (h.text === null ? t("Pattern") : t("Text"))} value={h.text ?? h.pattern} spellCheck={false} ref={(el) => el?.setCustomValidity(h.text === null ? broken(h.pattern) : "")} onChange={(e) => up(i, h.text === null ? { pattern: e.target.value } : { text: e.target.value })} />
        <select style={{ width: 170 }} aria-label={t("What is written")} value={h.text === null ? "pattern" : "text"} onChange={(e) => up(i, e.target.value === "text" ? { text: textOf(h.pattern) ?? h.pattern } : { text: null, pattern: patternOf(h) })}><option value="text">{t("Text")}</option><option value="pattern">{t("Pattern (advanced)")}</option></select>
        <select style={{ width: 100 }} aria-label={t("Colour")} value={h.color} onChange={(e) => up(i, { color: e.target.value as Colour })}>{COLOURS.map(([v, n]) => <option key={v} value={v}>{t(n)}</option>)}</select>
        <button type="button" aria-pressed={h.case} title={t("Match case")} aria-label={t("Match case")} onClick={() => up(i, { case: !h.case })}>Aa</button>
        <Move list={list} i={i} name={name} set={setList} /><button type="button" aria-label={`${t("Delete")}: ${name}`} onClick={() => setList(list.filter((_, k) => k !== i))}><Icon name="close" /></button></li>; })}</ul>
      <button type="button" disabled={list.length >= MAX_RULES} onClick={() => setList([...list, { text: "", pattern: "", color: "yellow", case: false }])}>{t("New rule")}</button>
    </Modal>
  );
}
