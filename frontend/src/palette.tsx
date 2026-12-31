// The command palette: everything in the menus, saved commands, open terminals
// and sessions, found by typing.
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { api, message, type Folder, type Item } from "./api";
import type { Offer } from "./commands";
import { ACTIONS } from "./desk";
import { offFor } from "./features";
import { t } from "./i18n";
import { folderPaths, matches } from "./logic";
import { NEEDS_TERMINAL, shortcut } from "./shortcuts";
import { searchWords } from "./networds";
import { Modal } from "./ui";

const MORE: [string, string][] = [["commands", "Saved commands"], ["scripts", "Scripts"], ["configs", "Configurations"], ["modem", "File through the terminal"], ["tftp", "TFTP server"], ["startup", "Sessions that open at start"], ["key-map", "Keys"], ["new-folder", "New folder"], ["templates", "Templates"], ["highlight", "Highlighting"], ["credentials", "Credential profiles"], ["keys", "SSH keys"], ["hostkeys", "Host keys"], ["inventory", "Equipment from servers and labs"], ["proxies", "Proxies"], ["schedules", "Scheduled reading"], ["import", "Import sessions"], ["import-openssh", "Import from OpenSSH"], ["import-putty", "Import from PuTTY…"], ["copy-coloured", "Copy with colours"], ["mark", "Highlight the selected text"], ["unmark", "Remove the highlighting again"],
  ["export", "Export all sessions"], ["backup", "Back up database"], ["restore", "Put back a backup"], ["settings", "Settings"], ["functions", "Functions to turn on and off"], ["screen-reader", "Turn support for screen readers on or off"], ["schemes", "Your own colours"], ["lock-setup", "Password for the lock"], ["close", "Close terminal"], ["zoom-in", "Larger text"], ["zoom-out", "Smaller text"],
  ["new-window", "New window"], ["show-logs", "Show log folder"], ["show-scripts", "Show folder with script files"], ["forget", "Forget typed passwords"]];
interface Entry { id: string; kind: string; name: string; detail: string; key?: string; /** also found by these */ words?: string; run: () => void }
const FIRST = 8, MOST = 20; // terminals and sessions before anything is typed; and of each kind

export function Palette({ idle, recent, folders, commands, panes, menu, command, show, open, onClose }: { /** No terminal is open. */ idle: boolean; recent: Item[]; folders: Folder[]; commands: Offer[]; panes: { id: string; title: string; detail: string }[]; menu: (a: string) => void; command: (c: Offer) => void; show: (id: string) => void; open: (i: Item) => void; onClose: () => void }) {
  const [err, setErr] = useState("");
  const [q, setQ] = useState(""), [at, setAt] = useState(""), [found, setFound] = useState<{ q: string; list: Item[] }>({ q: "", list: [] });
  const early = useRef(""); // the text Enter was pressed for, before anything was shown for it
  const paths = useMemo(() => new Map(folderPaths(folders).map((f) => [f.id, f.path])), [folders]);
  const id = useId(), ul = useRef<HTMLUListElement>(null);
  useEffect(() => {
    const want = q.trim();
    if (!want) return setFound({ q: "", list: [] });
    let on = true;
    const wait = setTimeout(() => api.search(want).then((list) => { if (on) setFound({ q: want, list: list.slice(0, MOST) }); if (on) setErr(""); }, (e) => { if (on) { early.current = ""; setFound({ q: want, list: [] }); setErr(message(e)); } }), 120);
    return () => { on = false; clearTimeout(wait); };
  }, [q]);
  const seen = new Set<string>(), words = searchWords();
  const all = ([
    ...panes.filter((p) => matches(q.trim(), `${p.title} ${p.detail}`)).slice(0, q.trim() ? MOST : FIRST).map((p) => ({ id: `t${p.id}`, kind: t("Open terminal"), name: p.title, detail: p.detail, run: () => show(p.id) })),
    ...commands.map((c, i) => ({ id: `c${i}`, kind: c.gear ? t("Command") : t("Saved command"), name: c.name, detail: c.gear ? c.folder : `${c.folder ? `${c.folder} · ` : ""}${c.text.split("\n")[0]}`, run: () => command(c) })),
    ...[...ACTIONS, ...MORE].filter(([a]) => !seen.has(a) && seen.add(a) && !offFor(a) && !(idle && NEEDS_TERMINAL.has(a))).map(([a, n]) => ({ id: `m${a}`, kind: t("Menu"), name: t(n), detail: "", key: shortcut(a), words: words[a], run: () => menu(a) })),
  ] as Entry[]).filter((x) => matches(q.trim(), `${x.name} ${x.detail} ${x.words ?? ""}`));
  // Those from an earlier search are gone as soon as the text is another, or
  // Enter could open something that is no longer asked for.
  const want = q.trim(), first = want.toLowerCase(), late = found.q !== want;
  const sessions: Entry[] = (want ? (late ? [] : found.list) : recent.slice(0, FIRST)).map((i) => ({ id: `s${i.id}`, kind: t("Connect"), name: i.name, detail: [i.host, paths.get(i.folderId)].filter(Boolean).join(" · "), run: () => open(i) }));
  // Open terminals, then the sessions used last, then the menus. When something
  // is typed: a name that starts with it, sessions with it in the name, the rest.
  const begins = (x: Entry) => !!first && x.name.toLowerCase().startsWith(first);
  const list = [...all.filter(begins), ...(want ? [] : all.filter((x) => x.id[0] === "t")), ...sessions.filter((x) => !want || matches(want, x.name)), ...all.filter((x) => !begins(x) && (want || x.id[0] !== "t")), ...sessions.filter((x) => want && !matches(want, x.name))];
  // What was chosen stays chosen when more comes in above it.
  const now = Math.max(0, list.findIndex((x) => x.id === at));
  const choose = () => { if (late && !list.length) early.current = want; else list[now]?.run(); };
  useEffect(() => { if (late || !early.current) return; const mine = early.current === want; early.current = ""; if (mine) list[now]?.run(); }, [found, late]);
  useEffect(() => { ul.current?.children[now]?.scrollIntoView({ block: "nearest" }); }, [now]);
  const key = (e: React.KeyboardEvent) => {
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    if (!step || !list.length) return;
    e.preventDefault();
    setAt(list[(now + step + list.length) % list.length].id);
  };
  return (
    <Modal title={t("Command palette")} submit={t("Choose")} disabled={!list.length && !late} onClose={onClose} onSubmit={choose}>
      <input data-first="" type="search" role="combobox" aria-expanded="true" aria-controls={id} aria-activedescendant={list[now] && `${id}-${now}`} aria-label={t("Search for commands, terminals and sessions")} placeholder={t("Search for commands, terminals and sessions")} value={q} spellCheck={false} autoComplete="off" autoCapitalize="off" onChange={(e) => { setQ(e.target.value); setAt(""); early.current = ""; }} onKeyDown={key} />
      <ul ref={ul} id={id} role="listbox" aria-label={t("Results")} className="palette">{list.map((x, i) => <li key={x.id} id={`${id}-${i}`} role="option" aria-selected={i === now} onClick={() => x.run()}><span>{x.name}</span><small className="clip">{x.detail}</small><small>{x.key ? <kbd>{x.key}</kbd> : x.kind}</small></li>)}</ul>
      {err && <p className="error" role="alert">{err}</p>}
      {!list.length && !late && <p className="note" role="status">{t("Nothing found")}</p>}
    </Modal>
  );
}
