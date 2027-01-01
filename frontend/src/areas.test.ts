import { expect, test, vi } from "vitest";
import { nextArea, stripKey } from "./areas";

// Without a page to look in: elements that know only what they are inside.
const el = (name: string, ...inside: string[]) => ({ name, offsetParent: {} as Element, closest: (all: string) => (all.split(", ").find((x) => inside.includes(x)) ? `${inside.find((x) => all.split(", ").includes(x))}` : null) }) as unknown as HTMLElement & { name: string };
const term = el("terminal", ".panes"), strip = el("strip", ".moving", ".panes"), list = el("list", ".sidebar"), bar = el("bar", ".toolbar");
const page = (...on: [string, HTMLElement][]) => (s: string) => on.find(([k]) => s.includes(k))?.[1] ?? null;

test("the buttons under a terminal are one step from it", () => {
  const find = page([".tree", list], [".xterm-helper-textarea", term], [".moving button", strip], [".toolbar", bar]);
  expect(nextArea(find, term)).toBe(strip);
  expect(nextArea(find, strip)).toBe(bar);
  expect(nextArea(find, bar)).toBe(list);
  expect(nextArea(find, null)).toBe(list);
});
test("a warning in a terminal is one step from it, before what is under it", () => {
  const warned = el("warned", ".warned", ".panes"), find = page([".xterm-helper-textarea", term], [".warned button", warned], [".moving button", strip], [".toolbar", bar]);
  expect(nextArea(find, term)).toBe(warned);
  expect(nextArea(find, warned)).toBe(strip);
});
test("the tools at the edge of the window are one step from the toolbar", () => {
  const rail = el("rail", ".rail"), find = page([".tree", list], [".xterm-helper-textarea", term], [".rail button", rail], [".toolbar", bar]);
  expect(nextArea(find, term)).toBe(rail);
  expect(nextArea(find, rail)).toBe(bar);
  expect(nextArea(find, bar)).toBe(list);
});
test("without them the order is as it was", () => {
  const find = page([".tree", list], [".xterm-helper-textarea", term], [".toolbar", bar]);
  expect(nextArea(find, term)).toBe(bar);
  expect(nextArea(() => null, term)).toBeUndefined();
});

test("the measurements are an area of their own, and what they cover is left out", () => {
  const meter = el("meter", "#measure"), covered = el("covered", ".cmdbar", "[inert]");
  const find = page([".tree", list], ["#measure", meter], [".cmdbar", covered], [".toolbar", bar]);
  expect(nextArea(find, list)).toBe(meter);
  expect(nextArea(find, meter)).toBe(bar);
});

test("the arrow keys move between the buttons and Escape goes back", () => {
  const buttons = [{ focus: vi.fn() }, { focus: vi.fn() }], back = vi.fn();
  const press = (key: string, at: number) => { const e = { key, preventDefault: vi.fn(), stopPropagation: vi.fn() }; stripKey(e, buttons, at, back); return e; };
  press("ArrowRight", 0);
  expect(buttons[1].focus).toHaveBeenCalledOnce();
  press("ArrowRight", 1);
  expect(buttons[0].focus).toHaveBeenCalledOnce();
  expect(press("Enter", 0).preventDefault).not.toHaveBeenCalled(); // presses the button
  expect(back).not.toHaveBeenCalled();
  press("Escape", 0);
  expect(back).toHaveBeenCalledOnce();
});
