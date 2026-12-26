import "@xterm/xterm/css/xterm.css";
import { createRoot } from "react-dom/client";
import { api, message } from "./api";
import { App } from "./App";
import "./style.css";

const root = createRoot(document.getElementById("root")!);
api.preferences().then(
  (p) => root.render(<App initial={p} />),
  (e) => root.render(<p className="fatal">{message(e)}</p>),
);
