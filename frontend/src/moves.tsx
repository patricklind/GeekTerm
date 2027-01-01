// Files without a file server at the other end: through the terminal itself,
// and with the TFTP server.
import { useEffect, useState, type ReactNode } from "react";
import { Events } from "@wailsio/runtime";
import { api, message, type Move, type TftpEvent, type TftpState } from "./api";
import { stripKey } from "./areas";
import { t, terr } from "./i18n";
import { bytes, showHidden } from "./logic";
import { shortcut } from "./shortcuts";
import { CopyButton, Icon, Modal, Row, usePace } from "./ui";

/** Those that run now, by terminal. ended is told of each when it is over. */
export function useMoves(ended: (m: Move) => void): Record<string, Move> {
  const [all, setAll] = useState<Record<string, Move>>({});
  useEffect(() => Events.On("modem", (e) => {
    const m = e.data as Move;
    setAll(({ [m.term]: _, ...rest }) => (m.state === "running" ? { ...rest, [m.term]: m } : rest));
    if (m.state !== "running") ended(m);
  }), [ended]);
  return all;
}

/** Buttons under a terminal, which one key reaches from it. back gives the keyboard to the terminal again. */
export function Strip({ back, children, kind = "moving", label = t("File through the terminal") }: { back: () => void; children: ReactNode; kind?: string; label?: string }) {
  const key = (e: React.KeyboardEvent) => { const all = [...e.currentTarget.querySelectorAll("button")]; stripKey(e, all, all.indexOf(e.target as HTMLButtonElement), back); };
  return <div className={kind} role="group" aria-label={label} title={kind === "moving" ? reach() : reachAbove()} onKeyDown={key}>{children}</div>;
}
/** How the keyboard gets to those buttons. */
export const reach = () => t("{key} goes to the buttons under the terminal", { key: shortcut("next-area") });
export const reachAbove = () => t("{key} goes to the buttons above the terminal", { key: shortcut("next-area") });

/** What is shown under a terminal that has given its connection to a file. */
export function MoveStrip({ m, back, onError }: { m: Move; back: () => void; onError: (e: unknown) => void }) {
  const left = usePace(m.done, m.size, !!m.name);
  const part = m.size > 0 ? Math.min(100, Math.floor(m.done / m.size * 100)) : -1;
  const what = !m.name ? t("Waiting for the other end…") : m.up ? t("Sending {name}", { name: showHidden(m.name) }) : t("Receiving {name}", { name: showHidden(m.name) });
  return (
    <Strip back={back}>
      <span className="clip">{what}</span>
      {m.name && part >= 0 && <progress max={100} value={part} aria-label={what} />}
      {m.name && <small>{bytes(m.done)}{part >= 0 && ` · ${part} %`}{left && ` · ${left}`}</small>}
      <span className="grow" /><small>{m.name ? t("Typing is not sent meanwhile.") : t("Not started at the other end? Press Cancel, start it there, and try again.")}</small>
      <button onClick={() => void api.stopMove(m.id).catch(onError)}>{t("Cancel")}</button>
    </Strip>
  );
}

export const offerText = (dir: string) => (dir === "receive" ? t("The other end wants to send files (Zmodem).") : t("The other end waits for files (Zmodem)."));
/** The other end has started a transfer by itself. */
export function OfferStrip({ dir, back, yes, no }: { dir: "send" | "receive"; back: () => void; yes: () => void; no: () => void }) {
  return (
    <Strip back={back}>
      <span>{offerText(dir)}</span><span className="grow" />
      <button className="primary" onClick={yes}>{dir === "receive" ? t("Choose a folder…") : t("Choose files…")}</button><button onClick={no}>{t("No")}</button>
    </Strip>
  );
}

type Way = "zmodem" | "kermit" | "kermit-7" | "ymodem" | "xmodem-1k" | "xmodem" | "text" | "raw";
let last: { up: boolean; way: Way } = { up: true, way: "zmodem" };

