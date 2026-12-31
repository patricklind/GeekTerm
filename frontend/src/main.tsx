import "@xterm/xterm/css/xterm.css";
import { createRoot } from "react-dom/client";
import { api, message } from "./api";
import { App } from "./App";
import { Guard } from "./lock";
import { setOwn } from "./schemes";
import { loadLanguage, setLanguage, setSystemLanguage } from "./i18n";
import { setShut } from "./shut";
import { Gate } from "./welcome";
import "./style.css";

// A file dropped on the window would otherwise replace the application.
addEventListener("dragover", (e) => { if (!e.defaultPrevented) { e.preventDefault(); if (e.dataTransfer) e.dataTransfer.dropEffect = "none"; } });
addEventListener("drop", (e) => e.preventDefault());

const root = createRoot(document.getElementById("root")!);
const theme = (want: string) => { document.documentElement.dataset.theme = want === "system" ? (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light") : want; };

// English is what is left if the texts cannot be read.
const speak = async (l: string) => { await loadLanguage(l).catch(() => {}); if (!setLanguage(l)) setLanguage("en"); };

async function start() {
  const setup = await api.setup();
  setSystemLanguage(setup.language);
  if (setup.need) { // nothing else can be asked for yet
    await speak("system");
    theme("system");
    return root.render(<Gate first={setup} />);
  }
  const [p, lock, own, info, fresh] = await Promise.all([api.preferences(), api.lockState(), api.schemes().catch(() => []), api.info(), api.welcome().catch(() => false)]);
  setOwn(own);
  setShut(lock.locked);
  setSystemLanguage(info.language);
  await speak(p.language);
  theme(p.theme);
  // Somebody who has asked for a host at once gets that, and the welcome another day.
  root.render(<Guard first={lock}><App initial={p} fresh={fresh && !location.hash.slice(1)} /></Guard>);
}
start().catch((e) => root.render(<p className="fatal">{message(e)}</p>));
