// A new version of GeekTerm: what it is, fetching it, and starting it.
import { useEffect, useState } from "react";
import { api, message, type Info, type UpdateState } from "./api";
import { t, terr } from "./i18n";
import { RELEASES } from "./settings";
import { Modal } from "./ui";

/** The notes of a version without the marks of Markdown, as text and never as HTML. */
export const plain = (notes: string) => notes
  .replace(/^#{1,6} +/gm, "").replace(/^( *)[-*] +/gm, "$1• ")
  .replace(/\*\*([^*\n]+)\*\*/g, "$1").replace(/`([^`\n]+)`/g, "$1");

export function UpdateDialog({ x, ask, open, onClose }: { x: UpdateState | null; /** Nothing has been chosen, so nothing is done by itself. */ ask: boolean; open: (action: string) => void; onClose: () => void }) {
  const [info, setInfo] = useState<Info | null>(null), [err, setErr] = useState("");
  const state = x?.state ?? "idle", bad = err || (x?.error ? terr(x.error) : "");
  const act = (f: () => Promise<void>) => { setErr(""); f().catch((e) => setErr(message(e))); };
  useEffect(() => {
    api.info().then(setInfo, () => {});
    if (!ask && (state === "idle" || state === "latest")) act(api.checkUpdate);
  }, []);
  const news = !!x?.version;
  return (
    <Modal title={t("New versions of GeekTerm")} onClose={onClose} cancel={t("Close")} className="update"
      extra={<button type="button" onClick={() => open("settings")}>{t("Settings…")}</button>}>
      <p className="note">{t("This is version {version}.", { version: info?.version ?? "" })}</p>
      {ask && state !== "off" && <div className="choose">
        <p>{t("Shall GeekTerm look for new versions of itself? It asks GitHub once a day, and sends nothing about you or your sessions. You always decide when it restarts.")}</p>
        <div className="acts">{([["tell", t("Yes, and tell me")], ["fetch", t("Yes, and fetch them")], ["off", t("No")]] as const).map(([k, name]) => <button type="button" key={k} onClick={() => act(async () => { await api.changePreferences({ updates: k }); if (k !== "off") await api.checkUpdate(); })}>{name}</button>)}</div>
      </div>}
      <div role="status">
        {state === "off" && <p>{t("This copy of GeekTerm cannot look for updates. It was built without the key that new versions are signed with.")}</p>}
        {state === "checking" && <p>{t("Looking for a new version…")}</p>}
        {state === "latest" && <p>{t("You have the newest version.")}</p>}
        {state === "available" && <p><strong>{t("Version {version} is out", { version: x!.version })}</strong></p>}
        {state === "fetching" && <p>{t("Fetching version {version}…", { version: x!.version })}</p>}
        {state === "ready" && <p><strong>{t("Version {version} is ready.", { version: x!.version })}</strong> {t("GeekTerm closes and opens again. Your tabs come back as you have chosen.")}{x!.admin && " " + t("It is installed for all users, so Windows asks for an administrator.")}</p>}
        {state === "restarting" && <p>{t("GeekTerm restarts…")}</p>}
      </div>
      {state === "fetching" && <progress max={100} value={x!.percent} aria-label={t("Fetching version {version}…", { version: x!.version })} />}
      {bad && <p className="error" role="alert">{bad}</p>}
      {news && x!.cannot && <p className="note">{terr(x!.cannot)}</p>}
      {news && x!.notes && <pre className="news" tabIndex={0} aria-label={t("What is new")}>{plain(x!.notes)}</pre>}
      <div className="acts">
        {state === "available" && !x!.cannot && <button type="button" className="primary" onClick={() => act(api.fetchUpdate)}>{t("Fetch the new version")}</button>}
        {state === "fetching" && <button type="button" onClick={() => act(api.cancelUpdate)}>{t("Stop")}</button>}
        {state === "ready" && <button type="button" className="primary" onClick={() => act(api.restartUpdate)}>{t("Restart now")}</button>}
        {(state === "idle" || state === "latest" || state === "available") && <button type="button" onClick={() => act(api.checkUpdate)}>{state !== "idle" ? t("Look again") : t("Look now")}</button>}
        {state === "off" && <button type="button" onClick={() => act(() => api.openURL(RELEASES))}>{t("Open the page…")}</button>}
        {news && x!.page && <button type="button" onClick={() => act(() => api.openURL(x!.page))}>{t("Open the page of the version")}</button>}
      </div>
    </Modal>
  );
}
