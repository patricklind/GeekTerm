import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, type Folder, type Item, type Tree } from "./api";
import { t } from "./i18n";
import { flatten, type Row } from "./logic";
import { Icon, type MenuAt } from "./ui";

const H = 26, PAGE = 500;

export interface SidebarActions {
  open(ids: Item[]): void;
  editSession(id: string | null, folderId: string): void;
  editFolder(f: Folder | null, parentId: string): void;
  deleteSessions(items: Item[]): void;
  deleteFolder(f: Folder): void;
  menu(m: MenuAt): void;
  error(e: unknown): void;
}

export function Sidebar({ tree, version, act, searchRef }: { tree: Tree; version: number; act: SidebarActions; searchRef: React.RefObject<HTMLInputElement | null> }) {
  const [open, setOpen] = useState(() => new Set(["$fav", "$recent", "$all"]));
  const [query, setQuery] = useState("");
  const [hits, setHits] = useState<Item[] | null>(null);
  const [cursor, setCursor] = useState(0);
  const [picked, setPicked] = useState<Map<string, Item>>(new Map());
  const [view, setView] = useState({ top: 0, height: 600 });
  const [drop, setDrop] = useState<string | null>(null);
  const [, redraw] = useState(0);
  const pages = useRef(new Map<string, Item[] | "loading">());
  const box = useRef<HTMLDivElement>(null);
  const dragged = useRef<{ items: Item[]; folder?: Folder } | null>(null);

  // Positions shift when anything changes, so loaded pages are dropped.
  const seen = useRef(version);
  if (seen.current !== version) { seen.current = version; pages.current = new Map(); }

  useEffect(() => {
    if (!query.trim()) { setHits(null); return; }
    let live = true;
    api.search(query).then((r) => { if (live) { setHits(r); setCursor(0); } }, act.error);
    return () => { live = false; };
  }, [query, version]);

  const rows: Row[] = useMemo(() => hits
    ? hits.map((h, index) => ({ kind: "session", key: `$hits:${h.id}`, list: "$hits", index, depth: 0 }))
    : flatten(tree, open, { fav: t("Favorites"), recent: t("Recent"), all: t("Sessions") }), [tree, open, hits]);

  const item = useCallback((r: Row): Item | undefined => {
    if (r.kind !== "session") return;
    if (r.list === "$hits") return hits?.[r.index];
    if (r.list === "$fav") return tree.favorites[r.index];
    if (r.list === "$recent") return tree.recent[r.index];
    const page = Math.floor(r.index / PAGE), key = `${r.list}/${page}`, got = pages.current.get(key);
    if (!got) {
      const store = pages.current;
      store.set(key, "loading");
      api.children(r.list, page * PAGE, PAGE).then((x) => { store.set(key, x); redraw((n) => n + 1); }, act.error);
      return;
    }
    return got === "loading" ? undefined : got[r.index % PAGE];
  }, [hits, tree]);

  useEffect(() => {
    const el = box.current!;
    const o = new ResizeObserver(() => setView((v) => ({ ...v, height: el.clientHeight })));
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
    if (e.shiftKey) {
      for (let k = Math.min(cursor, i); k <= Math.max(cursor, i); k++) { const x = item(rows[k]); if (x) next.set(x.id, x); }
    } else if ((e.metaKey || e.ctrlKey) && next.has(it.id)) next.delete(it.id);
    else next.set(it.id, it);
    setPicked(next);
  };
  const activate = (r: Row | undefined) => {
    if (!r) return;
    if (r.kind !== "session") toggle(r.id);
    else { const it = item(r); if (it) act.open(chosen(it)); }
  };
  const menu = (e: React.MouseEvent, r: Row, i: number) => {
    e.preventDefault();
    setCursor(i);
    if (r.kind === "folder") {
      act.menu({ x: e.clientX, y: e.clientY, items: [
        { label: t("New session here…"), run: () => act.editSession(null, r.id) }, { label: t("New subfolder…"), run: () => act.editFolder(null, r.id) }, null,
        { label: t("Rename and settings…"), run: () => act.editFolder(r.folder, r.folder.parentId) }, { label: t("Delete…"), danger: true, run: () => act.deleteFolder(r.folder) }] });
    } else if (r.kind === "session") {
      const it = item(r);
      if (!it) return;
      const all = chosen(it);
      if (all.length === 1) setPicked(new Map([[it.id, it]]));
      const flip = async () => { const s = await api.session(it.id); await api.saveSession({ ...s, favorite: !s.favorite }); };
      act.menu({ x: e.clientX, y: e.clientY, items: all.length > 1
        ? [{ label: t("Connect to {n} sessions", { n: all.length }), run: () => act.open(all) }, null, { label: t("Delete…"), danger: true, run: () => act.deleteSessions(all) }]
        : [{ label: t("Connect"), run: () => act.open([it]) }, null, { label: t("Edit…"), run: () => act.editSession(it.id, it.folderId) },
          { label: t("Duplicate"), run: () => api.cloneSession(it.id).catch(act.error) },
          { label: it.favorite ? t("Remove from favorites") : t("Add to favorites"), run: () => flip().catch(act.error) }, null,
          { label: t("Delete…"), danger: true, run: () => act.deleteSessions([it]) }] });
    } else if (r.id === "$all") {
      act.menu({ x: e.clientX, y: e.clientY, items: [{ label: t("New session here…"), run: () => act.editSession(null, "") }, { label: t("New folder"), run: () => act.editFolder(null, "") }] });
    }
  };
  const key = (e: React.KeyboardEvent) => {
    const r = rows[cursor];
    const inSearch = e.target === searchRef.current;
    if (e.key === "ArrowDown") go(cursor + 1);
    else if (e.key === "ArrowUp") go(cursor - 1);
    else if (e.key === "Enter") activate(r);
    else if (e.key === "Escape" && query) setQuery("");
    else if (inSearch) return;
    else if (e.key === "Home") go(0);
    else if (e.key === "End") go(rows.length - 1);
    else if (e.key === "ArrowRight" && r && r.kind !== "session") r.open ? go(cursor + 1) : toggle(r.id, true);
    else if (e.key === "ArrowLeft" && r && r.kind !== "session" && r.open) toggle(r.id, false);
    else if (e.key === "ArrowLeft" && r && r.kind !== "section") { let k = cursor; while (k > 0 && (rows[k].kind === "session" || (rows[k].kind === "folder" && (rows[k] as { depth: number }).depth >= r.depth))) k--; go(k); }
    else if ((e.key === "Delete" || e.key === "Backspace") && r) {
      if (r.kind === "folder") act.deleteFolder(r.folder);
      else { const it = item(r); if (it) act.deleteSessions(chosen(it)); }
    } else return;
    e.preventDefault();
  };
  const target = (r: Row): string | null => (r.kind === "folder" ? r.id : r.kind === "section" && r.id === "$all" ? "" : null);
  const dropOn = async (folder: string) => {
    const d = dragged.current;
    dragged.current = null;
    setDrop(null);
    if (!d) return;
    try {
      if (d.folder) { if (d.folder.id !== folder) await api.saveFolder({ ...d.folder, parentId: folder }); } else await api.moveSessions(d.items.map((x) => x.id), folder);
    } catch (e) { act.error(e); }
  };

  const first = Math.max(0, Math.floor(view.top / H) - 6), last = Math.min(rows.length, Math.ceil((view.top + view.height) / H) + 6);
  const empty = !hits && !tree.folders.length && !tree.rootCount;
  return (
    <nav className="sidebar" aria-label={t("Sessions")} onKeyDown={key}>
      <div className="search"><Icon name="search" />
        <input ref={searchRef} type="search" value={query} placeholder={t("Search sessions")} aria-label={t("Search sessions")} spellCheck={false} onChange={(e) => setQuery(e.target.value)} />
      </div>
      <div className="tree" role="tree" tabIndex={0} aria-multiselectable="true" aria-activedescendant={rows[cursor] ? `row${cursor}` : undefined} ref={box} onScroll={(e) => { const top = e.currentTarget.scrollTop; setView((v) => ({ ...v, top })); }}>
        <div style={{ height: rows.length * H }} className="rows">
          {rows.slice(first, last).map((r, k) => {
            const i = first + k, it = item(r), sel = it && picked.has(it.id), to = target(r);
            const depth = r.kind === "section" ? 0 : r.depth;
            return (
              <div key={r.kind === "session" ? r.key : r.id} id={`row${i}`} role="treeitem" aria-level={depth + 1} aria-selected={!!sel} aria-expanded={r.kind === "session" ? undefined : r.open}
                className={`row ${r.kind}${i === cursor ? " cursor" : ""}${sel ? " picked" : ""}${to !== null && drop === to ? " drop" : ""}`} style={{ top: i * H, paddingLeft: 8 + depth * 14 }}
                title={it ? [it.name, it.host].filter(Boolean).join(" · ") : undefined}
                draggable={r.kind !== "section"} onDragStart={(e) => { e.dataTransfer.setData("text/plain", ""); e.dataTransfer.effectAllowed = "move"; dragged.current = r.kind === "folder" ? { items: [], folder: r.folder } : it ? { items: chosen(it) } : null; }}
                onDragOver={(e) => { if (to !== null && dragged.current) { e.preventDefault(); if (drop !== to) setDrop(to); } }} onDragLeave={() => setDrop(null)} onDrop={(e) => { e.preventDefault(); if (to !== null) void dropOn(to); }}
                onClick={(e) => click(e, r, i)} onDoubleClick={() => r.kind === "session" && activate(r)} onContextMenu={(e) => menu(e, r, i)}>
                {r.kind !== "session" && <span className={`twist${r.open ? " open" : ""}`}><Icon name="chevron" /></span>}
                {r.kind === "folder" && <Icon name="folder" />}
                {r.kind === "session" && <Icon name={it?.protocol === "local" ? "terminal" : "server"} />}
                <span className="label">
                  <span className="name">{r.kind === "session" ? it?.name ?? "…" : r.kind === "folder" ? r.folder.name : r.name}</span>
                  {it && it.host && it.host !== it.name && <span className="host">{it.host}</span>}
                  {r.kind === "folder" && r.folder.sessionCount > 0 && <span className="host">{r.folder.sessionCount}</span>}
                </span>
              </div>
            );
          })}
        </div>
        {hits && !hits.length && <p className="hint">{t("No matches")}</p>}
        {empty && <p className="hint">{t("No sessions yet")}</p>}
      </div>
    </nav>
  );
}
