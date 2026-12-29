// Opens a local terminal in a real GeekTerm build, types a command through
// WebView2's keyboard input path, and checks what the terminal drew.
//   node packaging/windows/terminal.mjs [amd64|arm64]
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import net from "node:net";

const arch = process.argv[2] ?? "amd64";
const at = fs.mkdtempSync(path.join(os.tmpdir(), "geekterm-terminal-"));
const home = path.join(at, "data"), exe = path.join(at, "GeekTerm-terminal-test.exe");
fs.mkdirSync(home);
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const say = (...args) => console.log(new Date().toISOString().slice(11, 23), ...args);
async function until(what, seconds, check) {
  for (const end = Date.now() + seconds * 1000; Date.now() < end; await sleep(250)) {
    try { const value = await check(); if (value) return value; } catch {}
  }
  throw new Error(what + ": not within " + seconds + " seconds");
}
async function freePort() {
  const server = net.createServer();
  await new Promise((resolve, reject) => server.once("error", reject).listen(0, "127.0.0.1", resolve));
  const port = server.address().port;
  await new Promise((resolve) => server.close(resolve));
  return port;
}

const debug = await freePort();
// Only this temporary build exposes CDP, bound to loopback. Shipped builds do
// not get these browser arguments.
const main = path.resolve("cmd/desktop/main.go"), door = path.join(at, "main.go"), overlay = path.join(at, "overlay.json");
const source = fs.readFileSync(main, "utf8"), options = "application.WindowsOptions{";
if (source.split(options).length !== 2) throw new Error("cmd/desktop/main.go has changed; change this test too");
fs.writeFileSync(door, source.replace(options, options + "AdditionalBrowserArgs: []string{\"--remote-debugging-address=127.0.0.1\", \"--remote-debugging-port=" + debug + "\", \"--lang=en\"}, "));
fs.writeFileSync(overlay, JSON.stringify({ Replace: { [main]: door } }));
try {
  execFileSync("go", ["build", "-overlay", overlay, "-trimpath", "-tags", "production", "-ldflags", "-s -w -H windowsgui", "-o", exe, "./cmd/desktop"], { stdio: "inherit", env: { ...process.env, CGO_ENABLED: "0", GOOS: "windows", GOARCH: arch } });
} catch (error) {
  fs.rmSync(at, { recursive: true, force: true });
  throw error;
}

