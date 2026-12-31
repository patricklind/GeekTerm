import type { ReactElement, ReactNode } from "react";
import { beforeEach, expect, test, vi } from "vitest";

// The panel is called as the function that it is, as in files.test.tsx.
const hooks = vi.hoisted(() => ({ kept: [] as unknown[], at: 0 }));
vi.mock("react", async (original) => {
  const cell = <T,>(first: () => T) => { const i = hooks.at++; if (!(i in hooks.kept)) hooks.kept[i] = first(); return i; };
  const useState = (first: unknown) => { const i = cell(() => (typeof first === "function" ? first() : first)); return [hooks.kept[i], (v: unknown) => { hooks.kept[i] = typeof v === "function" ? v(hooks.kept[i]) : v; }]; };
  return { ...(await original<object>()), useState, useRef: (v: unknown) => hooks.kept[cell(() => ({ current: v }))], useEffect: (f: () => void) => { cell(() => f() ?? null); } };
});
const events = vi.hoisted(() => ({}) as Record<string, (e: unknown) => void>);
vi.mock("@wailsio/runtime", () => ({ Events: { On: (n: string, f: (e: unknown) => void) => { events[n] = f; return () => {}; } } }));
vi.mock("./ui", () => ({ CopyButton: "copy", Icon: "icon", Pages: "pages" }));
const api = vi.hoisted(() => ({ startNet: vi.fn(async (_id: string, _x: Record<string, unknown>) => {}), stopNet: vi.fn(async () => {}), lookup: vi.fn(async () => []), owner: vi.fn(), makers: vi.fn(async () => ""), subnet: vi.fn() }));
vi.mock("./api", () => ({ api, message: String }));
vi.stubGlobal("document", { documentElement: {}, querySelector: () => null });
vi.stubGlobal("setInterval", () => 0);

const { NetPanel } = await import("./nettools");
const { setLanguage } = await import("./i18n");
setLanguage("en");

type El = ReactElement<Record<string, any>>;
const parts = (n: ReactNode): El[] => (Array.isArray(n) ? n.flatMap(parts) : n && typeof n === "object" && "props" in n ? [n as El, ...parts((n as El).props.children)] : []);
const text = (n: ReactNode): string => (Array.isArray(n) ? n.map(text).join("") : n && typeof n === "object" && "props" in n ? text((n as El).props.children) : typeof n === "string" ? n : "");
const draw = () => { hooks.at = 0; return parts(NetPanel({ detail: "", term: "", ssh: "", title: "", deviceKind: "", read: () => null, onClose() {} })); };
const settle = () => new Promise((r) => setTimeout(r));
const first = () => draw().filter((e) => e.props["data-area"] === "");
const page = (n: number) => draw().find((e) => e.type === "pages")!.props.set(n);
const submit = () => draw().find((e) => e.type === "form")!.props.onSubmit({ preventDefault() {} });
const button = () => draw().find((e) => e.props.type === "submit")!;
const says = (s: string) => draw().some((e) => e.type === "p" && e.props.className !== "hear" && text(e.props.children).includes(s));
beforeEach(() => { hooks.kept = []; vi.clearAllMocks(); });

test("a pasted address is cleaned, the field keeps the focus, and the end is told in words", async () => {
  draw(); page(0);
  expect(first()).toHaveLength(1);
  first()[0].props.onChange({ target: { value: "https://sw1.lan/login" } });
  submit();
  await settle();
  const [id, ask] = api.startNet.mock.calls[0];
  expect(ask).toMatchObject({ tool: "ping", host: "sw1.lan" });
  expect(first()[0].props).toMatchObject({ value: "sw1.lan", readOnly: true });
  expect(first()[0].props.disabled).toBeUndefined();
  events.net({ data: { id, line: "64 bytes from 10.0.0.1: icmp_seq=0 ttl=64 time=0.1 ms" } });
  expect(says("works")).toBe(false);
  events.net({ data: { id, end: true } });
  expect(says("sw1.lan answers. The connection to it works.")).toBe(true);
  const order = draw().filter((e) => e.type === "pre" || (e.type === "p" && e.props.className === undefined)).map((e) => e.type);
  expect(order).toEqual(["p", "pre"]); // what it means is above what the program wrote
});

test("a tool that runs is named on the other pages, and Enter does not stop it", async () => {
  draw(); page(0);
  first()[0].props.onChange({ target: { value: "sw1" } });
  submit();
  await settle();
  expect(text(button())).toBe("Stop");
  page(3);
  expect(says("Ping is still running")).toBe(true);
  expect(text(button())).toBe("Stop Ping");
  const preventDefault = vi.fn();
  draw().find((e) => e.type === "form")!.props.onKeyDown({ key: "Enter", target: { tagName: "INPUT" }, preventDefault });
  expect(preventDefault).toHaveBeenCalled();
  submit();
  expect(api.stopNet).toHaveBeenCalledTimes(1);
});

test("a port that was pasted is checked too", async () => {
  draw(); page(2);
  first()[0].props.onChange({ target: { value: "10.0.0.1:8443" } });
  submit();
  await settle();
  expect(api.startNet.mock.calls[0][1]).toMatchObject({ tool: "ports", host: "10.0.0.1", ports: "22, 23, 80, 443, 8443" });
});
