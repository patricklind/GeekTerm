import { expect, test } from "vitest";
import { compile, spans } from "./match";
import { textOf } from "./highlight";
import { literal, asksSecret, isRisky, keystrokes } from "./logic";

test("the first rule wins where matches overlap", () => {
  const rules = compile([{ pattern: "administratively down", color: "red", case: false }, { pattern: "\\bdown\\b", color: "yellow", case: false }, { pattern: "(", color: "blue", case: false }, { pattern: "x*", color: "blue", case: false }]);
  expect(spans("Gi1 Administratively down, line down", rules)).toEqual([{ from: 4, to: 25, color: "red" }, { from: 32, to: 36, color: "yellow" }]);
});
test("commands become keystrokes", () => {
  expect(keystrokes("conf t\r\nno shut\n", true)).toBe("conf t\rno shut\r");
  expect(keystrokes("a\x1b[A", false)).toBe("a[A");
});
test("risky commands are noticed", () => {
  for (const c of ["reload", " sudo reboot", "show ver\nwr er", "cd /x; rm -rf y", "do reload in 5", "request system zeroize", "write erase", "exec reboot", "execute factoryreset2", "purge", "/system/reboot", "/ip address remove 0", "run request system reboot", "request vmhost reboot", "load factory-default", "commit replace", "admin reload", "hw-module location 0/0 reload", "default interface gi1", "crypto key zeroize rsa", "rel in 5", "reset saved-configuration", "echo y | reload", "re\x01load"]) expect(isRisky(c), c).toBe(true);
  for (const c of ["show reload", "no shutdown", "show interface | include down", "format-list", "write memory", "show run | format json", "show relay", "/ip address print", "no ip address", "request support information"]) expect(isRisky(c), c).toBe(false);
});
test("password prompts are noticed", () => {
  for (const c of ["Password: ", "admin@10.0.0.1's password:", "Enter passphrase for key '/a':", "[sudo] password for x: ", "Verification code: ", "Password for admin@10.0.0.1:22: ", "Password for 'https://x': ", "Response: ", "Password? ", "Pre-shared key: ", "Enter password"]) expect(asksSecret(c), c).toBe(true);
  for (const c of ["router#", "sw1>", "show password policy", "sw1(config)# username x password", "sw1# "]) expect(asksSecret(c), c).toBe(false);
});

test("a text is known again by its pattern, and other patterns stay as they are", () => {
  for (const s of ["", "down", "Gi1/0/1 (up)", "a.b*c[1]", "$x^|\\{}+?", "%LINK-3"]) expect(textOf(literal(s))).toBe(s);
  for (const p of ["\\bdown\\b", "up|down", "a.b", "\\d+", "a/b", "x\\", "(", "\\\\d+"]) expect(textOf(p), p).toBeNull();
});