let ws, next = 0;
const pending = new Map();
async function connect() {
  const targets = await (await fetch("http://127.0.0.1:" + debug + "/json")).json();
  const target = targets.find((item) => item.type === "page");
  if (!target) throw new Error("WebView2 has no page target");
  const endpoint = new URL(target.webSocketDebuggerUrl);
  if (endpoint.protocol !== "ws:" || endpoint.hostname !== "127.0.0.1" || Number(endpoint.port) !== debug) throw new Error("WebView2 returned a WebSocket outside the test's loopback endpoint");
  ws = new WebSocket(endpoint);
  ws.onmessage = (event) => {
    const data = JSON.parse(event.data), result = pending.get(data.id);
    if (!result) return;
    pending.delete(data.id);
    if (data.error) result.reject(new Error(data.error.message)); else result.resolve(data);
  };
  await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject; });
}
function cdp(method, params = {}) {
  return new Promise((resolve, reject) => {
    const id = ++next, timer = setTimeout(() => { pending.delete(id); reject(new Error(method + ": no reply")); }, 5000);
    pending.set(id, { resolve: (value) => { clearTimeout(timer); resolve(value); }, reject: (error) => { clearTimeout(timer); reject(error); } });
    ws.send(JSON.stringify({ id, method, params }));
  });
}
async function page(run) {
  const expression = "(" + run.toString() + ")()";
  const result = await cdp("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
  if (result.result.exceptionDetails) throw new Error(result.result.exceptionDetails.text);
  return result.result.result?.value;
}
async function key(keyName, code, virtualKeyCode, text = "") {
  await cdp("Input.dispatchKeyEvent", { type: text ? "rawKeyDown" : "keyDown", key: keyName, code, windowsVirtualKeyCode: virtualKeyCode, nativeVirtualKeyCode: virtualKeyCode });
  if (text) await cdp("Input.dispatchKeyEvent", { type: "char", key: keyName, code, text, unmodifiedText: text, windowsVirtualKeyCode: virtualKeyCode, nativeVirtualKeyCode: virtualKeyCode });
  await cdp("Input.dispatchKeyEvent", { type: "keyUp", key: keyName, code, windowsVirtualKeyCode: virtualKeyCode, nativeVirtualKeyCode: virtualKeyCode });
}
async function typeText(text) {
  for (const char of text) {
    if (char === " ") await key(" ", "Space", 32, char);
    else {
      const upper = char.toUpperCase(), virtual = upper.charCodeAt(0);
      await key(char, "Key" + upper, virtual, char);
    }
  }
}
async function typeLine(text) {
  await typeText(text);
  await key("Enter", "Enter", 13);
}

const child = spawn(exe, [], { cwd: at, stdio: "ignore", env: { ...process.env, GEEKTERM_DATA_DIR: home } });
const childExit = new Promise((resolve) => child.once("exit", resolve));
let failed = false;
try {
  await until("the WebView2 page", 60, async () => {
    const targets = await (await fetch("http://127.0.0.1:" + debug + "/json")).json();
    return targets.find((item) => item.type === "page");
  });
  await connect();
  await until("the GeekTerm page", 30, () => page(() => document.body.innerText.includes("GeekTerm")));
  // The isolated data folder is new, so skip the first-run welcome flow.
  await until("the first-run welcome screen", 30, () => page(() => [...document.querySelectorAll("button")].some((item) => item.textContent.trim() === "Skip the rest")));
  await page(() => {
    const button = [...document.querySelectorAll("button")].find((item) => item.textContent.trim() === "Skip the rest");
    button?.click();
  });
  await until("the welcome screen to close", 20, () => page(() => !document.querySelector("dialog.welcome")?.open));
  // Keep the terminal on xterm.js's DOM renderer so the test can inspect the
  // actual rows drawn on screen; the WebGL renderer paints them into a canvas.
  await page(() => {
    const getContext = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (kind, ...args) {
      if (kind === "webgl" || kind === "webgl2" || kind === "experimental-webgl") return null;
      return getContext.call(this, kind, ...args);
    };
  });
  await until("the local terminal button", 20, () => page(() => [...document.querySelectorAll("button")].some((item) => item.textContent.trim() === "Local terminal")));
  await page(() => [...document.querySelectorAll("button")].find((item) => item.textContent.trim() === "Local terminal")?.click());
  await until("the terminal input", 30, () => page(() => {
    const input = document.querySelector(".xt .xterm-helper-textarea");
    if (!input) return false;
    input.focus();
    return true;
  }));
  await until("the local PowerShell prompt", 30, () => page(() => [...document.querySelectorAll(".xt .xterm-rows")].some((row) => row.innerText.includes("PS "))));
  await page(() => document.querySelector(".xt .xterm-helper-textarea")?.focus());
  await until("terminal keyboard focus", 5, () => page(() => document.activeElement === document.querySelector(".xt .xterm-helper-textarea")));

  const marker = "geektermkeyboardcheck";
  await typeText("echo " + marker.slice(0, -1) + "j");
  await key("Backspace", "Backspace", 8);
  await typeLine("k");
  const screen = await until("the typed command and shell output", 30, async () => {
    const value = await page(() => [...document.querySelectorAll(".xt .xterm-rows")].map((row) => row.innerText).join("\n"));
    return value.includes("echo " + marker) && value.split(marker).length >= 3 ? value : "";
  });
  if (!screen.includes("echo " + marker) || screen.split(marker).length < 3) throw new Error("the command and its output were not both visible on the terminal screen");
  say("Local terminal rendered the typed command and its output.");

  await page(() => [...document.querySelectorAll("button")].find((item) => item.textContent.trim() === "Find anything")?.click());
  await until("the command palette", 20, () => page(() => document.querySelector("dialog[open] h2")?.textContent === "Command palette"));
  for (let i = 0; i < 3; i++) await key("ArrowDown", "ArrowDown", 40);
  const selected = await page(() => document.querySelector('[role="option"][aria-selected="true"] span')?.textContent);
  if (selected !== "Find") throw new Error("ArrowDown did not select Find in the command palette: " + selected);
  await key("Enter", "Enter", 13, "\r");
  await until("the terminal find field", 20, () => page(() => document.querySelector(".find input") !== null));
  await page(() => document.querySelector(".find input")?.focus());
  await typeText(marker);
  await until("the find field to receive keyboard input", 10, () => page(() => document.querySelector(".find input")?.value === "geektermkeyboardcheck"));
  await key("Backspace", "Backspace", 8);
  await until("Backspace to edit the find field", 10, () => page(() => document.querySelector(".find input")?.value === "geektermkeyboardchec"));
  await typeText("k");
  await until("the find field to accept corrected input", 10, () => page(() => document.querySelector(".find input")?.value === "geektermkeyboardcheck"));
  await key("Escape", "Escape", 27);
  await until("the find field to close with Escape", 10, () => page(() => document.querySelector(".find") === null));
  say("Command palette arrow keys, Enter, text input and Escape worked.");
} catch (error) {
  failed = true;
  say("FAILED:", error.message);
  try { say("visible page:", (await page(() => document.body.innerText)).slice(0, 3000)); } catch {}
  try { say("application log:\n" + fs.readFileSync(path.join(home, "geekterm.log"), "utf8")); } catch {}
} finally {
  ws?.close();
  try { execFileSync("taskkill", ["/PID", String(child.pid), "/T", "/F"], { stdio: "ignore" }); } catch {}
  await new Promise((resolve) => {
    const timer = setTimeout(resolve, 5000);
    void childExit.then(() => { clearTimeout(timer); resolve(); });
  });
  if (failed) say("test data left at", at);
  else {
    for (let i = 0; i < 10; i++) {
      try { fs.rmSync(at, { recursive: true, force: true }); break; }
      catch (error) {
        if (i === 9) say("could not remove temporary test data", at, error.message);
        else await sleep(250);
      }
    }
  }
}
if (failed) process.exitCode = 1;
