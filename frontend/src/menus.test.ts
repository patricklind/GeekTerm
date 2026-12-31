import { expect, test } from "vitest";

// Without a window, macOS still shows the menus. A choice there must open one.
test("what the menus of the program and of help open works without a window", () => {
  const [menu] = Object.values(import.meta.glob("../../cmd/desktop/menu.go", { query: "?raw", import: "default", eager: true }) as Record<string, string>);
  const opens = /switch action \{\s*case ([^:]*):\s*d\.newWindow/.exec(menu)![1];
  const chosen = [...menu.matchAll(/item\([ah], [^\n]*send\("([^"]+)"\)\)/g)].map((m) => m[1]);
  expect(chosen).toContain("update");
  expect(chosen.filter((a) => !opens.includes(`"${a}"`))).toEqual([]);
});
