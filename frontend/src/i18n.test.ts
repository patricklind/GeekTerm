import { expect, test } from "vitest";
import { danish, LANGUAGES, language, loadLanguage, locale, setLanguage, setSystemLanguage, t, terr } from "./i18n";

test("a language is shown when its texts have been read, and not before", async () => {
  globalThis.document ??= { documentElement: {} } as Document;
  setLanguage("en");
  expect(setLanguage("de")).toBe(false);
  expect([language(), t("Cancel")]).toEqual(["en", "Cancel"]);
  await loadLanguage("de");
  expect(setLanguage("de")).toBe(true);
  expect([language(), document.documentElement.lang, t("Cancel")]).toEqual(["de", "de", "Abbrechen"]);
  expect(t("Not a text of the program")).toBe("Not a text of the program");
  setSystemLanguage("sv");
  expect(setLanguage("system")).toBe(false);
  await loadLanguage("system");
  expect(setLanguage("system") && t("Cancel")).toBe("Avbryt");
  await loadLanguage("xx");
  expect(setLanguage("xx")).toBe(false);
  for (const [l] of LANGUAGES) await loadLanguage(l);
  setSystemLanguage("en");
  setLanguage("en");
});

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
  expect(terr("the iperf3 server could not do the test (its error 124)")).toBe("iperf3-serveren kunne ikke udføre testen (dens fejl 124)");
  expect(terr("iperf3 did not start on the server: iperf3: bind 49200")).toBe("iperf3 startede ikke på serveren: iperf3: bind 49200");
  expect(terr("something new")).toBe("something new");
  setLanguage("en");
  expect(terr("name is required")).toBe("name is required");
});

