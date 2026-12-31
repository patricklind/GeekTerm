import { expect, test } from "vitest";
import { chosen, setChosen, shortcut, SHORTCUTS, withKey } from "./shortcuts";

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

const key = (key: string, menu: string, text = "") => ({ key, menu, text });
test("a key the user has chosen is shown where it works", () => {
  const all = [key("Ctrl+Alt+KeyR", "reconnect"), key("F7", "find"), key("Ctrl+Shift+F8", "", "show ver\\r")];
  expect(chosen(all, [], false)).toEqual({ reconnect: "Ctrl+Alt+R", find: "F7" });
  expect(chosen(all, [], true)).toEqual({ reconnect: "⌃⌥R", find: "F7" });
  expect(chosen([key("Shift+Meta+ArrowUp", "pane-up")], [], true)).toEqual({ "pane-up": "⇧⌘↑" });
  const mine = chosen(all, [], false);
  expect(shortcut("reconnect", false, mine)).toBe("Ctrl+Alt+R");
  expect(shortcut("log", false, mine)).toBe("Ctrl+Shift+G"); // the others are as before
  setChosen(mine);
  expect(withKey("Find", "find")).toBe("Find (F7)");
  setChosen({});
  expect(withKey("Find", "find")).not.toContain("F7");
});

test("a key that is not in force is not shown", () => {
  const all = [key("F7", "find"), key("F8", "log")];
  // The session has another use for one, and turns the other off.
  expect(chosen(all, [key("F7", "clear"), key("F8", "as-usual")], false)).toEqual({ clear: "F7" });
  expect(chosen(all, [key("F7", "", "text")], false)).toEqual({ log: "F8" });
  // The native menu takes these first.
  expect(chosen([key("Ctrl+Shift+KeyN", "find"), key("Ctrl+PageDown", "log")], [], false)).toEqual({});
  expect(chosen([key("Shift+Meta+KeyK", "find"), key("Meta+Comma", "log")], [], true)).toEqual({});
});
