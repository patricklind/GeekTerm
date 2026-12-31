import type { ReactElement, ReactNode } from "react";
import { beforeEach, expect, test, vi } from "vitest";
import type { Preferences } from "./api";

// As in files.test.tsx: called as functions, with hooks that keep their values.
const hooks = vi.hoisted(() => ({ kept: [] as unknown[], at: 0 }));
vi.mock("react", async (original) => {
  const cell = (first: () => unknown) => { const i = hooks.at++; if (!(i in hooks.kept)) hooks.kept[i] = first(); return i; };
  const useState = (first: unknown) => {
    const i = cell(() => (typeof first === "function" ? first() : first));
    return [hooks.kept[i], (v: unknown) => { hooks.kept[i] = typeof v === "function" ? v(hooks.kept[i]) : v; }];
  };
  return { ...(await original<object>()), useState, useRef: (v: unknown) => hooks.kept[cell(() => ({ current: v }))], useEffect: () => {} };
});
vi.mock("./ui", () => ({ Modal: "modal", ContextMenu: "menu", Icon: "icon", Row: "row" }));
const api = vi.hoisted(() => ({ changePreferences: vi.fn(async () => {}) }));
vi.mock("./api", () => ({ api, message: String }));
vi.stubGlobal("document", { documentElement: {} });

const { CommandBar, HighlightDialog } = await import("./commands");
const { setLanguage } = await import("./i18n");
setLanguage("en");

type El = ReactElement<Record<string, any>>;
const parts = (n: ReactNode): El[] => (Array.isArray(n) ? n.flatMap(parts) : n && typeof n === "object" && "props" in n ? [n as El, ...parts((n as El).props.children)] : []);
beforeEach(() => { hooks.kept = []; vi.clearAllMocks(); });

const send = vi.fn(), back = vi.fn(), onClose = vi.fn();
const field = () => { hooks.at = 0; return parts(CommandBar({ commands: [], count: () => 1, saved() {}, edit() {}, send, back, onClose })).find((e) => e.type === "input")!; };
const write = (value: string) => field().props.onChange({ target: { value } });
const press = (key: string, isComposing = false) => field().props.onKeyDown({ key, preventDefault() {}, nativeEvent: { isComposing } });
const paste = (text: string, at = 0) => { const preventDefault = vi.fn(); field().props.onPaste({ clipboardData: { getData: () => text }, currentTarget: { selectionStart: at, selectionEnd: at }, preventDefault }); return preventDefault; };

test("a command stays in the field until it is on its way", () => {
  write("show ver");
  press("Enter");
  expect(send.mock.calls[0].slice(0, 3)).toEqual(["show ver", false, "pane"]);
  expect(field().props.value).toBe("show ver"); // refused, or a question is open
  send.mock.calls[0][3](true);
  expect(field().props.value).toBe("");
  press("ArrowUp");
  expect(field().props.value).toBe("show ver");
});

test("what may be a password is not kept", () => {
  write("hunter2");
  press("Enter");
  send.mock.calls[0][3](false);
  press("ArrowUp");
  expect(field().props.value).toBe("");
});

test("Escape gives the keyboard to the terminal and keeps the text", () => {
  write("conf t");
  press("Escape", true);
  press("Enter", true);
  expect(back).not.toHaveBeenCalled(); // they belong to what is being written
  expect(send).not.toHaveBeenCalled();
  press("Escape");
  expect(back).toHaveBeenCalledOnce();
  expect(onClose).not.toHaveBeenCalled();
  expect(field().props.value).toBe("conf t");
});

test("several lines that are pasted are asked about, and not joined", () => {
  expect(paste("one line\n")).not.toHaveBeenCalled();
  expect(send).not.toHaveBeenCalled();
  write("do ");
  expect(paste("a\r\nb\n", 3)).toHaveBeenCalled();
  expect(send.mock.calls[0].slice(0, 3)).toEqual(["do a\r\nb", true, "pane"]);
  expect(field().props.value).toBe("do ");
});

test("rules are saved as they were, and texts as patterns", async () => {
  const highlights = [{ pattern: "\\bdown\\b", color: "red", case: false }, { pattern: "Gi1\\/0", color: "blue", case: true }];
  const draw = () => { hooks.at = 0; return HighlightDialog({ prefs: { highlight: true, highlights } as Preferences, onClose() {} }) as El; };
  const inputs = () => parts(draw()).filter((e) => e.type === "input" && e.props.className === "mono");
  expect(inputs().map((e) => [e.props["aria-label"], e.props.value])).toEqual([["Pattern", "\\bdown\\b"], ["Text", "Gi1/0"]]);
  await draw().props.onSubmit();
  expect(api.changePreferences).toHaveBeenLastCalledWith({ highlight: true, highlights });
  inputs()[1].props.onChange({ target: { value: "a.b" } });
  await draw().props.onSubmit();
  expect(api.changePreferences).toHaveBeenLastCalledWith({ highlight: true, highlights: [highlights[0], { pattern: "a\\.b", color: "blue", case: true }] });
});
