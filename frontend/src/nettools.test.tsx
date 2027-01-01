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
vi.stubGlobal("document", { documentElement: {}, querySelector: () => null, getElementById: () => null });
vi.stubGlobal("setInterval", () => 0);

const { NetPanel } = await import("./nettools");
const { setLanguage } = await import("./i18n");
setLanguage("en");

type El = ReactElement<Record<string, any>>;
const parts = (n: ReactNode): El[] => (Array.isArray(n) ? n.flatMap(parts) : n && typeof n === "object" && "props" in n ? [n as El, ...parts((n as El).props.children)] : []);
const text = (n: ReactNode): string => (Array.isArray(n) ? n.map(text).join("") : n && typeof n === "object" && "props" in n ? text((n as El).props.children) : typeof n === "string" ? n : "");
const draw = () => { hooks.at = 0; return parts(NetPanel({ detail: "", term: "", ssh: "", title: "", deviceKind: "", read: () => null, onClose() {} })); };
/** The large page, opened for one of its tools. */
const wide = (at: number, more: Record<string, unknown> = {}, ssh = "") => { hooks.at = 0; return parts(NetPanel({ detail: "", term: ssh, ssh, title: ssh && "core", deviceKind: "", read: () => null, onClose() {}, wide: { ask: { at, n: 1 }, full: false, fill() {}, tell() {}, ...more } })); };
globalThis.requestAnimationFrame ??= (f) => { queueMicrotask(() => f(0)); return 0; };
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

test("MTR asks from this computer, and shows the steps and what they mean", async () => {
  const draw = () => wide(8), first = () => draw().filter((e) => e.props["data-area"] === ""), submit = () => draw().find((e) => e.type === "form")!.props.onSubmit({ preventDefault() {} }), says = (s: string) => draw().some((e) => e.type === "p" && text(e.props.children).includes(s));
  draw();
  first()[0].props.onChange({ target: { value: "sw1" } });
  submit();
  await settle();
  const [id, ask] = api.startNet.mock.calls[0];
  expect(ask).toMatchObject({ tool: "mtr", host: "sw1", every: 1, names: true, as: false, hops: 30, times: 0, size: 0, through: "" }); // nothing is asked of others before it is chosen
  for (let i = 0; i < 12; i++) for (const hop of [1, 2]) events.net({ data: { id, echo: { at: i * 1000, round: i, hop, last: 2, from: `10.0.0.${hop}`, ms: hop, state: hop === 2 ? "answer" : "step" } } });
  events.net({ data: { id, name: { address: "10.0.0.1", name: "gw.lan", as: 0, owner: "" } } });
  events.net({ data: { id: "another", echo: { at: 0, round: 0, hop: 3, last: 3, from: "10.0.0.3", ms: 1, state: "answer" } } });
  expect(says("All packets reach sw1.")).toBe(true);
  const copied = draw().find((e) => e.type === "copy")!.props.text as string;
  expect(copied.split("\n")).toHaveLength(3);
  expect(copied).toContain("gw.lan");
  // It goes on when the page fills the window, and is seen from the other tools.
  const whole = wide(8, { full: true });
  expect(api.stopNet).not.toHaveBeenCalled();
  expect(says("All packets reach sw1.")).toBe(true);
  whole.find((e) => e.type === "pages")!.props.set(7);
  expect(says("MTR is still running")).toBe(true);
});

test("what is measured over time has a page of its own, and is not in the panel", () => {
  const tabs = (l: El[]) => l.find((e) => e.type === "pages")!.props.tabs.map((x: [number]) => x[0]);
  expect(tabs(draw())).toEqual([0, 1, 2, 3, 4, 5, 6]);
  hooks.kept = [];
  const tell = vi.fn();
  // The toolbar chooses between them, and the page does when it covers the toolbar.
  expect(wide(9, { tell }).some((e) => e.type === "pages")).toBe(false);
  expect(tabs(wide(9, { tell, full: true }))).toEqual([7, 8, 9]);
  expect(tell).toHaveBeenCalledTimes(1);
});

test("iperf3 through SSH never goes from this computer instead, and is never UDP", async () => {
  const draw = () => wide(9), first = () => draw().filter((e) => e.props["data-area"] === ""), submit = () => draw().find((e) => e.type === "form")!.props.onSubmit({ preventDefault() {} }), button = () => draw().find((e) => e.props.type === "submit")!;
  draw();
  const box = () => draw().find((e) => e.type === "input" && e.props.type === "checkbox");
  expect(box()).toBeUndefined();
  first()[0].props.onChange({ target: { value: "10.0.0.5:5300" } });
  draw().filter((e) => e.type === "select").at(-1)!.props.onChange({ target: { value: "udp" } });
  submit();
  await settle();
  const [id, ask] = api.startNet.mock.calls[0];
  expect(ask).toMatchObject({ tool: "speed", host: "10.0.0.5", port: 5300, through: "", begin: false, udp: true, mbits: 100, way: "both", seconds: 10, streams: 1 });
  for (const second of [1, 2]) events.net({ data: { id, speed: { back: false, second, bits: 1e8, done: false, bytes: 1, resent: 0, lost: 0, packets: 0, jitter: 0 } } });
  submit(); // stops it, and the time axis of the graph stays
  expect(draw().find((e) => e.props.back === false)!.props.seconds).toBe(10);
  events.net({ data: { id, end: true } });

  const ssh = () => wide(9, {}, "t1");
  ssh().find((e) => e.props.type === "checkbox")!.props.onChange({ target: { checked: true } });
  ssh().find((e) => e.type === "form")!.props.onSubmit({ preventDefault() {} });
  await settle();
  const [far, asked] = api.startNet.mock.calls[1];
  expect(asked).toMatchObject({ tool: "speed", host: "", through: "t1", begin: true, udp: false });
  events.net({ data: { id: far, speed: { back: true, second: 10, bits: 9.4e8, done: true, bytes: 1, resent: 3, lost: 0, packets: 0, jitter: 0 } } });
  events.net({ data: { id: far, end: true } });
  expect(ssh().find((e) => e.type === "copy")!.props.text).toBe("Through the SSH connection to core\nTo here (download)\t940 Mbit/s\tPackets sent again: 3");

  // The connection is gone: nothing starts.
  submit();
  await settle();
  expect(api.startNet).toHaveBeenCalledTimes(2);
  expect(button().props.disabled).toBe(true);
});
