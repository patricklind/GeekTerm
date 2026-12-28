// Makes an issue on GitHub from a bug report, so that whoever sends it needs
// no account there. It can do nothing else, and keeps nothing.
//
// Everyone can reach this address. So it takes only small reports with the
// fields below, puts the text where it can neither mention people nor show
// links or pictures, and stops after a number of reports a day.

const MAX = { title: 120, text: 4000, version: 20, system: 40 };
const MAX_BYTES = 32 * 1024; // of the request
const MARK = "<!-- geekterm-report -->"; // tells these issues from others
const DAY = 24 * 60 * 60 * 1000;
const WAIT = 10_000; // for GitHub

const answer = (status, body) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json", "cache-control": "no-store", "x-content-type-options": "nosniff" } });
const no = (status, error) => answer(status, { error });

/** Without what cannot be seen, such as text that runs the other way. */
const visible = (s) => s.replace(/\r\n?/g, "\n").replace(/[^\P{C}\n\t]/gu, "");
const line = (s) => visible(s).replace(/\s+/g, " ").trim();

/** Reads the fields, or returns null if anything is not as it must be. */
export function clean(x) {
  if (!x || typeof x !== "object" || Array.isArray(x)) return null;
  const r = {};
  for (const [k, most] of Object.entries(MAX)) {
    if (typeof x[k] !== "string") return null;
    r[k] = k === "text" ? visible(x[k]).trim() : line(x[k]);
    if ([...r[k]].length > most) return null;
  }
  if (!r.title || !r.text || !/^\d+\.\d+\.\d+[\w.-]*$/.test(r.version) || !/^[\w ().-]+$/.test(r.system)) return null;
  return r;
}

/** The issue. In a block of code nothing in the text means anything to GitHub. */
export function issue(r) {
  const longest = Math.max(2, ...[...r.text.matchAll(/`+/g)].map((m) => m[0].length));
  const fence = "`".repeat(longest + 1);
  return {
    title: r.title.replace(/[@#]/g, "$&\u200b"), // so that it names no one and no other issue
    body: `${fence}text\n${r.text}\n${fence}\n\nGeekTerm ${r.version}, ${r.system}\n\nSent from GeekTerm by someone who need not have an account here.\n\n${MARK}`,
    labels: ["bug"],
  };
}

/** The part of an address that one user has: with IPv6, a whole network. */
export function sender(ip) {
  const v4 = /^::ffff:([\d.]+)$/i.exec(ip);
  if (v4 || !ip.includes(":")) return v4 ? v4[1] : ip;
  // "::" stands for as many zeros as are missing, which may be in the network.
  const [a, b] = ip.split("::").map((x) => (x ? x.split(":") : []));
  const all = b ? [...a, ...Array(Math.max(0, 8 - a.length - b.length)).fill("0"), ...b] : a;
  return all.slice(0, 4).map((x) => parseInt(x, 16).toString(16)).join(":");
}

async function read(request) {
  if (Number(request.headers.get("content-length")) > MAX_BYTES) return null;
  const parts = [];
  let size = 0;
  for await (const p of request.body ?? []) {
    if ((size += p.length) > MAX_BYTES) return null;
    parts.push(p);
  }
  const all = new Uint8Array(size);
  let at = 0;
  for (const p of parts) { all.set(p, at); at += p.length; }
  try { return JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(all)); } catch { return null; }
}

export default {
  async fetch(request, env) {
    if (new URL(request.url).pathname !== "/report") return no(404, "not here");
    if (request.method !== "POST") return no(405, "send a report");
    // A page in a browser cannot send this kind without asking first, and is
    // never told that it may.
    if (!/^application\/json\b/i.test(request.headers.get("content-type") ?? "")) return no(415, "not a report");
    const { success } = await env.LIMITER.limit({ key: sender(request.headers.get("cf-connecting-ip") ?? "") });
    if (!success) return no(429, "too many reports");

    const r = clean(await read(request));
    if (!r) return no(400, "not a report");
    if (/PRIVATE KEY-----/.test(r.title + r.text)) return no(400, "a private key");

    const github = (path, init = {}) => fetch(`https://api.github.com/repos/${env.REPO}${path}`, {
      ...init, redirect: "error", signal: AbortSignal.timeout(WAIT),
      headers: { authorization: `Bearer ${env.GITHUB_TOKEN}`, accept: "application/vnd.github+json", "content-type": "application/json", "user-agent": "geekterm-reports" },
    });
    try {
      // The issues themselves tell how many there are, so nothing is stored.
      const list = await github("/issues?state=all&sort=created&direction=desc&per_page=100");
      if (!list.ok) return no(502, "GitHub said no");
      const own = (await list.json()).filter((i) => i.body?.includes(MARK) && Date.now() - Date.parse(i.created_at) < DAY);
      const next = issue(r);
      const same = own.find((i) => i.title === next.title && i.body.replace(/\r\n/g, "\n") === next.body);
      if (same) return answer(200, { number: same.number }); // sent twice
      if (own.length >= Number(env.DAILY)) return no(429, "too many reports");
      const made = await github("/issues", { method: "POST", body: JSON.stringify(next) });
      if (!made.ok) return no(502, "GitHub said no");
      return answer(201, { number: (await made.json()).number });
    } catch {
      return no(502, "GitHub did not answer"); // and never why: it could name the key
    }
  },
};