export function MoveDialog({ term, title, text, onClose }: { term: string; title: string; text: (text: string) => void; onClose: () => void }) {
  const [up, setUp] = useState(last.up), [way, setWay] = useState<Way>(last.way), [name, setName] = useState("");
  const first = t("Start the transfer on the equipment first, and continue here within half a minute."), speed = t("If it is told to use another speed, the session must use it too. 9600 baud takes about 20 minutes for 1 MB.");
  const kermit = up ? t("For older equipment. Start RECEIVE in its Kermit first, for a file that is not text with SET FILE TYPE BINARY.") : t("For older equipment. Start SEND with the names of the files in its Kermit first.");
  const ways: [Way, string, string][] = [
    ["zmodem", "Zmodem", up ? t("Start “rz” on the server first. The best choice where there is one.") : t("Start “sz” with the names of the files on the server first. GeekTerm also notices it by itself.")],
    ["ymodem", "Ymodem", `${first} ${speed}`],
    ["kermit", "Kermit", kermit], ["kermit-7", t("Kermit, seven bits"), `${t("For lines that lose the eighth bit of every byte. Slower.")} ${kermit}`],
    ["xmodem-1k", "Xmodem-1K", `${first} ${speed} ${up ? "" : t("The file may get up to {n} extra characters at the end.", { n: 1023 })}`],
    ["xmodem", "Xmodem", `${t("The oldest, for boot loaders.")} ${first} ${speed} ${t("The file may get up to {n} extra characters at the end.", { n: 127 })}`],
    ...(up ? [["text", t("As text"), t("Types a text file, at the speed set for pasting in the session. Useful for configurations.")], ["raw", t("As it is"), t("Sends the file's bytes and nothing else. Nothing checks that they arrive.")]] as [Way, string, string][] : [])];
  const more = new Set<Way>(["kermit", "kermit-7", "xmodem-1k", "raw"]), option = ([w, n]: [Way, string, string]) => <option key={w} value={w}>{n}</option>;
  const now = ways.find(([w]) => w === way) ?? ways[0];
  const start = now[0] !== "text" && now[0] !== "raw", x = /^[xy]modem$/.exec(now[0])?.[0];
  const example = now[0] === "zmodem" ? (up ? t("On a Linux server, type rz. GeekTerm then asks for the files by itself.") : "") : x ? t("On Cisco, for example: {command}", { command: up ? `copy ${x}: flash:${t("name.bin")}` : `copy flash:${t("name.bin")} ${x}:` }) : "";
  const go = async () => {
    last = { up, way: now[0] };
    if (now[0] === "text") {
      const f = await api.textFile();
      if (!f) return;
      onClose();
      return text(f.text);
    }
    if (await (up ? api.sendMove(term, now[0]) : api.receiveMove(term, now[0], name))) onClose();
  };
  return (
    <Modal title={t("File through {name}", { name: title })} submit={up ? t("Choose what to send…") : t("Choose a folder…")} onClose={onClose} onSubmit={go}>
      <p className="note">{t("For equipment on a serial port, and servers that SFTP cannot reach.")}</p>
      {start && <p>{t("1. Close this window and start the transfer in the terminal. 2. Open it again and choose the file.")}{example && <><br />{example}</>}</p>}
      <Row label={t("Direction")}><select data-first="" value={up ? "up" : "down"} onChange={(e) => setUp(e.target.value === "up")}><option value="up">{t("Send to the equipment")}</option><option value="down">{t("Receive from the equipment")}</option></select></Row>
      <Row label={t("Method")} hint={now[2]}><select value={now[0]} onChange={(e) => setWay(e.target.value as Way)}>{ways.filter(([w]) => !more.has(w)).map(option)}<optgroup label={t("More methods")}>{ways.filter(([w]) => more.has(w)).map(option)}</optgroup></select></Row>
      {!up && now[0].startsWith("xmodem") && <Row label={t("File name")} hint={t("Xmodem does not send one.")}><input value={name} placeholder="xmodem.bin" maxLength={120} spellCheck={false} onChange={(e) => setName(e.target.value)} /></Row>}
    </Modal>
  );
}

// ---- TFTP ----
export function useTftp(): boolean {
  const [on, setOn] = useState(false);
  useEffect(() => { api.tftp().then((x) => setOn(x.on), () => {}); return Events.On("tftp-state", (e) => setOn(e.data as boolean)); }, []);
  return on;
}

