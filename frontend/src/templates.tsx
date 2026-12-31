// Templates: what a new session can begin with.
import { useEffect, useState } from "react";
import { api, message, type Session, type Template } from "./api";
import { t } from "./i18n";
import { Modal, Row } from "./ui";

/** Name a session as a template. One with the same name is replaced. */
export function SaveTemplateDialog({ from, onClose, done }: { from: Session; onClose: () => void; done: () => void }) {
  const [name, setName] = useState(from.name), [list, setList] = useState<Template[]>([]), [err, setErr] = useState("");
  useEffect(() => { api.templates().then(setList, (e) => setErr(message(e))); }, []);
  const old = list.find((x) => x.name.toLowerCase() === name.trim().toLowerCase());
  return (
    <Modal title={t("Save as template")} submit={old ? t("Replace") : t("Save")} onClose={onClose} onSubmit={async () => { await api.saveTemplate({ id: old?.id ?? "", name, session: from }); onClose(); done(); }}>
      {err && <p className="error" role="alert">{err}</p>}
      <Row label={t("Name")} hint={old ? t("There is a template with that name. It is replaced.") : undefined}><input data-first="" required maxLength={128} value={name} onChange={(e) => setName(e.target.value)} spellCheck={false} /></Row>
      <p className="note">{t("It keeps the settings, login profile, description and tags, but not the name and address. Permission for old algorithms or no encryption is not kept: you give that in each session.")}</p>
    </Modal>
  );
}

export function TemplatesDialog({ use, onClose }: { use: (x: Template) => void; onClose: () => void }) {
  const [list, setList] = useState<Template[] | null>(null), [drop, setDrop] = useState<Template | null>(null), [edit, setEdit] = useState<Template | null>(null), [err, setErr] = useState("");
  const load = async () => { setList(await api.templates()); setErr(""); };
  useEffect(() => { load().catch((e) => setErr(message(e))); }, []);
  if (drop) return (
    <Modal key="drop" title={t("Delete the template “{name}”?", { name: drop.name })} submit={t("Delete")} danger describe onClose={() => setDrop(null)} onSubmit={async () => { await api.deleteTemplate(drop.id); await load(); setDrop(null); }}>
      <p>{t("Sessions that were made from it stay as they are.")}</p>
    </Modal>
  );
  if (edit) return (
    <Modal key="edit" title={t("Rename template")} submit={t("Save")} guard onClose={() => setEdit(null)} onSubmit={async () => { await api.saveTemplate(edit); await load(); setEdit(null); }}>
      <Row label={t("Name")}><input data-first="" required maxLength={128} value={edit.name} onChange={(e) => setEdit({ ...edit, name: e.target.value })} spellCheck={false} /></Row>
    </Modal>
  );
  return (
    <Modal key="list" title={t("Templates")} onClose={onClose} wide>
      {err && <p className="error" role="alert">{err}</p>}
      {list?.length === 0 && <p className="note">{t("No templates yet.")}</p>}
      <ul className="list">{list?.map((x) => <li key={x.id}><span><b>{x.name}</b><small>{[x.session.protocol.toUpperCase(), x.session.settings.username, x.session.tags.join(", ")].filter(Boolean).join(" · ")}</small></span>
        <button type="button" aria-label={`${t("New session…")}: ${x.name}`} onClick={() => use(x)}>{t("New session…")}</button><button type="button" aria-label={`${t("Rename…")}: ${x.name}`} onClick={() => setEdit(x)}>{t("Rename…")}</button><button type="button" aria-label={`${t("Delete")}: ${x.name}`} onClick={() => setDrop(x)}>{t("Delete")}</button></li>)}</ul>
      <p className="note">{t("Point at a session, press the button with three dots and choose Save as template. Then choose the template when you make a new session. Save one with the same name to change it.")}</p>
    </Modal>
  );
}
