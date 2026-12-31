import { expect, test } from "vitest";
import { setLanguage, t, terr } from "./i18n";

test("errors from the core are translated with their values", () => {
  globalThis.document ??= { documentElement: {} } as Document;
  setLanguage("da");
  expect(terr("connect to [fe80::1%en0]:22: the server did not answer in time")).toBe("Forbindelse til [fe80::1%en0]:22: serveren svarede ikke i tide");
  expect(terr("private key ~/.ssh/a: no such file")).toBe("Privat nøgle ~/.ssh/a: no such file");
  expect(terr("a jump host here is used by 2 other sessions or folders; choose another one in them first: sw1: a, sw2")).toBe("En jumphost her bruges af 2 andre sessioner eller mapper. Vælg først en anden i dem: sw1: a, sw2");
  expect(terr("the profile is used by 3 sessions or folders")).toBe("Profilen bruges af 3 sessioner eller mapper");
  expect(terr('invalid port forward "x" (use L port:host:port, R port:host:port or D port)')).toContain('Ugyldig portvideresendelse "x"');
  expect(terr("the proxy command contains %z; only %h, %p, %r and %% can be used")).toContain("Proxykommandoen indeholder %z");
  expect(terr("proxy 10.0.0.1:1080: the connection was refused")).toBe("proxy 10.0.0.1:1080: forbindelsen blev afvist");
  expect(terr("line 3: undefined: nope")).toBe("Linje 3: nope findes ikke");
  expect(terr("the name sw1.lan was not found; check the spelling, the DNS server or the VPN")).toContain("Navnet sw1.lan blev ikke fundet");
  expect(terr("[fe80::1]:22 refused the connection; check the port, and that the service is turned on")).toContain("[fe80::1]:22 afviste forbindelsen");
  expect(terr("something new")).toBe("something new");
  setLanguage("en");
  expect(terr("name is required")).toBe("name is required");
});

test("every text in the interface has a Danish translation", () => {
  setLanguage("da");
  const files = import.meta.glob("./*.{ts,tsx}", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
  const same = new Set(["Log", "1 terminal", "Session", "Side", "Port", "Find", "Protocol", "Agent", "Proxy", "Send", "Send Break", "Status", "Tags", "Type", "Start", "Start log", "Stop log", "Login", "Script", "Scripts", "Stop", "Menu", "Cyan", "Magenta", "Dansk", "English", "Normal", "Standard", "Standard ({name})", "Subnet", "Terminal", "Version"]);
  const missing = Object.entries(files).filter(([f]) => !f.includes(".test.") && !f.includes("i18n")).flatMap(([, s]) => [...s.matchAll(/\bt\("((?:[^"\\]|\\.)*)"/g), ...s.matchAll(/scheme\("[a-z-]*", "([^"]*)"/g), ...s.replace(/const CHARSETS[^]*?\n\];/, "").matchAll(/\["[a-z-]+", "([A-Z][^"]*)"\]/g), ...s.matchAll(/^  \["([^"]+)", \[\[/gm)].map((m) => m[1])).filter((k) => t(k) === k && !same.has(k));
  expect(new Set(missing)).toEqual(new Set());
  setLanguage("en");
});
