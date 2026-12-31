import { useEffect, useState } from "react";
import { api, message, type Effective, type Folder, type Left, type Preview } from "./api";
import { Choice } from "./data";
import { t, terr } from "./i18n";
import { folderPaths } from "./logic";
import { CopyButton, Modal, Row } from "./ui";

/** Why something in the file did not come along. */
const why = (what: string): string => ({
  legacyAlgorithms: t("Old algorithms are not allowed yet. Allow them in each session."),
  allowPlaintext: t("Not encrypted, so it must be allowed in each session."),
  forwards: t("Port forwards are not brought along."),
  proxyCommand: t("Runs a program on this computer, so add the command yourself if you trust it."),
  agentForwarding: t("Agent forwarding is not turned on."),
  match: t("Match conditions that run a command or depend on the login are not used."),
  option: t("Settings that GeekTerm does not have."),
  key: t("Key files that are missing, or more than one for the same host."),
  login: t("Credential profiles that do not exist here. Make them with the same names first, and import again."),
  configCommand: t("A command for reading the configuration. Write it yourself."),
  noPager: t("Long output without pauses. Turn it on yourself."),
  maps: t("Keys of a session or folder. Add them yourself."),
  antiIdle: t("Text sent when nothing is typed. Turn it on yourself."),
  remoteCommand: t("Commands to run instead of a shell. Add them yourself."),
  loginSteps: t("Automatic login. Add the steps yourself."),
  jumpHost: t("Jump hosts that point at themselves or each other. These sessions connect directly."),
  route: t("Left out, because their jump host did not come along."),
  proxy: t("Connects through the proxy from the file."),
  log: t("Writes a log of everything shown."),
  charset: t("The file is not UTF-8, so it was read as Windows-1252. Look at letters such as æ, ø and å below. If they are wrong, save the file as “CSV UTF-8” and choose it again."),
  secret: t("Columns and fields that may hold passwords are not read."),
  firewall: t("Left out, because they go through a proxy or firewall that is not described in the file. They would otherwise connect directly."),
  invalid: t("Not valid, so it is left out."),
})[what] ?? what;

const comesAlong = new Set(["proxy", "log", "charset"]);

function Notes({ list }: { list: Left[] }) {
  return <div className="left">{list.map((l) => (
    <details key={l.what} open={l.what === "charset"}>
      <summary>{why(l.what)} <b>{l.count}</b></summary>
      <ul>{l.items.map((x, i) => <li key={i}>{x.name}{x.detail && <span className="mono"> {terr(x.detail)}</span>}</li>)}{l.count > l.items.length && <li>{t("and {n} more", { n: l.count - l.items.length })}</li>}</ul>
    </details>))}</div>;
}

/** The columns that a table can have, as the file is written. */
const EXAMPLE = "name,host,protocol,port,username,folder,description,tags\nsw1,192.0.2.1,ssh,22,admin,Copenhagen/Core,Main switch,cisco core";

/** What a file with sessions is for, and what is not in it. */
export function ExportDialog({ name, onClose, save }: { name?: string; onClose: () => void; save: (table: boolean) => Promise<string> }) {
  const [table, setTable] = useState(false);
  const way = (is: boolean, title: string, about: string) => <Choice name="export" on={table === is} pick={() => setTable(is)} icon={is ? "list" : "terminal"} title={title} note={about} />;
  return <Modal title={name ? t("Export the folder “{name}”", { name }) : t("Export sessions")} submit={t("Choose where to save…")} onClose={onClose} onSubmit={async () => { if (await save(table)) onClose(); }}>
    <div className="choices">{way(false, t("A file for GeekTerm"), t("Sessions and folders with their settings, for import in GeekTerm on another computer."))}
    {way(true, t("A table for a spreadsheet (CSV)"), t("Only name, address, protocol, port, user name, folder, description, tags and your own fields. It can be changed in Excel and imported again, but settings such as proxies and jump hosts are not in it."))}</div>
    {table && <p className="note">{t("Fields of your own with a name that sounds like a password, such as “key” or “token”, are left out.")}</p>}
    <p className="note">{t("Passwords, credential profiles, login steps and commands are in neither of them. To move everything, use File > Synchronise with Other Computers, or a backup.")}</p>
  </Modal>;
}

