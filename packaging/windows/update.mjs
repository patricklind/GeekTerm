// Updates a real GeekTerm on Windows: it finds a new version on a server on this
// computer, fetches it, closes, is replaced and opens again. A key made for the
// purpose signs the new version.
//   node packaging/windows/update.mjs [amd64|arm64]
import { execFileSync, spawn } from "node:child_process";
import { createHash, generateKeyPairSync } from "node:crypto";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { assertPEArchitecture } from "./pe.mjs";

const arch = process.argv[2] ?? "amd64", port = 8123, debug = 9224, version = "99.0.0";
const at = fs.mkdtempSync(path.join(os.tmpdir(), "geekterm-update-"));
const home = path.join(at, "data"), dir = path.join(at, "Geek Term"), files = path.join(at, "release"), exe = path.join(dir, "GeekTerm.exe");
for (const d of [home, dir, files]) fs.mkdirSync(d);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const sum = (f) => createHash("sha256").update(fs.readFileSync(f)).digest("hex");
const say = (...a) => console.log(new Date().toISOString().slice(11, 23), ...a);
async function until(what, seconds, f) {
  for (const end = Date.now() + seconds * 1000; Date.now() < end; await sleep(250)) {
    try { const x = await f(); if (x) return x; } catch {}
  }
  throw new Error(`${what}: not within ${seconds} seconds`);
}

// Both programs are the same but for some bytes at the end, which Windows ignores.
const { publicKey, privateKey } = generateKeyPairSync("ed25519");
const raw = (k, part) => Buffer.from(k.export({ format: "jwk" })[part], "base64url").toString("base64");
const pkg = "github.com/geekterm/geekterm/internal/update";
const flags = `-X ${pkg}.Key=${raw(publicKey, "x")} -X ${pkg}.Base=http://127.0.0.1:${port}`;
// The window can be driven only in this build. The real one has no such door, and
// Wails refuses to open it from outside.
const main = path.resolve("cmd/desktop/main.go"), door = path.join(at, "main.go"), overlay = path.join(at, "overlay.json");
const source = fs.readFileSync(main, "utf8"), options = "application.WindowsOptions{";
if (source.split(options).length !== 2) throw new Error("cmd/desktop/main.go has changed; change this test too");
fs.writeFileSync(door, source.replace(options, `${options}AdditionalBrowserArgs: []string{"--remote-debugging-address=127.0.0.1", "--remote-debugging-port=${debug}", "--lang=en"}, `));
fs.writeFileSync(overlay, JSON.stringify({ Replace: { [main]: door } }));
execFileSync("go", ["build", "-overlay", overlay, "-trimpath", "-tags", "production", "-ldflags", `-s -w -H windowsgui ${flags}`, "-o", exe, "./cmd/desktop"], { stdio: "inherit", env: { ...process.env, CGO_ENABLED: "0", GOARCH: arch } });
for (const target of ["amd64", "arm64"]) {
  const built = target === arch ? exe : path.join(at, `GeekTerm-${target}.exe`);
  if (target !== arch) execFileSync("go", ["build", "-overlay", overlay, "-trimpath", "-tags", "production", "-ldflags", `-s -w -H windowsgui ${flags}`, "-o", built, "./cmd/desktop"], { stdio: "inherit", env: { ...process.env, CGO_ENABLED: "0", GOARCH: target } });
  assertPEArchitecture(fs.readFileSync(built), target, built);
  fs.writeFileSync(path.join(files, `GeekTerm-${version}-windows-${target}.exe`), Buffer.concat([fs.readFileSync(built), Buffer.from("the new version")]));
}
for (const n of ["macos.zip", "setup.exe", "x64.msi", "arm64.msi"]) fs.writeFileSync(path.join(files, `GeekTerm-${version}-${n}`), "not used");
fs.writeFileSync(path.join(at, "notes"), "A version for trying");
execFileSync("go", ["run", "-ldflags", flags, "./packaging/release", "sign", version, files, path.join(at, "notes")], { stdio: "inherit", env: { ...process.env, UPDATE_KEY: raw(privateKey, "d") } });
const before = sum(exe), wanted = sum(path.join(files, `GeekTerm-${version}-windows-${arch}.exe`));

const server = http.createServer((q, r) => {
  say("asked for", q.url);
  const f = path.join(files, path.basename(q.url));
  if (!fs.existsSync(f)) return r.writeHead(404).end();
  r.writeHead(200, { "Content-Length": fs.statSync(f).size });
  fs.createReadStream(f).pipe(r);
}).listen(port, "127.0.0.1");

