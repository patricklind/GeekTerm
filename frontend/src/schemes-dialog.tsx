// The user's own terminal colours.
import { useState } from "react";
import { api, message, type OwnScheme } from "./api";
import { t } from "./i18n";
import { allSchemes, contrast, copyOf, schemeName } from "./schemes";
import { Modal, Row } from "./ui";

const EIGHT = ["Black", "Red", "Green", "Yellow", "Blue", "Magenta", "Cyan", "White"];
const newId = () => `own-${crypto.randomUUID().replaceAll("-", "").slice(0, 16)}`;
const isColour = (v: string) => /^#[0-9a-f]{6}$/.test(v);

export function Swatch({ s }: { s: Pick<OwnScheme, "background" | "foreground"> & { colours: string[] } }) {
  return <span className="swatch" aria-hidden="true" style={{ background: s.background, color: s.foreground }}>sw1# show ip<br />{s.colours.slice(1, 7).map((c, i) => <i key={i} style={{ background: c }} />)}</span>;
}

export function SchemesDialog({ initial, now, onClose }: { initial: OwnScheme[]; /** the one in use */ now: string; onClose: () => void }) {
  const [list, setList] = useState(initial), [s, setS] = useState<OwnScheme | null>(null), [drop, setDrop] = useState<OwnScheme | null>(null), [err, setErr] = useState(""), [told, setTold] = useState("");
  const load = async () => { setList(await api.schemes()); setErr(""); };
  const quick = (do_: Promise<string | void>) => { setTold(""); return do_.then((x) => { if (x) setTold(x); return load(); }).catch((e) => setErr(message(e))); };
  const from = (id: string) => { const all = allSchemes(), x = all.find((y) => y.id === id) ?? all[0]; setS(copyOf(x, newId(), t("Copy of {name}", { name: schemeName(x) }).slice(0, 60))); };
  if (drop) return (
    <Modal key="drop" title={t("Delete the colours “{name}”?", { name: drop.name })} submit={t("Delete")} danger onClose={() => setDrop(null)} onSubmit={async () => { await api.deleteScheme(drop.id); await load(); setDrop(null); }}>
      <p>{t("Terminals that use them get the standard colours.")}</p></Modal>
  );
  if (s) return <SchemeEditor first={s} isNew={!list.some((x) => x.id === s.id)} onClose={() => setS(null)} onSave={async (x) => { await api.saveScheme(x); await load(); setS(null); }} />;
  return (
    <Modal key="list" title={t("Your own colours")} wide onClose={onClose}>
      {err && <p className="error" role="alert">{err}</p>}
      <div role="status">{told && <p className="note">{told}</p>}</div>
      {!list.length && <p className="note">{t("Make your own, or import from iTerm2, Windows Terminal, kitty, Ghostty or X resources.")}</p>}
      <ul className="list own">{list.map((x) => <li key={x.id}><Swatch s={x} /><span><b>{x.name}</b><small>{x.dark ? t("Dark") : t("Light")}</small></span>
        <button type="button" aria-label={`${t("Edit…")}: ${x.name}`} onClick={() => setS(x)}>{t("Edit…")}</button><button type="button" aria-label={`${t("Export…")} ${x.name}`} onClick={() => void quick(api.exportScheme(x.id).then((p) => (p ? `${t("Saved")}: ${p}` : "")))}>{t("Export…")}</button><button type="button" aria-label={`${t("Delete")}: ${x.name}`} onClick={() => setDrop(x)}>{t("Delete")}</button></li>)}</ul>
      <div className="two"><button type="button" data-first="" onClick={() => from(now)}>{t("New colours")}</button>
        <button type="button" onClick={() => void quick(api.importSchemes().then((n) => (n.length ? t("Imported: {names}", { names: n.slice(0, 10).join(", ") + (n.length > 10 ? " …" : "") }) : "")))}>{t("Import…")}</button></div>
      <p className="note">{t("Choose them under Settings, Appearance, or for one session or folder.")}</p>
    </Modal>
  );
}

