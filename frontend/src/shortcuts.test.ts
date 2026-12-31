import { expect, test } from "vitest";
import { shortcut, SHORTCUTS } from "./shortcuts";

test("the keys shown are those of the native menu", () => {
  const [menu] = Object.values(import.meta.glob("../../cmd/desktop/menu.go", { query: "?raw", import: "default", eager: true }) as Record<string, string>);
  const real: Record<string, [string, string]> = {};
  for (const m of menu.matchAll(/item\(\w+, "[^"]*", "[^"]*", (?:shortcut\("([^"]*)", "([^"]*)"\)|"([^"]+)"), send\("([^"]+)"\)\)/g)) real[m[4]] = [m[1] ?? m[3], m[2] ?? ""];
  // Those two are only in the menu outside macOS, where the system has its own.
  expect([real.copy, real.paste]).toEqual([["Ctrl+Shift+C", ""], ["Ctrl+Shift+V", ""]]);
  for (const a of ["copy", "paste"]) { expect(shortcut(a, false)).toBe(real[a][0]); delete real[a]; }
  expect(Object.keys(real).length).toBeGreaterThan(15);
  expect(SHORTCUTS).toEqual(real);
});

test("keys are written as the system writes them", () => {
  expect(shortcut("palette", true)).toBe("⇧⌘P");
  expect(shortcut("palette", false)).toBe("Ctrl+Shift+A");
  expect(shortcut("zoom-in", true)).toBe("⌘=");
  expect(shortcut("zoom-in", false)).toBe("Ctrl++");
  expect(shortcut("scripts", true)).toBe("");
});