test("every text in the interface has a Danish translation", () => {
  setLanguage("da");
  const files = import.meta.glob("./*.{ts,tsx}", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
  const same = new Set(["Log", "1 terminal", "Session", "Side", "Port", "Find", "Information", "Interval", "Protocol", "Agent", "Proxy", "Send", "Send Break", "Status", "Tags", "Type", "Start", "Start log", "Stop log", "Login", "Script", "Scripts", "Stop", "Stop {tool}", "Menu", "Cyan", "Magenta", "Dansk", "English", "Normal", "Standard", "Standard ({name})", "Subnet", "Terminal", "Version"]);
  const missing = Object.entries(files).filter(([f]) => !f.includes(".test.") && !f.includes("i18n")).flatMap(([, s]) => [...s.matchAll(/\bt\("((?:[^"\\]|\\.)*)"/g), ...s.matchAll(/scheme\("[a-z-]*", "([^"]*)"/g), ...s.replace(/const CHARSETS[^]*?\n\];/, "").matchAll(/\["[a-z-]+", "([A-Z][^"]*)"\]/g), ...s.matchAll(/^  \["([^"]+)", \[\[/gm)].map((m) => m[1])).filter((k) => t(k) === k && !same.has(k));
  expect(new Set(missing)).toEqual(new Set());
  setLanguage("en");
});

test("what goes wrong most often is told in plain words", () => {
  const h = "10.0.0.1:22";
  // As the core sends them; see reason.go, ssh.go, proxy.go, serial.go, tls.go, forward.go and files.go.
  const texts = [
    `${h} did not accept the login; check the user name and the password, and try again`,
    `${h} only accepts SSH keys, and none of yours was accepted; choose the right key in the session, or ask the administrator to add your public key`,
    `${h} hung up after too many SSH keys; choose the one to use in the session or credential profile`,
    `${h} closed the connection during the login; check the user name and the password, and try again`,
    `${h} closed the connection before the login; it may be starting up, have too many connections, or block this computer. Wait a little and try again`,
    `${h} accepts your SSH key, but the key could not be used; unlock it, or approve it when you are asked`,
    `the SSH key for ${h} was not opened; try again and type its passphrase`,
    `${h} answers, but not with SSH; check the port`,
    `${h} was reached, but did not start SSH in time; check that the port is the one for SSH, or try again`,
    `${h} only has old encryption that is turned off as insecure; if the equipment cannot be updated, choose Advanced > Allow legacy algorithms in the session`,
    `${h} and GeekTerm have no encryption in common; the equipment may need an update`,
    `${h} accepted the login, but did not open a terminal; too many may be open, or your user may not have one`,
    `${h} did not run the command of the session; check it under Advanced`,
    `${h} refused the connection; check the port, and that the service is turned on`,
    `${h} does not answer; check the address, the network or the VPN`,
    "the proxy at p.lan:1080 refused the connection; check the port, and that the service is turned on",
    `connect to ${h}: proxy p.lan:1080: the proxy asks for a login`,
    "the name sw1.lan could not be looked up; check the network, the DNS server or the VPN",
    `there is no way to ${h}; check the network or the VPN`,
    `there is no way to ${h}; check the network or the VPN, and that GeekTerm is turned on in System Settings > Privacy & Security > Local Network`,
    `the jump host could not reach ${h}; check the address, the port, and that the service is turned on`,
    `the jump host does not allow connections to ${h}; ask its administrator`,
    "host key was not accepted", `the host key of ${h} is marked as revoked`,
    "SSH key: the key file ~/.ssh/a was not found; choose it again in the session or credential profile",
    "you may not read the key file ~/.ssh/a; change its permissions, or choose another",
    "the passphrase for ~/.ssh/a was wrong", "Passphrase for ~/.ssh/a", "That passphrase did not open the key. Passphrase for ~/.ssh/a",
    "it is not in the keychain of this computer; type it again and save it",
    "The password of the profile “Core” is not in the keychain of this computer. Type it here, and save it again under Credential profiles.",
    "The passphrase of the profile “Core” is not in the keychain of this computer. Type it here, and save it again under Credential profiles.",
    "The saved password in the credential profile Core was rejected. Type the right one, and change it under Credential profiles.",
    "The server did not accept the SSH key chosen for this session. Its public key may not be on the server yet.",
    "connect to COM3: the port is used by another program; close it, or the other terminal that uses the port",
    "connect to /dev/ttyUSB0: you do not have permission to use the port; add your user to the group dialout (uucp on some systems), and log in to the computer again",
    "connect to COM3: the port was not found; is the cable connected?",
    "connect to COM3: this is not a serial port",
    "port 8080 on this computer is in use, so the port forward was not started",
    "you may not use port 80 on this computer, so the port forward was not started; choose one above 1023",
    "the server did not allow the port forward R 127.0.0.1:80; the port may be in use there",
    `${h} does not use TLS on this port; check the port, or choose Telnet`,
    `TLS to ${h}: the equipment only has an old TLS version; if it cannot be updated, choose Advanced > Allow old TLS versions in the session`,
    "nobody that this computer trusts has signed it, which is common for network equipment",
    "it was made for another name", "it has expired", "it is not valid yet; check the clock of this computer",
    "you logged out", "the command is done", "connection lost", "closed by the remote host",
    "x: the server refuses access; your user may not do this here", "the server cannot do this", "the name is in use",
    "x: the server could not do it, and does not say why; the disk may be full, or the name in use",
  ];
  setLanguage("da");
  for (const x of texts) {
    const da = terr(x);
    expect(da, x).not.toBe(x);
    // Nothing of the English is left, such as the end of a message whose beginning was known.
    expect(da, x).not.toMatch(/\b(the|and|was|not|your|with|of|is|it)\b|ssh: |dial tcp|x509|\bEOF\b/);
  }
  expect(terr(texts[15])).toBe("Proxyen p.lan:1080 afviste forbindelsen. Tjek porten, og at tjenesten er slået til.");
  expect(terr("the proxy is used by 3 sessions or folders")).not.toContain("is used"); // no wide pattern takes it
  // The words that are left out are also words in one of these languages.
  for (const [l] of LANGUAGES) if (l !== "en") {
    setLanguage(l);
    for (const x of texts) {
      expect(terr(x), `${l}: ${x}`).not.toBe(x);
      expect(terr(x), `${l}: ${x}`).not.toMatch(/\b(the|and|your|with|this|check)\b|ssh: |dial tcp|x509|\bEOF\b/);
    }
  }
  setLanguage("en");
});

const FILES = import.meta.glob<Record<string, string>>("./lang/*.json", { import: "default", eager: true });
const holes = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort().join(" ");

test("every language has every text, and nothing that is not used", () => {
  const da = Object.keys(danish);
  expect(Object.keys(FILES).map((f) => f.slice(7, -5)).sort()).toEqual(LANGUAGES.map(([l]) => l).filter((l) => l !== "da" && l !== "en").sort());
  for (const [file, texts] of Object.entries(FILES)) {
    expect(da.filter((k) => !texts[k]?.trim()), `${file} lacks`).toEqual([]);
    expect(Object.keys(texts).filter((k) => !(k in danish)), `${file} has too much`).toEqual([]);
  }
});

test("names and numbers have their place in every language", () => {
  for (const [file, texts] of [...Object.entries(FILES), ["Danish", danish] as const]) {
    const bad = Object.entries(texts).filter(([k, v]) => holes(k) !== holes(v) || k.endsWith("…") !== v.endsWith("…") || /^\s/.test(k) !== /^\s/.test(v) || /\s$/.test(k) !== /\s$/.test(v));
    expect(bad, file).toEqual([]);
  }
});

test("the core and the interface have the same languages", () => {
  const [go] = Object.values(import.meta.glob("../../internal/app/language.go", { query: "?raw", import: "default", eager: true }) as Record<string, string>);
  const core = [.../var Languages = \[\]string\{([^}]*)\}/.exec(go)![1].matchAll(/"(\w+)"/g)].map((m) => m[1]);
  expect(core.sort()).toEqual(LANGUAGES.map(([l]) => l).sort());
});

test("the menus use the same words as the interface", () => {
  const menus = import.meta.glob<Record<string, string>>("../../cmd/desktop/lang/*.json", { import: "default", eager: true });
  expect(Object.keys(menus)).toHaveLength(Object.keys(FILES).length);
  for (const [file, texts] of Object.entries(menus)) {
    const page = FILES[`./lang/${file.split("/").at(-1)}`];
    expect(Object.entries(texts).filter(([k, v]) => page[k] && page[k] !== v && k !== "Quit GeekTerm"), file).toEqual([]);
  }
});

test("dates are written as the language does", () => {
  for (const [l] of LANGUAGES) {
    setLanguage(l);
    expect(new Date(2026, 11, 31).toLocaleDateString(locale(), { dateStyle: "medium" }), l).toContain("2026");
  }
  setLanguage("de");
  expect(new Date(2026, 11, 31).toLocaleDateString(locale(), { dateStyle: "medium" })).toBe("31.12.2026");
  setLanguage("en");
});
