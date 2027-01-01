import { Events } from "@wailsio/runtime";
import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, type Folder, type Item, type Tree } from "./api";
import { t } from "./i18n";
import { countAll, findRow, flatten, folderPaths, rowKey, treePositions, type Cursor, type Row, type Status } from "./logic";
import { shortcut } from "./shortcuts";
import { carry, useAim, useOverKey } from "./snap";
import { Icon, keep, kept, statusText, type MenuAt } from "./ui";

const H = 30, PAGE = 500;
const mac = shortcut("copy") === "⌘C", ENTER = mac ? "↩" : "Enter", DEL = mac ? "⌫" : "Delete";
interface Page { items?: Item[]; wait: Promise<Item[]> }

export interface SidebarActions {
  saveTemplate: (id: string) => void;
  open(ids: Item[]): void;
  /** Opens it beside the terminal in use. */
  beside(i: Item, side: "right" | "bottom"): void;
  /** Goes to the terminal that is open. */
  show(id: string): void;
  say(text: string): void;
  editSession(id: string | null, folderId: string): void;
  /** Begins a new session with all that is in this one. Nothing is saved before the user does it. */
  duplicate(id: string): void;
  /** Asks for a folder, and gives it to land. */
  moveTo(what: { items: Item[]; folder?: Folder }, land: (folder: string) => Promise<void>): void;
  editFolder(f: Folder | null, parentId: string): void;
  deleteSessions(items: Item[], done: () => void): void;
  deleteFolder(f: Folder, done: () => void): void;
  exportFolder(id: string): void;
  openFolder(f: Folder): void;
  editSeveral(items: Item[], done: () => void): void;
  menu(m: MenuAt): void;
  error(e: unknown): void;
}

