import { expect, test } from "vitest";
import { setLanguage, terr } from "./i18n";

test("errors from the core are translated with their values", () => {
  globalThis.document ??= { documentElement: {} } as Document;
  setLanguage("da");
  expect(terr("connect to [fe80::1%en0]:22: the server did not answer in time")).toBe("Forbindelse til [fe80::1%en0]:22: serveren svarede ikke i tide");
  expect(terr("private key ~/.ssh/a: no such file")).toBe("Privat nøgle ~/.ssh/a: no such file");
  expect(terr("the profile is used by 3 sessions or folders")).toBe("Profilen bruges af 3 sessioner eller mapper");
  expect(terr('invalid port forward "x" (use L port:host:port, R port:host:port or D port)')).toContain('Ugyldig portvideresendelse "x"');
  expect(terr("the proxy command contains %z; only %h, %p, %r and %% can be used")).toContain("Proxykommandoen indeholder %z");
  expect(terr("proxy 10.0.0.1:1080: the connection was refused")).toBe("proxy 10.0.0.1:1080: forbindelsen blev afvist");
  expect(terr("something new")).toBe("something new");
  setLanguage("en");
  expect(terr("name is required")).toBe("name is required");
});
