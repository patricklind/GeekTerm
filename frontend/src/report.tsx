// Writing a bug report. It becomes an issue on GitHub, which everyone can read.
import { useEffect, useState } from "react";
import { api, type ReportState } from "./api";
import { t } from "./i18n";
import { risks } from "./logic";
import { Modal, Row } from "./ui";

const HOLE = "https://github.com/patricklind/GeekTerm/security/advisories/new";
const warn = (r: ReturnType<typeof risks>[number]) => ({
  address: t("There seems to be an IP address in the text."),
  secret: t("There seems to be a password or a key in the text."),
})[r];

export function ReportDialog({ onClose }: { onClose: () => void }) {
  const [state, setState] = useState<ReportState | null>(null), [title, setTitle] = useState(""), [text, setText] = useState(""), [made, setMade] = useState(""), [opened, setOpened] = useState(false);
  useEffect(() => { api.report().then(setState, () => setState({ direct: false, version: "", system: "" })); }, []);
  const found = risks(`${title}\n${text}`);

  if (made) return (
    <Modal key="made" title={t("Thank you for the report")} onClose={onClose}
      extra={<button type="button" onClick={() => void api.openURL(made).catch(() => {})}>{t("Show it on GitHub")}</button>}>
      <p role="status">{t("It is report number {n}. You need not do more.", { n: made.split("/").pop()! })}</p>
    </Modal>
  );
  return (
    <Modal title={t("Report a bug")} onClose={onClose} guard={!opened} wide disabled={!state || !title.trim() || !text.trim()}
      submit={state?.direct ? t("Send") : t("Continue on GitHub")} also={state?.direct ? t("Use GitHub instead") : undefined}
      onSubmit={async (browser) => {
        if (state!.direct && !browser) return setMade(await api.sendReport(title, text));
        await api.browseReport(title, text);
        setOpened(true);
      }}>
      <p>{t("Everyone can read a report. Leave out passwords, keys, addresses and the names of customers and equipment.")}</p>
      <Row label={t("What went wrong")}><input data-first="" value={title} maxLength={120} required placeholder={t("In a few words")} onChange={(e) => setTitle(e.target.value)} /></Row>
      <Row label={t("How did it happen")} hint={t("What you did, what you expected, and what happened instead.")}><textarea rows={8} value={text} maxLength={4000} required onChange={(e) => setText(e.target.value)} /></Row>
      <div role="status">{found.map((r) => <p key={r} className="error">{warn(r)}</p>)}</div>
      {state && <p className="note">{t("Sent with it: GeekTerm {version}, {system}. Nothing else.", { version: state.version, system: state.system })} {state.direct ? t("You need no account.") : t("GitHub opens in your browser with the report filled in. You send it there, and need an account.")}</p>}
      {opened && <p role="status">{t("GitHub is open in your browser. The report is sent when you press the button there.")}</p>}
      <p className="note">{t("Is it a hole in the security? Then do not write it here.")} <button type="button" className="link" onClick={() => void api.openURL(HOLE).catch(() => {})}>{t("Report it privately")}</button></p>
    </Modal>
  );
}
