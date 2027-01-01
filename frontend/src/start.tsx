// What an empty window offers: a line to write an address in, and the devices used most.
import { useEffect, useState } from "react";
import { api, type Item, type NamedLayout, type Tree } from "./api";
import { Prompt } from "./dialogs";
import { t } from "./i18n";
import { layoutSize, type Quick } from "./logic";
import { withKey } from "./shortcuts";
import { Icon, Logo } from "./ui";

const MOST = 12, LAST = 6;

export function Start({ fresh, tree, run, open, connect, layout }: { /** Changes when the layouts may have. */ fresh: boolean; tree: Tree; run: (a: string) => void; open: (i: Item[]) => void; connect: (q: Quick) => void; layout: (json: string) => void }) {
  const [layouts, setLayouts] = useState<NamedLayout[]>([]);
  // It is only a shortcut: the list itself says what is wrong, if anything is.
  useEffect(() => { api.layouts().then(setLayouts, () => {}); }, [fresh]);
  const none = tree.rootCount + tree.folders.length === 0;
  const recent = tree.recent.filter((i) => !tree.favorites.some((f) => f.id === i.id)).slice(0, LAST);
  const inside = (i: Item) => tree.folders.find((f) => f.id === i.folderId)?.name;
  const board = (title: string, children: React.ReactNode) => <section><h2>{title}</h2><ul className="board">{children}</ul></section>;
  const devices = (title: string, items: Item[]) => items.length > 0 && board(title, items.map((i) => <li key={i.id}><button className="machine" title={t("Connect")} onClick={() => open([i])}><Icon name={i.protocol === "local" || i.protocol === "serial" ? "terminal" : "server"} /><span><b>{i.name}</b>{i.host && i.host !== i.name && <small className="mono">{i.host}</small>}{inside(i) && <small>{inside(i)}</small>}</span></button></li>));
  const action = (a: string, icon: string, name: string, about: string) => <button title={`${withKey(name, a)}. ${about}`} onClick={() => run(a)}><Icon name={icon} />{name}</button>;
  return <div className="empty">{none && <Logo />}
    <h1>{t("What do you want to connect to?")}</h1>
    <Prompt onConnect={connect} open={(i) => open([i])} />
    <div className="actions">{action("new-session", "plus", t("New session"), t("A server or a switch that you connect to again."))}{action("local", "terminal", t("Local terminal"), t("A command line on this computer."))}</div>
    {none && <><p>{t("Do you have sessions in another program?")}</p><div className="actions"><button onClick={() => run("import")}>{t("Import sessions…")}</button><button onClick={() => run("import-openssh")}>{t("Import from OpenSSH…")}</button><button onClick={() => run("import-putty")}>{t("Import from PuTTY…")}</button></div></>}
    <div className="boards">
      {devices(t("Favorites"), tree.favorites.slice(0, MOST))}
      {devices(t("Recent"), recent)}
      {layouts.length > 0 && board(t("Layouts"), layouts.slice(0, LAST).map((x) => <li key={x.name}><button className="machine" title={t("Open and connect")} onClick={() => layout(x.layout)}><Icon name="right" /><span><b>{x.name}</b><small>{layoutSize(x.layout) === 1 ? t("1 terminal") : t("{n} terminals", { n: layoutSize(x.layout) })}</small></span></button></li>))}
    </div>
  </div>;
}
