import { expect, test } from "vitest";
import { ACTIONS } from "./desk";
import { FUNCTIONS, has, isOff, mergeOff, NAMES, offFor, setOff } from "./features";

const read = (all: Record<string, string>) => Object.values(all)[0];
test("the core and the native menu know the same functions", () => {
  const core = read(import.meta.glob("../../internal/app/features.go", { query: "?raw", import: "default", eager: true }));
  const menu = read(import.meta.glob("../../cmd/desktop/menu.go", { query: "?raw", import: "default", eager: true }));
  expect([...core.match(/Functions = \[\]string\{([^}]*)\}/)![1].matchAll(/"([^"]+)"/g)].map((m) => m[1])).toEqual([...FUNCTIONS]);
  const lines = [...menu.match(/var functions = map\[string\]string\{([^}]*)\}/)![1].matchAll(/"([^"]+)":\s+"([^"]+)"/g)];
  // Diagnose is a tab in the network tools. A line with another name would stay in the menu.
  expect(new Set(lines.map((m) => m[2]))).toEqual(new Set(FUNCTIONS.filter((f) => f !== "diagnose")));
  for (const [, label] of lines) expect(menu).toMatch(new RegExp(`item\\(\\w, "[^"]*", "${label.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}"`));
});

test("a function that needs another goes with it, and comes back as it was", () => {
  setOff(["configs"]);
  expect([has("configs"), has("schedules"), has("scripts")]).toEqual([false, false, true]);
  expect([offFor("configs"), offFor("scripts"), offFor("show-scripts"), offFor("copy")]).toEqual(["configs", null, null, null]);
  setOff(["network"]);
  expect([offFor("measure"), offFor("network")]).toEqual(["network", "network"]);
  setOff([]);
  expect(has("schedules")).toBe(true);
  expect(isOff(["from-a-newer-version"], "files")).toBe(false);
});

test("what another window turned off meanwhile stays off", () => {
  expect(mergeOff(["tftp"], [], ["scripts"])).toEqual(["tftp", "scripts"]);
  expect(mergeOff(["tftp", "scripts"], ["scripts"], [])).toEqual(["tftp"]);
  expect(mergeOff(["x-new"], ["x-new"], ["x-new", "files"])).toEqual(["x-new", "files"]);
});

test("every function has a name, and every key for one is known", () => {
  expect(Object.keys(NAMES).sort()).toEqual([...FUNCTIONS].sort());
  expect(ACTIONS.map(([a]) => a).filter((a) => (FUNCTIONS as readonly string[]).includes(a))).toEqual(["files", "scratchpad", "scripts", "configs", "network"]);
});