export function TftpDialog({ onClose }: { onClose: () => void }) {
  const [x, setX] = useState<TftpState | null>(null), [port, setPort] = useState("69"), [allow, setAllow] = useState(""), [write, setWrite] = useState(false), [err, setErr] = useState(""), [busy, setBusy] = useState(false);
  const fail = (e: unknown) => setErr(message(e));
  const load = (fields = false) => api.tftp().then((v) => { setX(v); if (fields || v.on) { setPort(String(v.settings.port)); setAllow(v.settings.allow); setWrite(v.settings.write); } }, fail);
  useEffect(() => {
    void load(true);
    const a = Events.On("tftp-state", (e) => { if (!e.data) setWrite(false); void load(); });
    const b = Events.On("tftp", (e) => { const v = e.data as TftpEvent; setX((s) => s && { ...s, log: s.log.some((y) => y.id === v.id) ? s.log.map((y) => (y.id === v.id ? v : y)) : [...s.log, v].slice(-200) }); });
    return () => { a(); b(); };
  }, []);
  const act = (p: Promise<unknown>) => { setBusy(true); setErr(""); void p.then(() => load(), fail).finally(() => setBusy(false)); };
  if (!x) return <Modal title={t("TFTP server")} onClose={onClose}>{err && <p className="error" role="alert">{err}</p>}</Modal>;
  const states = { running: "", done: t("Finished"), failed: t("Failed"), refused: t("Refused") };
  return (
    <Modal title={t("TFTP server")} wide onClose={onClose} extra={x.on ? <button type="button" disabled={busy} onClick={() => act(api.stopTftp())}>{t("Stop the server")}</button> : <button type="button" className="primary" disabled={busy || !x.settings.folder} onClick={() => act(api.startTftp(Number(port), allow, write))}>{t("Start the server")}</button>}>
      {err && <p className="error" role="alert">{err}</p>}
      <p className="note">{t("Lets equipment fetch firmware and configurations from a folder on this computer. TFTP has no login and no encryption: everyone in the networks below can read the files. The server only runs until you stop it, close GeekTerm, or an hour has passed without use.")}</p>
      <p className={x.on ? "state on" : "state"} role="status"><i className={`dot ${x.on ? "connected" : "closed"}`} /> {x.on ? t("Running") : t("Stopped")}</p>
      {x.on && x.addresses.length > 0 && <Row label={t("Addresses of this computer")} hint={t("Use the address that is on the same network as the equipment. On Cisco, for example: {command}", { command: `copy tftp://${x.addresses[0]}/${t("name.bin")} flash:` })}>{x.addresses.map((a) => <div key={a} className="acts"><span className="mono">{a}</span><CopyButton text={a} label={`${t("Copy")}: ${a}`} onError={fail} /></div>)}</Row>}
      <Row label={t("Folder")} hint={t("Use one with nothing else in it.")}><div className="split"><input data-first="" readOnly value={x.settings.folder} placeholder={t("None chosen")} /><button type="button" disabled={x.on || busy} onClick={() => act(api.tftpFolder())}>{t("Choose…")}</button></div></Row>
      <Row label={t("Networks that may use it")} hint={x.on ? undefined : t("The usual private networks are already here. Add a single address, such as 192.0.2.10, or a network, such as 192.0.2.0/24.")}><input className="mono" disabled={x.on} value={allow} spellCheck={false} onChange={(e) => setAllow(e.target.value)} /></Row>
      <Row label={t("Port")} hint={port === "69" ? undefined : t("Most equipment can only use port 69.")}><input type="number" min={1} max={65535} disabled={x.on} value={port} onChange={(e) => setPort(e.target.value)} /></Row>
      <Row label={t("Equipment may also save files here")} hint={t("Files that exist are never replaced. This is turned off again when the server stops.")}><input type="checkbox" disabled={x.on} checked={write} onChange={(e) => setWrite(e.target.checked)} /></Row>
      {x.log.length > 0 && <ul className="list tftp" aria-label={t("Transfers")}>{x.log.toReversed().map((e) => <li key={e.id}><span><b>{showHidden(e.name)}</b><small>{e.up ? t("from {peer}", { peer: e.peer }) : t("to {peer}", { peer: e.peer })} · {bytes(e.done)}{e.size > 0 && e.state === "running" && ` · ${Math.min(100, Math.floor(e.done / e.size * 100))} %`}</small>{e.error && <small className={e.state === "done" ? "" : "error"}>{terr(e.error)}</small>}</span><small>{states[e.state]}</small></li>)}</ul>}
      {x.on && !x.log.length && <p className="note">{t("Nothing has asked for a file yet. If the equipment gets no answer, the firewall of this computer may be in the way.")}</p>}
    </Modal>
  );
}

/** Shown while the server runs, so that it is not forgotten. */
export const TftpSign = ({ open }: { open: () => void }) => <button className="sign" onClick={open}><Icon name="up" />{t("TFTP server is running")}</button>;
