// The sessions that open by themselves when GeekTerm starts.
import { useEffect, useRef, useState } from "react";
import { api, message, type Item } from "./api";
import { t } from "./i18n";
import { showHidden } from "./logic";
import { Modal, Row } from "./ui";

export function StartupDialog({ onClose }: { onClose: () => void }) {
  const [list, setList] = useState<Item[] | null>(null), [q, setQ] = useState(""), [found, setFound] = useState<Item[] | null>(null), [err, setErr] = useState("");
  const busy = useRef(false), box = useRef<HTMLInputElement>(null);
  const fail = (e: unknown) => setErr(message(e));
  const load = () => api.startup().then((l) => { setList(l); setErr(""); });
  useEffect(() => { load().catch(fail); }, []);
  useEffect(() => {
    let now = true;
    if (!q.trim()) return setFound(null);
    const h = setTimeout(() => void api.search(q).then((l) => { if (now) setFound(l); }, fail), 120);
    return () => { now = false; clearTimeout(h); };
  }, [q]);
  // Buttons are never turned off while they work, or the keyboard would lose its place.
  const act = (work: () => Promise<void>, after?: () => void) => { if (busy.current) return; busy.current = true; void work().then(load).then(after).catch(fail).finally(() => { busy.current = false; }); };
  const type = () => box.current?.focus();
  const free = found?.filter((x) => !list?.some((y) => y.id === x.id)).slice(0, 8);
  const line = (x: Item) => <span><b>{showHidden(x.name)}</b><small className="mono">{showHidden(x.host)}</small></span>;
  return (
    <Modal title={t("Sessions that open at start")} wide onClose={onClose}>
      {err && <p className="error" role="alert">{err}</p>}
      <p className="note">{t("These open and connect each time GeekTerm starts, in this order, besides the tabs that come back. If GeekTerm is locked, they wait until it is opened.")}</p>
      {list?.length === 0 && <p className="note">{t("None chosen yet.")}</p>}
      <ul className="list">{list?.map((x, i) => <li key={x.id}>{line(x)}
        <button type="button" aria-disabled={i === 0} aria-label={`${t("Move up")}: ${x.name}`} title={t("Move up")} onClick={() => { if (i > 0) act(() => api.moveStartup(x.id, false)); }}>↑</button>
        <button type="button" aria-disabled={i === list.length - 1} aria-label={`${t("Move down")}: ${x.name}`} title={t("Move down")} onClick={() => { if (i < list.length - 1) act(() => api.moveStartup(x.id, true)); }}>↓</button>
        <button type="button" aria-label={`${t("Remove")}: ${x.name}`} onClick={() => act(() => api.setStartup([x.id], false), type)}>{t("Remove")}</button></li>)}</ul>
      <Row label={t("Add a session")}><input ref={box} data-first="" type="search" value={q} placeholder={t("Search by name or address")} spellCheck={false} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") e.preventDefault(); }} /></Row>
      {free && <ul className="list" aria-label={t("Add a session")}>{free.map((x) => <li key={x.id}>{line(x)}<button type="button" aria-label={`${t("Add")}: ${x.name}`} onClick={() => act(() => api.setStartup([x.id], true), type)}>{t("Add")}</button></li>)}</ul>}
      {free?.length === 0 && <p className="note" role="status">{t("Nothing found")}</p>}
    </Modal>
  );
}