/** Rendered again only when something in it has changed; lang is there for that. */
export const Sidebar = memo(function Sidebar({ lang, tree, version, act, on, searchRef, place }: { /** The folder that is in use here, for what is made next. */ place: React.RefObject<string>; lang: string; on: Map<string, Status>; tree: Tree; version: number; act: SidebarActions; searchRef: React.RefObject<HTMLInputElement | null> }) {
  const [starts, setStarts] = useState(new Set<string>()); // open by themselves when GeekTerm starts
  useEffect(() => {
    const load = () => void api.startup().then((l) => setStarts(new Set(l.map((x) => x.id))), () => {});
    load();
    return Events.On("changed", (e) => { if (e.data === "startup") load(); });
  }, []);
  const [open, setOpen] = useState(() => new Set(kept("open", ["$fav", "$recent", "$all"])));
  useEffect(() => keep("open", [...open]), [open]);
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<{ query: string; items: Item[] } | null>(null);
  const hits = found?.items ?? null;
  const [cur, setCur] = useState<Cursor>({ at: 0, key: "" });
  const shown = useRef("");
  const enter = useRef(""); // the query Enter was pressed for, before its results were in
  const [picked, setPicked] = useState<Map<string, Item>>(new Map());
  const [view, setView] = useState({ top: 0, height: 600 });
  const [, redraw] = useState(0);
  const pages = useRef(new Map<string, Page>());
  const box = useRef<HTMLDivElement>(null);
  const overKey = useOverKey();

  // Positions shift when anything changes, so pages are loaded again. What was
  // there is shown until the answer comes.
  const seen = useRef(version), before = useRef(pages.current);
  if (seen.current !== version) { seen.current = version; before.current = pages.current; pages.current = new Map(); }

  useEffect(() => {
    if (enter.current !== query) enter.current = "";
    if (!query.trim()) { shown.current = ""; setFound(null); return; }
    let live = true;
    api.search(query).then((items) => {
      if (!live) return;
      if (shown.current !== query) setCur({ at: 0, key: "" }); // a refresh keeps the cursor
      shown.current = query;
      setFound({ query, items });
      if (enter.current === query && items[0]) act.open([items[0]]);
      enter.current = "";
    }, act.error);
    return () => { live = false; };
  }, [query, version]);

  // A favorite that is shown is not shown once more.
  const favorites = open.has("$fav");
  const recent = useMemo(() => tree.recent.filter((i) => !favorites || !tree.favorites.some((f) => f.id === i.id)), [tree, favorites]);
  const rows: Row[] = useMemo(() => hits
    ? hits.map((h, index) => ({ kind: "session", key: `$hits:${h.id}`, list: "$hits", index, depth: 0 }))
    : flatten({ ...tree, recent }, open, { fav: t("Favorites"), recent: t("Recent"), all: t("Sessions") }), [tree, recent, open, hits, lang]);

  const counts = useMemo(() => countAll(tree.folders), [tree]);
  const paths = useMemo(() => new Map(folderPaths(tree.folders).map((f) => [f.id, f.path])), [tree]);
  const positions = useMemo(() => treePositions(rows), [rows]);

  const item = useCallback((r: Row): Item | undefined => {
    if (r.kind !== "session") return;
    if (r.list === "$hits") return hits?.[r.index];
    if (r.list === "$fav") return tree.favorites[r.index];
    if (r.list === "$recent") return recent[r.index];
    return page(r).items?.[r.index % PAGE];
  }, [hits, tree, recent]);
  const pageKey = (r: Row & { kind: "session" }) => `${r.list}/${Math.floor(r.index / PAGE)}`;
  const page = (r: Row & { kind: "session" }): Page => {
    const store = pages.current, key = pageKey(r), got = store.get(key);
    if (got) return got;
    const p: Page = { items: before.current.get(key)?.items, wait: api.children(r.list, Math.floor(r.index / PAGE) * PAGE, PAGE) };
    store.set(key, p);
    p.wait.then((x) => { p.items = x; redraw((n) => n + 1); }, (e) => { store.delete(key); act.error(e); });
    return p;
  };
  /** The id of a row that is already loaded. */
  const idOf = (r: Row) => (r.kind !== "session" ? undefined : r.list.startsWith("$") ? item(r)?.id : pages.current.get(pageKey(r))?.items?.[r.index % PAGE]?.id);
  // The cursor belongs to a session, not to a line: the list may shift.
  const cursor = findRow(rows, cur, idOf);
  const here = rows[cursor], folder = !here || here.kind === "section" ? "" : here.kind === "folder" ? here.id : here.list.startsWith("$") ? item(here)?.folderId ?? "" : here.list;
  place.current = paths.has(folder) ? folder : "";
  const setCursor = (at: number) => { const r = rows[at]; if (r) setCur({ at, key: rowKey(r), ...(r.kind === "session" ? { list: r.list, id: idOf(r) } : {}) }); };

  useEffect(() => {
    const el = box.current!;
    const o = new ResizeObserver(() => setView((v) => (v.height === el.clientHeight ? v : { ...v, height: el.clientHeight })));
    o.observe(el);
    return () => o.disconnect();
  }, []);

  const go = (i: number) => {
    const n = Math.max(0, Math.min(rows.length - 1, i));
    setCursor(n);
    const el = box.current!;
    if (n * H < el.scrollTop) el.scrollTop = n * H;
    else if ((n + 1) * H > el.scrollTop + el.clientHeight) el.scrollTop = (n + 1) * H - el.clientHeight;
  };
  const toggle = (id: string, want?: boolean) => setOpen((o) => {
    const n = new Set(o);
    (want ?? !n.has(id)) ? n.add(id) : n.delete(id);
    return n;
  });
  const chosen = (it: Item) => (picked.has(it.id) && picked.size > 1 ? [...picked.values()] : [it]);

  const click = (e: React.MouseEvent, r: Row, i: number) => {
    setCursor(i);
    if (r.kind !== "session") { setPicked(new Map()); toggle(r.id); return; }
    const it = item(r);
    if (!it) return;
    const next = new Map(e.metaKey || e.ctrlKey || e.shiftKey ? picked : []);
    if (e.shiftKey) return range(i, next);
    if ((e.metaKey || e.ctrlKey) && next.has(it.id)) next.delete(it.id);
    else next.set(it.id, it);
    setPicked(next);
  };
  const range = (i: number, next: Map<string, Item>) => {
    // All of the range is fetched first, so nothing is left out unseen.
    const all = rows.slice(Math.min(cursor, i), Math.max(cursor, i) + 1).filter((x) => x.kind === "session"), store = pages.current;
    Promise.all([...new Set(all.filter((x) => !x.list.startsWith("$")).map((x) => page(x).wait))]).then(() => {
      if (store !== pages.current) return;
      for (const x of all) { const one = item(x); if (one) next.set(one.id, one); }
      setPicked(next);
    }, () => {});
  };
  const activate = (r: Row | undefined) => {
    if (!r) return;
    if (r.kind !== "session") toggle(r.id);
    else { const it = item(r); if (it) act.open(chosen(it)); }
  };
  const remove = (items: Item[]) => act.deleteSessions(items, () => setPicked(new Map()));
  const several = (items: Item[]) => act.editSeveral(items, () => setPicked(new Map()));
  const moveTo = (d: { items: Item[]; folder?: Folder }) => ({ label: t("Move to folder…"), off: !tree.folders.length, run: () => act.moveTo(d, (to) => move(d, to)) });
  const removeFolder = (f: Folder) => act.deleteFolder(f, () => setPicked(new Map()));
  const menu = (e: { clientX: number; clientY: number }, r: Row, i: number) => {
    setCursor(i);
    if (r.kind === "folder") {
      act.menu({ x: e.clientX, y: e.clientY, items: [
        { label: t("Connect to all"), run: () => act.openFolder(r.folder) }, null,
        { label: t("New session here…"), run: () => act.editSession(null, r.id) }, { label: t("New subfolder…"), run: () => act.editFolder(null, r.id) }, null,
        { label: t("Rename and settings…"), key: "F2", run: () => act.editFolder(r.folder, r.folder.parentId) }, moveTo({ items: [], folder: r.folder }), { label: t("Export…"), run: () => act.exportFolder(r.id) }, { label: t("Delete…"), danger: true, key: DEL, run: () => removeFolder(r.folder) }] });
    } else if (r.kind === "session") {
      const it = item(r);
      if (!it) return;
      const all = chosen(it);
      if (all.length === 1) setPicked(new Map([[it.id, it]]));
      const early = all.every((x) => starts.has(x.id)), start = { label: early ? t("Do not open at start") : t("Open at start"), run: () => void api.setStartup(all.map((x) => x.id), !early).catch(act.error) };
      const flip = async () => { const s = await api.session(it.id); await api.saveSession({ ...s, favorite: !s.favorite }); };
      act.menu({ x: e.clientX, y: e.clientY, items: all.length > 1
        ? [{ label: t("Connect to {n} sessions", { n: all.length }), run: () => act.open(all) }, null, { label: t("Edit {n} sessions…", { n: all.length }), key: "F2", run: () => several(all) }, moveTo({ items: all }), start, { label: t("Delete…"), danger: true, key: DEL, run: () => remove(all) }]
        : [...(on.has(it.id) ? [{ label: t("Show the open terminal"), run: () => act.show(it.id) }] : []), { label: t("Connect"), key: ENTER, run: () => act.open([it]) }, { label: t("Open to the right"), run: () => act.beside(it, "right") }, { label: t("Open below"), run: () => act.beside(it, "bottom") }, null, { label: t("Edit…"), key: "F2", run: () => act.editSession(it.id, it.folderId) }, moveTo({ items: [it] }),
          { label: t("Duplicate…"), run: () => act.duplicate(it.id) }, { label: t("Save as template…"), run: () => act.saveTemplate(it.id) },
          { label: it.favorite ? t("Remove from favorites") : t("Add to favorites"), run: () => flip().catch(act.error) }, start, null,
          { label: t("Delete…"), danger: true, key: DEL, run: () => remove([it]) }] });
    } else if (r.id === "$all") {
      act.menu({ x: e.clientX, y: e.clientY, items: [{ label: t("New session here…"), run: () => act.editSession(null, "") }, { label: t("New folder"), run: () => act.editFolder(null, "") }] });
    }
  };
  // For those who do not know the right-click, and for the keyboard. The list has the focus again when the menu closes.
  const dots = (e: React.MouseEvent, r: Row, i: number) => { e.stopPropagation(); const at = e.currentTarget.getBoundingClientRect(); box.current!.focus(); menu({ clientX: at.left, clientY: at.bottom }, r, i); };
  const key = (e: React.KeyboardEvent) => {
    if ((e.target as Element).closest(".new")) return;
    if ((e.target as Element).closest(".dots") && (e.key === "Enter" || e.key === " ")) return; // the button's own
    const r = rows[cursor];
    const inSearch = e.target === searchRef.current;
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    // The list shows no mark while nothing is searched for, so nothing is opened from there.
    if (inSearch && !query.trim() && (step || e.key === "Enter")) { if (step > 0) { box.current!.focus(); go(cursor); } }
    else if (step) {
      if (e.shiftKey && !inSearch) range(Math.max(0, Math.min(rows.length - 1, cursor + step)), new Map(picked));
      go(cursor + step);
    } else if (e.key === " " && !inSearch) {
      const it = r && item(r);
      if (it) setPicked((all) => { const n = new Map(all); if (!n.delete(it.id)) n.set(it.id, it); return n; });
      else if (r) activate(r);
    }
    else if (e.key === "Enter" && inSearch && query.trim() && found?.query !== query) enter.current = query;
    else if (e.key === "Enter") activate(r);
    else if (e.key === "Escape" && query) setQuery("");
    else if (inSearch) return;
    else if (r && (e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey))) {
      const at = document.getElementById(`row${cursor}`)?.getBoundingClientRect();
      if (at) menu({ clientX: at.left + 24, clientY: at.bottom }, r, cursor);
    } else if (e.key === "F2" && r) {
      if (r.kind === "folder") act.editFolder(r.folder, r.folder.parentId);
      else { const it = item(r), all = it && chosen(it); if (all && all.length > 1) several(all); else if (it) act.editSession(it.id, it.folderId); }
    }
    else if (e.key === "Home") go(0);
    else if (e.key === "End") go(rows.length - 1);
    else if (e.key === "ArrowRight" && r && r.kind !== "session") r.open ? go(cursor + 1) : toggle(r.id, true);
    else if (e.key === "ArrowLeft" && r && r.kind !== "session" && r.open) toggle(r.id, false);
    else if (e.key === "ArrowLeft" && r && r.kind !== "section") { let k = cursor; while (k > 0 && (rows[k].kind === "session" || (rows[k].kind === "folder" && (rows[k] as { depth: number }).depth >= r.depth))) k--; go(k); }
    else if ((e.key === "Delete" || e.key === "Backspace") && r) {
      if (r.kind === "folder") removeFolder(r.folder);
      else { const it = item(r); if (it) remove(chosen(it)); }
    } else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey && e.target === box.current) {
      // Typing in the list searches. The character lands in the field, which has the focus by then.
      const el = searchRef.current!;
      el.focus();
      el.setSelectionRange(el.value.length, el.value.length);
      return;
    } else return;
    e.preventDefault();
  };
  const target = (r: Row): string | null => (r.kind === "folder" ? r.id : r.kind === "section" && r.id === "$all" ? "" : null);
  // A session or folder that is dragged can be let go on a folder.
  useAim((load, _x, _y, under) => {
    if (load.k !== "items" && load.k !== "folder") return null;
    const to = under.find((x) => box.current!.contains(x))?.closest<HTMLElement>("[data-folder]")?.dataset.folder;
    if (to === undefined) return null;
    const name = tree.folders.find((x) => x.id === to)?.name ?? t("Sessions");
    if (load.k === "folder") for (let id = to; id; id = tree.folders.find((x) => x.id === id)?.parentId ?? "") if (id === load.folder.id) return null; // not into itself
    return { key: `folder:${to}`, text: t("Move to {folder}", { folder: name }), land: () => void dropOn(load.k === "folder" ? { items: [], folder: load.folder } : { items: load.items }, to) };
  });
  const move = async (d: { items: Item[]; folder?: Folder }, folder: string) => {
    if (d.folder) { if (d.folder.id !== folder) await api.saveFolder({ ...d.folder, parentId: folder }); } else await api.moveSessions(d.items.map((x) => x.id), folder);
    const to = tree.folders.find((x) => x.id === folder)?.name ?? t("Sessions"), names = d.folder ? [d.folder.name] : d.items.map((x) => x.name);
    if (d.folder?.id !== folder) act.say(t("Moved to {folder}: {names}", { folder: to, names: names.slice(0, 5).join(", ") + (names.length > 5 ? ` … (${names.length})` : "") }));
  };
  const dropOn = (d: { items: Item[]; folder?: Folder }, folder: string) => move(d, folder).catch(act.error);

  const says = statusText();
  const first = Math.max(0, Math.floor(view.top / H) - 6), last = Math.min(rows.length, Math.ceil((view.top + view.height) / H) + 6);
  const empty = !hits && !tree.folders.length && !tree.rootCount;
  return (
    <nav className="sidebar" aria-label={t("Sessions")} onKeyDown={key}>
      <div className="search"><Icon name="search" />
        <input ref={searchRef} type="search" value={query} placeholder={t("Search sessions")} aria-label={t("Search sessions")} spellCheck={false}
          aria-controls="tree" aria-activedescendant={hits && rows[cursor] ? `row${cursor}` : undefined} onChange={(e) => setQuery(e.target.value)} />
        <button title={t("New folder")} aria-label={t("New folder")} className="new" onClick={() => act.editFolder(null, place.current)}><Icon name="newfolder" /></button>
        <span className="hear" role="status">{!hits ? "" : hits.length === 1 ? t("1 result") : t("{n} results", { n: hits.length })}</span>
      </div>
      <div className="tree" id="tree" role="tree" tabIndex={0} aria-multiselectable="true" aria-activedescendant={rows[cursor] ? `row${cursor}` : undefined} ref={box} data-scroll="y" onFocus={(e) => { if (e.currentTarget.matches(":focus-visible")) go(cursor); }} onScroll={(e) => { const top = e.currentTarget.scrollTop; setView((v) => ({ ...v, top })); }}>
        <div style={{ height: rows.length * H }} className="rows">
          {rows.slice(first, last).map((r, k) => {
            const i = first + k, it = item(r), sel = it && picked.has(it.id), to = target(r);
            const position = positions[i];
            return (
              <div key={r.kind === "session" ? r.key : r.id} id={`row${i}`} role="treeitem" aria-level={position.level} aria-posinset={position.posinset} aria-setsize={position.setsize} aria-labelledby={`rowname${i}`} aria-selected={!!sel} aria-expanded={r.kind === "session" ? undefined : r.open}
                className={`row ${r.kind}${i === cursor ? " cursor" : ""}${sel ? " picked" : ""}${to !== null && overKey === `folder:${to}` ? " drop" : ""}`} style={{ top: i * H, paddingLeft: 8 + (position.level - 1) * 14 }}
                title={it ? `${[it.name, it.host, paths.get(it.folderId)].filter(Boolean).join(" · ")}\n${on.has(it.id) ? `${says[on.get(it.id)!]}\n` : ""}${t("Double-click or press Enter to connect")}` : undefined}
                data-folder={to ?? undefined} onPointerDown={(e) => { if (r.kind === "folder") carry(e, { k: "folder", folder: r.folder }, r.folder.name); else if (it) { const all = chosen(it); carry(e, { k: "items", items: all }, all.length === 1 ? it.name : t("{n} sessions", { n: all.length })); } }}
                onClick={(e) => click(e, r, i)} onDoubleClick={() => r.kind === "session" && activate(r)} onContextMenu={(e) => { e.preventDefault(); menu(e, r, i); }}>
                {r.kind !== "session" && <span className={`twist${r.open ? " open" : ""}`}><Icon name="chevron" /></span>}
                {r.kind === "folder" && <Icon name="folder" />}
                {r.kind === "session" && <Icon name={it?.protocol === "local" || it?.protocol === "serial" ? "terminal" : "server"} />}
                <span id={`rowname${i}`} className={hits ? "label hit" : "label"}>
                  <span className="name">{r.kind === "session" ? it?.name ?? "…" : r.kind === "folder" ? r.folder.name : r.name}</span>
                  {it && on.has(it.id) && <i key={it.id} className={`dot ${on.get(it.id)}`} role="img" aria-label={says[on.get(it.id)!]} />}
                  {it && it.host && it.host !== it.name && <span className="host">{it.host}</span>}
                  {hits && it && paths.has(it.folderId) && <span className="host where">{paths.get(it.folderId)}</span>}
                  {r.kind === "folder" && counts.get(r.id)! > 0 && <span className="host">{counts.get(r.id)}</span>}
                </span>
                {(it || r.kind === "folder" || (r.kind === "section" && r.id === "$all")) && <button className="dots" tabIndex={i === cursor ? 0 : -1} aria-haspopup="menu" title={t("Menu")} aria-label={t("Menu for {name}", { name: it ? it.name : r.kind === "folder" ? r.folder.name : t("Sessions") })}
                  onPointerDown={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()} onClick={(e) => dots(e, r, i)}><Icon name="dots" /></button>}
              </div>
            );
          })}
        </div>
        {hits && !hits.length && <p className="hint">{t("No matches")}</p>}
        {empty && <p className="hint">{t("No sessions yet")}</p>}
      </div>
    </nav>
  );
});
