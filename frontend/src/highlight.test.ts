import { expect, test } from "vitest";
import { compile, spans } from "./highlight";
import { asksSecret, isRisky, keystrokes } from "./logic";

test("the first rule wins where matches overlap", () => {
  const rules = compile([{ pattern: "administratively down", color: "red", case: false }, { pattern: "\\bdown\\b", color: "yellow", case: false }, { pattern: "(", color: "blue", case: false }, { pattern: "x*", color: "blue", case: false }]);
  expect(spans("Gi1 Administratively down, line down", rules)).toEqual([{ from: 4, to: 25, color: "red" }, { from: 32, to: 36, color: "yellow" }]);
});
test("commands become keystrokes", () => {
  expect(keystrokes("conf t\r\nno shut\n", true)).toBe("conf t\rno shut\r");
  expect(keystrokes("a\x1b[A", false)).toBe("a[A");
});
test("risky commands are noticed", () => {
  for (const c of ["reload", " sudo reboot", "show ver\nwr er", "cd /x; rm -rf y", "do reload in 5", "request system zeroize", "write erase"]) expect(isRisky(c), c).toBe(true);
  for (const c of ["show reload", "no shutdown", "show interface | include down", "format-list", "write memory"]) expect(isRisky(c), c).toBe(false);
});
test("password prompts are noticed", () => {
  for (const c of ["Password: ", "admin@10.0.0.1's password:", "Enter passphrase for key '/a':", "[sudo] password for x: ", "Verification code: "]) expect(asksSecret(c), c).toBe(true);
  for (const c of ["router#", "sw1>", "show password policy"]) expect(asksSecret(c), c).toBe(false);
});