function Pick({ label, value, set, warn }: { label: string; value: string; set: (v: string) => void; warn?: string }) {
  const [text, setText] = useState<string | null>(null);
  return <div className="colour"><span>{label}</span><input type="color" aria-label={label} value={value} onChange={(e) => { setText(null); set(e.target.value.toLowerCase()); }} />
    <input className="mono" aria-label={`${label}, #rrggbb`} value={text ?? value} maxLength={7} spellCheck={false} autoCapitalize="off" aria-invalid={text !== null}
      onChange={(e) => { const v = e.target.value.trim().toLowerCase(), c = v.startsWith("#") ? v : `#${v}`; if (isColour(c)) { setText(null); set(c); } else setText(e.target.value); }} onBlur={() => setText(null)} />
    <small className="warn">{warn}</small></div>;
}

function SchemeEditor({ first, isNew, onSave, onClose }: { first: OwnScheme; isNew: boolean; onSave: (s: OwnScheme) => Promise<void>; onClose: () => void }) {
  const [s, setS] = useState(first);
  const up = (x: Partial<OwnScheme>) => setS((old) => ({ ...old, ...x })), one = (i: number, v: string) => setS((old) => ({ ...old, colours: old.colours.map((c, k) => (k === i ? v : c)) }));
  const weak = (c: string, on = s.background, least = 3) => (contrast(c, on) < least ? t("Hard to read") : undefined);
  const c = s.colours, dim = c[8];
  return (
    <Modal key="edit" title={isNew ? t("New colours") : t("Edit colours")} wide guard onClose={onClose} onSubmit={() => onSave(s)}>
      <Row label={t("Name")}><input data-first="" required maxLength={60} value={s.name} onChange={(e) => up({ name: e.target.value })} /></Row>
      <Row label={t("Goes with")}><select value={s.dark ? "dark" : "light"} onChange={(e) => up({ dark: e.target.value === "dark" })}><option value="dark">{t("With the dark theme")}</option><option value="light">{t("With the light theme")}</option></select></Row>
      <pre className="sample" aria-hidden="true" style={{ background: s.background, color: s.foreground }}>
        <b style={{ color: c[10] }}>admin@core-1</b>:<b style={{ color: c[12] }}>~</b>$ show interfaces{"\n"}
        Gi0/1  <span style={{ color: c[4] }}>10.0.0.1</span>   <span style={{ color: c[2] }}>up</span>      <span style={{ color: c[6] }}>1000 Mb/s</span>  <span style={{ color: dim }}># uplink</span>{"\n"}
        Gi0/2  <span style={{ color: c[5] }}>10.0.0.2</span>   <span style={{ color: c[1] }}>down</span>    <span style={{ color: c[3] }}>warning</span>    <span style={{ background: s.selection }}>selected</span>{"\n"}
        <span style={{ background: s.cursor, color: s.background }}> </span></pre>
      <div className="colours">
        <Pick label={t("Background")} value={s.background} set={(v) => up({ background: v })} />
        <Pick label={t("Text")} value={s.foreground} set={(v) => up({ foreground: v })} warn={weak(s.foreground, s.background, 4.5)} />
        <Pick label={t("Cursor")} value={s.cursor} set={(v) => up({ cursor: v })} warn={weak(s.cursor)} />
        <Pick label={t("Selected text")} value={s.selection} set={(v) => up({ selection: v })} warn={weak(s.foreground, s.selection)} />
        {EIGHT.map((n, i) => <Pick key={n} label={t(n)} value={c[i]} set={(v) => one(i, v)} warn={i === 0 || i === 7 ? undefined : weak(c[i])} />)}
        {EIGHT.map((n, i) => <Pick key={n} label={t("{colour}, bright", { colour: t(n) })} value={c[i + 8]} set={(v) => one(i + 8, v)} warn={i === 0 || i === 7 ? undefined : weak(c[i + 8])} />)}
      </div>
      <p className="note">{t("Contrast under Settings, Appearance, still makes text readable.")}</p>
    </Modal>
  );
}