/** Where the sessions are. The files of a program say themselves what they are. */
export function ImportFrom({ onClose, read }: { onClose: () => void; read: (v: Preview) => void }) {
  const [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  const from = (what: "file" | "folder" | "openssh" | "putty") => {
    setErr(""); setBusy(true);
    api.readImport(what).then((v) => v && read(v), (e) => setErr(message(e))).finally(() => setBusy(false));
  };
  const ways: ["file" | "folder" | "openssh" | "putty", string, string][] = [
    ["file", t("A file…"), t("Settings that another terminal program has exported as XML, a table (CSV), a registry file with PuTTY sessions, or a file from GeekTerm.")],
    ["folder", t("A folder with .ini files…"), t("For terminal programs that keep each session in an .ini file. Choose the folder named Sessions. Its folders come along.")],
    ["openssh", "OpenSSH", t("The hosts in ~/.ssh/config.")],
    ["putty", "PuTTY", t("The sessions that PuTTY or KiTTY has saved on this computer.")],
  ];
  return <Modal title={t("Import sessions")} onClose={onClose}>
    <p>{t("Where are the sessions? You see what is found before anything is added. Passwords never come along.")}</p>
    {err && <p className="error" role="alert">{err}</p>}
    <div className="ways">{ways.map(([id, name, about]) => <button key={id} type="button" disabled={busy} onClick={() => from(id)}><b>{name}</b><small>{about}</small></button>)}</div>
    <details className="fold"><summary>{t("How must a table look?")}</summary>
      <p className="note">{t("The first line names the columns. Only host is needed. Put / between folders in folders. In Excel, choose Save As and “CSV UTF-8”.")}</p>
      <pre className="mono finger">{EXAMPLE}</pre><CopyButton text={EXAMPLE} label={t("Copy the example")} /></details>
  </Modal>;
}

export function ImportDialog({ v, folders, onClose, done }: { v: Preview; folders: Folder[]; onClose: () => void; done: (n: number) => void }) {
  const [folder, setFolder] = useState(v.name), [skip, setSkip] = useState(v.existing > 0);
  const [profiles, setProfiles] = useState(false), [keys, setKeys] = useState(v.source !== "geekterm"), [columns, setColumns] = useState(false);
  const [where, setWhere] = useState(""), [login, setLogin] = useState<Effective | null>(null), [inherit, setInherit] = useState(false), [err, setErr] = useState("");
  useEffect(() => {
    setLogin(null); setInherit(false);
    if (!where || where === "top") return;
    let live = true;
    api.inherited(where).then((e) => live && setLogin(e), (e) => live && setErr(message(e)));
    return () => { live = false; };
  }, [where]);
  // Folders with the same name are joined, so logins further in count too.
  const parent = new Map(folders.map((f) => [f.id, f.parentId])), inside = (id: string) => { for (let at = parent.get(id), n = 0; at !== undefined && n < 64; at = parent.get(at), n++) if (at === (where === "top" ? "" : where)) return true; return false; };
  const logins = !!where && (!!login && !!(login.credentialId || login.key || login.agentForwarding) || v.folders > 0 && folders.some((f) => (f.settings.credentialId || f.settings.key || f.settings.agentForwarding) && inside(f.id)));
  const along = v.left.filter((l) => comesAlong.has(l.what)), out = v.left.filter((l) => !comesAlong.has(l.what));
  return (
    <Modal title={t("Import sessions")} submit={t("Import")} disabled={!where && !folder.trim()} onClose={onClose} wide
      onSubmit={async () => { const n = await api.import(v.id, { folder, where, inherit, skipExisting: skip, profiles, keys, columns }); onClose(); done(n); }}>
      <p>{t("Found: {n} sessions and {m} folders.", { n: v.sessions, m: v.folders })} {t("Nothing you have is changed.")}</p>
      {err && <p className="error" role="alert">{err}</p>}
      <Row label={t("Put them in")} hint={where ? t("Folders with the same name are used, and their settings count.") : undefined}><select value={where} onChange={(e) => setWhere(e.target.value)}><option value="">{t("A new folder")}</option><option value="top">{t("(top level)")}</option>{folderPaths(folders).map((f) => <option key={f.id} value={f.id}>{f.path}</option>)}</select></Row>
      {logins && <Row label={t("Use the logins of my folders")} hint={t("The hosts in the file will be sent the login of the folder they end in, and get its agent forwarding. Only do this with a file you trust.")}><input type="checkbox" checked={inherit} onChange={(e) => setInherit(e.target.checked)} /></Row>}
      {!where && <Row label={t("New folder")}><input value={folder} onChange={(e) => setFolder(e.target.value)} spellCheck={false} /></Row>}
      {v.existing > 0 && <Row label={t("Skip known sessions")} hint={t("{n} have the same name, protocol and host as one you have.", { n: v.existing })}><input type="checkbox" checked={skip} onChange={(e) => setSkip(e.target.checked)} /></Row>}
      {v.keys.length > 0 && <Row label={v.source === "geekterm" ? t("Use the SSH keys the file names") : t("Create credential profiles")} hint={`${v.source === "geekterm" ? t("The hosts in the file will be offered these keys of yours:") : t("For these keys and agents:")} ${v.keys.join(", ")}`}><input type="checkbox" checked={keys} onChange={(e) => setKeys(e.target.checked)} /></Row>}
      {v.profiles.length > 0 && <Row label={t("Use my credential profiles")} hint={`${t("The hosts in the file will be sent your logins. Only do this with a file you trust.")} ${v.profiles.join(", ")}`}><input type="checkbox" checked={profiles} onChange={(e) => setProfiles(e.target.checked)} /></Row>}
      {v.columns.length > 0 && <Row label={t("Keep other columns")} hint={`${t("Only if none of them hold passwords. They are saved as plain text:")} ${v.columns.join(", ")}`}><input type="checkbox" checked={columns} onChange={(e) => setColumns(e.target.checked)} /></Row>}
      {along.length > 0 && <><h3>{t("Worth knowing")}</h3><Notes list={along} /></>}
      {out.length > 0 && <><h3>{t("Not brought along")}</h3><Notes list={out} /></>}
    </Modal>
  );
}
