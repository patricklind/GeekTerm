import assert from "node:assert/strict";
import { beforeEach, test } from "node:test";
import worker, { clean, issue, sender } from "./worker.js";

const good = { title: "It stops", text: "I pressed a key.\nThen nothing.", version: "0.4.1", system: "macOS (arm64)" };
let calls, issues, refuse, allow;
const env = { REPO: "a/b", DAILY: "3", GITHUB_TOKEN: "key-for-tests", LIMITER: { limit: async (x) => { calls.push(x); return { success: allow }; } } };

beforeEach(() => {
  calls = []; issues = []; refuse = 0; allow = true;
  globalThis.fetch = async (url, init) => {
    calls.push({ url, ...init });
    if (refuse) return new Response("Bad credentials key-for-tests", { status: refuse });
    if (init.method !== "POST") return Response.json(issues);
    const i = { number: issues.length + 7, created_at: new Date().toISOString(), ...JSON.parse(init.body) };
    issues.unshift(i);
    return Response.json(i, { status: 201 });
  };
});

const send = (body, init = {}) => worker.fetch(new Request("https://r.example/report", { method: "POST", body: typeof body === "string" ? body : JSON.stringify(body), headers: { "content-type": "application/json", "cf-connecting-ip": "192.0.2.1" }, ...init }), env);

test("a report becomes an issue", async () => {
  const r = await send(good);
  assert.equal(r.status, 201);
  assert.deepEqual(await r.json(), { number: 7 });
  const made = calls.at(-1);
  assert.equal(made.url, "https://api.github.com/repos/a/b/issues");
  assert.equal(made.headers.authorization, "Bearer key-for-tests");
  assert.match(issues[0].body, /^```text\nI pressed a key\.\nThen nothing\.\n```\n\nGeekTerm 0\.4\.1, macOS \(arm64\)/);
  assert.equal(calls[0].key, "192.0.2.1");
});

test("text cannot mean anything to GitHub", () => {
  const i = issue(clean({ ...good, title: "@someone\n #1 \u202egnp", text: "```\n@someone ![x](https://x.example/p.png)\n`````\nfixes #1\u0000" }));
  assert.equal(i.title, "@\u200bsomeone #\u200b1 gnp");
  assert.ok(i.body.startsWith("``````text\n") && i.body.includes("\n``````\n\nGeekTerm"));
  assert.ok(!i.body.includes("\u0000"));
});

test("what is not a report is refused, and GitHub is not asked", async () => {
  for (const x of ["", "{", "null", "[]", '"x"', { ...good, title: " " }, { ...good, text: 1 }, { ...good, title: "x".repeat(121) }, { ...good, text: "x".repeat(4001) },
    { ...good, version: "x" }, { ...good, system: "<b>" }, { ...good, text: "-----BEGIN " + "OPENSSH PRIVATE KEY-----" }, { ...good, more: "x".repeat(40000) }])
    assert.equal((await send(x)).status, 400, JSON.stringify(x).slice(0, 60));
  assert.equal((await send(good, { headers: { "content-type": "text/plain" } })).status, 415);
  assert.equal((await worker.fetch(new Request("https://r.example/report"), env)).status, 405);
  assert.equal((await worker.fetch(new Request("https://r.example/"), env)).status, 404);
  assert.ok(calls.every((c) => !c.url));
});

test("too many are refused", async () => {
  allow = false;
  assert.equal((await send(good)).status, 429);
  allow = true;
  for (let i = 0; i < 3; i++) assert.equal((await send({ ...good, title: `n${i}` })).status, 201);
  assert.equal((await send({ ...good, title: "n4" })).status, 429);
  issues.forEach((i) => { i.created_at = "2020-01-01T00:00:00Z"; });
  assert.equal((await send({ ...good, title: "n4" })).status, 201);
});

test("the same report twice is one issue, and other issues do not count", async () => {
  issues = [1, 2, 3].map((number) => ({ number, title: "x", body: null, created_at: new Date().toISOString() }));
  const first = await (await send(good)).json(), again = await send(good);
  assert.equal(again.status, 200);
  assert.deepEqual(await again.json(), first);
  assert.equal(issues.length, 4);
});

test("the key is never told", async () => {
  refuse = 401;
  const r = await send(good);
  assert.equal(r.status, 502);
  assert.ok(!(await r.text()).includes("key-for-tests"));
  globalThis.fetch = async () => { throw new Error("key-for-tests"); };
  assert.ok(!(await (await send(good)).text()).includes("key-for-tests"));
});

test("a user with IPv6 is a network", () => {
  assert.equal(sender("2001:db8:1:2:3:4:5:6"), "2001:db8:1:2");
  for (const ip of ["2001:db8::1", "2001:db8:0:0:1::", "2001:0DB8:0000:0000:1:2:3:4", "2001:db8::1:2:3:4"]) assert.equal(sender(ip), "2001:db8:0:0");
  assert.equal(sender("2001:db8::5:1:2:3:4"), "2001:db8:0:5");
  assert.equal(sender("::1"), "0:0:0:0");
  assert.equal(sender("::ffff:192.0.2.1"), "192.0.2.1");
  assert.equal(sender("192.0.2.1"), "192.0.2.1");
});
