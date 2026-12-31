// What an empty window offers: the sessions, layouts and tools used most.
import { useEffect, useState } from "react";
import { api, type Item, type NamedLayout, type Tree } from "./api";
import { t } from "./i18n";
import { layoutSize } from "./logic";
import { Icon, Logo } from "./ui";

const MOST = 6;

export function Start({ fresh, tree, run, open, layout }: { /** Changes when the layouts may have. */ fresh: boolean; tree: Tree; run: (a: string) => void; open: (i: Item[]) => void; layout: (json: string) => void }) {
  const [layouts, setLayouts] = useState<NamedLayout[]>([]);
  // It is only a shortcut: the list itself says what is wrong, if anything is.
  useEffect(() => { api.layouts().then(setLayouts, () => {}); }, [fresh]);
  const none = tree.rootCount + tree.folders.length === 0;
  const recent = tree.recent.filter((i) => !tree.favorites.some((f) => f.id === i.id)).slice(0, MOST);
  const list = (title: string, items: Item[]) => items.length > 0 && <section><h2>{title}</h2><ul className="recent">{items.map((i) => <li key={i.id}><button title={t("Connect")} onClick={() => open([i])}><Icon name={i.protocol === "local" || i.protocol === "serial" ? "terminal" : "server"} />{i.name}{i.host && i.host !== i.name && <small>{i.host}</small>}</button></li>)}</ul></section>;
  return <div className="empty"><Logo />
    <p>{t("Create a session to save an address, or connect to one right away.")}</p>
    <div><button className="primary" onClick={() => run("new-session")}>{t("New session")}</button><button onClick={() => run("quick")}>{t("Quick connect")}</button><button onClick={() => run("local")}>{t("Local terminal")}</button></div>
    {none && <><p>{t("Do you have sessions in another program?")}</p><div><button onClick={() => run("import")}>{t("Import sessions…")}</button><button onClick={() => run("import-openssh")}>{t("Import from OpenSSH…")}</button><button onClick={() => run("import-putty")}>{t("Import from PuTTY…")}</button></div></>}
    <div className="lists">
      {list(t("Favorites"), tree.favorites.slice(0, MOST))}
      {list(t("Recent"), recent)}
      {layouts.length > 0 && <section><h2>{t("Layouts")}</h2><ul className="recent">{layouts.slice(0, MOST).map((x) => <li key={x.name}><button title={t("Open and connect")} onClick={() => layout(x.layout)}><Icon name="right" />{x.name}<small>{layoutSize(x.layout) === 1 ? t("1 terminal") : t("{n} terminals", { n: layoutSize(x.layout) })}</small></button></li>)}</ul></section>}
    </div>
  </div>;
}
