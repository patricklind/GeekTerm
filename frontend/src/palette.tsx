// The command palette: everything in the menus, saved commands, open terminals
// and sessions, found by typing.
import { useEffect, useId, useRef, useState } from "react";
import { api, message, type Item } from "./api";
import type { Offer } from "./commands";
import { ACTIONS } from "./desk";
import { t } from "./i18n";
import { matches } from "./logic";
import { Modal } from "./ui";

const MORE: [string, string][] = [["commands", "Saved commands"], ["scripts", "Scripts"], ["configs", "Configurations"], ["modem", "File through the terminal"], ["tftp", "TFTP server"], ["startup", "Sessions that open at start"], ["key-map", "Keys"], ["new-folder", "New folder"], ["templates", "Templates"], ["highlight", "Highlighting"], ["credentials", "Credential profiles"], ["keys", "SSH keys"], ["hostkeys", "Host keys"], ["inventory", "Equipment from NetBox or LibreNMS"], ["proxies", "Proxies"], ["schedules", "Scheduled reading"], ["import", "Import sessions"], ["import-openssh", "Import from OpenSSH"], ["import-putty", "Import from PuTTY…"], ["copy-coloured", "Copy with colours"], ["mark", "Highlight the selected text"], ["unmark", "Remove the highlighting again"],
  ["export", "Export all sessions"], ["backup", "Back up database"], ["settings", "Settings"], ["schemes", "Your own colours"], ["lock-setup", "Password for the lock"], ["close", "Close terminal"], ["zoom-in", "Larger text"], ["zoom-out", "Smaller text"]];
interface Entry { id: string; kind: string; name: string; detail: string; run: () => void }
const FIRST = 8, MOST = 20; // terminals before anything is typed; and of each kind

export function Palette({ commands, panes, menu, command, show, open, onClose }: { commands: Offer[]; panes: { id: string; title: string; detail: string }[]; menu: (a: string) => void; command: (c: Offer) => void; show: (id: string) => void; open: (i: Item) => void; onClose: () => void }) {
  const [err, setErr] = useState("");
  const [q, setQ] = useState(""), [at, setAt] = useState(0), [found, setFound] = useState<{ q: string; list: Item[] }>({ q: "", list: [] });
  const id = useId(), ul = useRef<HTMLUListElement>(null);
  useEffect(() => {
    const want = q.trim();
    if (!want) return setFound({ q: "", list: [] });
    let on = true;
    const wait = setTimeout(() => api.search(want).then((list) => { if (on) setFound({ q: want, list: list.slice(0, MOST) }); if (on) setErr(""); }, (e) => { if (on) setErr(message(e)); }), 120);
    return () => { on = false; clearTimeout(wait); };
  }, [q]);
  const seen = new Set<string>();
  const all: Entry[] = [
    ...panes.filter((p) => matches(q.trim(), `${p.title} ${p.detail}`)).slice(0, q.trim() ? MOST : FIRST).map((p) => ({ id: `t${p.id}`, kind: t("Open terminal"), name: p.title, detail: p.detail, run: () => show(p.id) })),
    ...commands.map((c, i) => ({ id: `c${i}`, kind: c.gear ? t("Command") : t("Saved command"), name: c.name, detail: c.gear ? c.folder : `${c.folder ? `${c.folder} · ` : ""}${c.text.split("\n")[0]}`, run: () => command(c) })),
    ...[...ACTIONS, ...MORE].filter(([a]) => !seen.has(a) && seen.add(a)).map(([a, n]) => ({ id: `m${a}`, kind: t("Menu"), name: t(n), detail: "", run: () => menu(a) })),
  ].filter((x) => matches(q.trim(), `${x.name} ${x.detail}`));
  // A name that starts with what was typed comes first.
  const first = q.trim().toLowerCase(), rank = (x: Entry) => (first && x.name.toLowerCase().startsWith(first) ? 0 : 1);
  all.sort((a, b) => rank(a) - rank(b));
  // Those from an earlier search are gone as soon as the text is another, or
  // Enter could open something that is no longer asked for.
  const list = [...all, ...(found.q === q.trim() ? found.list : []).map((i) => ({ id: `s${i.id}`, kind: t("Connect"), name: i.name, detail: i.host, run: () => open(i) }))];
  const now = Math.min(at, list.length - 1);
  useEffect(() => { ul.current?.children[now]?.scrollIntoView({ block: "nearest" }); }, [now]);
  const key = (e: React.KeyboardEvent) => {
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    if (!step || !list.length) return;
    e.preventDefault();
    setAt((now + step + list.length) % list.length);
  };
  return (
    <Modal title={t("Command palette")} submit={t("Choose")} disabled={!list.length} onClose={onClose} onSubmit={() => list[now]?.run()}>
      <input data-first="" type="search" role="combobox" aria-expanded="true" aria-controls={id} aria-activedescendant={list[now] && `${id}-${now}`} aria-label={t("Search for commands, terminals and sessions")} placeholder={t("Search for commands, terminals and sessions")} value={q} spellCheck={false} autoComplete="off" autoCapitalize="off" onChange={(e) => { setQ(e.target.value); setAt(0); }} onKeyDown={key} />
      <ul ref={ul} id={id} role="listbox" aria-label={t("Results")} className="palette">{list.map((x, i) => <li key={x.id} id={`${id}-${i}`} role="option" aria-selected={i === now} onClick={() => x.run()}><span>{x.name}</span><small className="clip">{x.detail}</small><small>{x.kind}</small></li>)}</ul>
      {err && <p className="error" role="alert">{err}</p>}
      {!list.length && <p className="note" role="status">{t("Nothing found")}</p>}
    </Modal>
  );
}