const running = () => JSON.parse(execFileSync("powershell", ["-NoProfile", "-Command", "ConvertTo-Json -Compress @(Get-Process GeekTerm -ErrorAction SilentlyContinue | Select-Object Id, Path, @{n='Title';e={$_.MainWindowTitle}})"], { encoding: "utf8" }).trim() || "[]").filter((p) => p.Path?.toLowerCase() === exe.toLowerCase());

// page runs a function in the window of the program.
async function page(run, ...values) {
  // This computer only; the debugging port has no HTTPS.
  // nosemgrep: typescript.react.security.react-insecure-request.react-insecure-request
  const t = (await (await fetch(`http://127.0.0.1:${debug}/json`)).json()).find((x) => x.type === "page");
  if (!t) throw new Error("WebView2 has no page target");
  const endpoint = new URL(t.webSocketDebuggerUrl);
  if (endpoint.protocol !== "ws:" || endpoint.hostname !== "127.0.0.1" || Number(endpoint.port) !== debug) throw new Error("WebView2 returned a WebSocket outside the test's loopback endpoint");
  const ws = new WebSocket(endpoint);
  // One question at a time.
  let last = 0, answer = () => {};
  ws.onmessage = (m) => { const d = JSON.parse(m.data); if (d.id === last) answer(d); };
  const ask = (method, params) => Promise.race([
    new Promise((ok) => { answer = ok; ws.send(JSON.stringify({ id: ++last, method, params })); }),
    sleep(5000).then(() => { throw new Error("no answer"); }),
  ]);
  try {
    await new Promise((ok, no) => { ws.onopen = ok; ws.onerror = no; });
    const { objectId } = (await ask("Runtime.evaluate", { expression: "document" })).result.result;
    const done = await ask("Runtime.callFunctionOn", { objectId, functionDeclaration: String(run), arguments: values.map((value) => ({ value })), awaitPromise: true, returnByValue: true });
    return done.result.result?.value;
  } finally { ws.close(); }
}
const press = (name) => page((name) => { const b = [...document.querySelectorAll("button")].find((b) => b.textContent.trim() === name); b?.click(); return !!b; }, name);
const text = () => page(() => document.body.innerText);

let failed = false;
try {
  const p = spawn(exe, [], { cwd: at, stdio: "ignore", env: { ...process.env, GEEKTERM_DATA_DIR: home } });
  let ended = 0;
  p.on("exit", (code) => { ended = Date.now(); say("the old one ended with", code); });
  await until("the window", 60, text);
  await sleep(2000);
  await page(() => { location.hash = "update"; location.reload(); });
  await until("the choice", 20, () => press("Yes, and tell me"));
  await until("the new version", 30, () => press("Fetch the new version"));
  await until("fetching", 60, () => press("Restart now"));
  say("restart asked for");
  await until("the old one to end", 30, () => ended);
  await until("the new one in its place", 45, () => sum(exe) === wanted);
  const now = await until("the new one to open", 45, () => running().find((x) => x.Id !== p.pid && x.Title));
  say("open again:", now);
  await until("the new window", 45, text);
  // The new program removes the old one.
  await until("nothing left behind", 20, () => fs.readdirSync(dir).join() === "GeekTerm.exe");
  say("GeekTerm was updated.");
} catch (e) {
  failed = true;
  say("FAILED:", e.message);
  try { say("the window says:", (await text())?.slice(0, 3000)); } catch (e) { say("the window cannot be asked:", e.message); }
} finally {
  say("program:", { [before]: "old", [wanted]: "new" }[fs.existsSync(exe) ? sum(exe) : ""] ?? "missing or damaged");
  try { say("running:", running()); } catch (e) { say(e.message); }
  say("folder:", fs.readdirSync(dir));
  for (const f of fs.readdirSync(os.tmpdir()).filter((n) => /^wails-update-.*\.log$/.test(n))) say(f, "\n" + fs.readFileSync(path.join(os.tmpdir(), f), "utf8"));
  try { say("log:\n" + fs.readFileSync(path.join(home, "geekterm.log"), "utf8")); } catch {}
  for (const p of running()) try { process.kill(p.Id); } catch {}
  server.close();
}
process.exit(failed ? 1 : 0);
