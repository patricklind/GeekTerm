import "@xterm/xterm/css/xterm.css";
import { createRoot } from "react-dom/client";
import { api, message } from "./api";
import { App } from "./App";
import { Guard } from "./lock";
import { setOwn } from "./schemes";
import { setLanguage, setSystemLanguage } from "./i18n";
import { setShut } from "./shut";
import "./style.css";

// A file dropped on the window would otherwise replace the application.
addEventListener("dragover", (e) => { if (!e.defaultPrevented) { e.preventDefault(); if (e.dataTransfer) e.dataTransfer.dropEffect = "none"; } });
addEventListener("drop", (e) => e.preventDefault());

const root = createRoot(document.getElementById("root")!);
Promise.all([api.preferences(), api.lockState(), api.schemes().catch(() => []), api.info()]).then(
  ([p, lock, own, info]) => {
    setOwn(own);
    setShut(lock.locked);
    setSystemLanguage(info.language);
    setLanguage(p.language);
    document.documentElement.dataset.theme = p.theme === "system" ? (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light") : p.theme;
    root.render(<Guard first={lock}><App initial={p} /></Guard>);
  },
  (e) => root.render(<p className="fatal">{message(e)}</p>),
);
