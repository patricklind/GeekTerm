import { expect, test, vi } from "vitest";
import type { Effective, Preferences, Settings } from "./api";

// What decides which settings a terminal follows, without a screen to draw on.
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Stream: () => ({}) }));
vi.mock("@xterm/addon-webgl", () => ({ WebglAddon: class {} }));
vi.mock("@xterm/xterm", () => ({ Terminal: class { static strings = {}; } }));
vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {} }));
vi.stubGlobal("navigator", { platform: "MacIntel" });
vi.stubGlobal("document", { documentElement: {} });

vi.mock("./schemes", () => ({ themeOf: () => ({}) }));

const { Term } = await import("./term");
const { setLanguage } = await import("./i18n");
setLanguage("en");
const global = { fontSize: 13, reconnect: false } as Preferences;
const outer = (o: Partial<Effective> = {}, origin = {}) => ({ ...o, origin }) as Effective;

type Inside = Pick<InstanceType<typeof Term>, "applySession" | "follow" | "preferences" | "settle"> & { dress(l: object): void };
const make = (prefs = global) => {
  const stop = vi.fn(), guarded = vi.fn(), device = vi.fn();
  const x = Object.assign(Object.create(Term.prototype), { prefs, globalPrefs: prefs, sessionSettings: null, inherited: null, turn: 0, gone: false, own: "", columns: 0, asked: 0, told: {},
    xterm: { options: {} }, marks: { kind: "", refresh() {} }, hooks: { look() {}, guarded, device }, fit() {}, look: () => ({}), stopRetry: stop }) as Inside;
  return { x, stop, guarded, device };
};

test("reconnecting follows the session and not only the global choice", () => {
  const { x, stop } = make();
  x.applySession({ reconnect: true }, outer());
  expect(stop).not.toHaveBeenCalled();
  const other = make({ ...global, reconnect: true });
  other.x.applySession({ reconnect: false }, outer());
  expect(other.stop).toHaveBeenCalled();
});

test("a choice that is taken away does not stay after the colours have changed", () => {
  const { x } = make();
  x.applySession({ fontSize: 20 }, outer());
  x.dress({ scheme: "nord", kind: "", keys: [], charset: "" });
  expect(x.preferences.fontSize).toBe(20);
  x.applySession({}, outer());
  expect(x.preferences.fontSize).toBe(13);
});

test("only the latest answer about the settings counts, and a missing session changes nothing", async () => {
  const { x } = make();
  let late!: (v: [Settings, Effective]) => void;
  const first = x.follow(() => new Promise((ok) => { late = ok; }));
  await x.follow(async () => [{ fontSize: 18 }, outer()]);
  late([{ fontSize: 30 }, outer()]);
  await first;
  expect(x.preferences.fontSize).toBe(18);
  await x.follow(() => Promise.reject(new Error("not found")));
  expect(x.preferences.fontSize).toBe(18);
});

test("the reason a connection ended is told along with it", () => {
  const state = vi.fn(), none = () => {};
  const x = Object.assign(Object.create(Term.prototype), { prefs: global, up: 1, tries: 0, stream: null, mark: none, xterm: { write: none }, hooks: { state, lost: none, waiting: none, log: none, term: none, files: none } }) as { ended(text: string, error: boolean): void };
  x.ended("connection lost", true);
  expect(state).toHaveBeenLastCalledWith("closed", "connection lost");
  x.ended("", false);
  expect(state).toHaveBeenLastCalledWith("closed", "");
});

test("a screen reader hears the name of the terminal in the language of the program", () => {
  const { x } = make(), said = vi.fn();
  Object.assign((x as unknown as { xterm: object }).xterm, { textarea: { setAttribute: said } });
  setLanguage("da");
  x.applySession({}, outer());
  setLanguage("en");
  x.applySession({}, outer());
  expect(said.mock.calls).toEqual([["aria-label", "Skriv i terminalen"], ["aria-label", "Type in the terminal"]]);
});

test("nothing is asked or said to be pasted when it would not arrive", async () => {
  const sent = vi.fn(), unpasted = vi.fn();
  let moving = false, answer = async () => true;
  const confirmPaste = vi.fn(() => answer());
  const x = Object.assign(Object.create(Term.prototype), { prefs: global, state: "closed", pasting: false, xterm: { paste: sent }, focus() {}, hooks: { confirmPaste, unpasted, moving: () => moving } }) as { state: string; paste(s: string): Promise<void> };
  await x.paste("a\nb");
  expect(unpasted.mock.calls).toEqual([["offline"]]);
  x.state = "connected"; moving = true;
  await x.paste("a");
  expect(unpasted).toHaveBeenLastCalledWith("moving");
  expect(confirmPaste).not.toHaveBeenCalled();
  moving = false;
  // The connection is lost while the question is open.
  answer = async () => { x.state = "closed"; return true; };
  await x.paste("a\nb");
  expect(unpasted).toHaveBeenCalledTimes(3);
  expect(sent).not.toHaveBeenCalled();
  x.state = "connected"; answer = async () => true;
  await x.paste("a\nb");
  expect(sent.mock.calls).toEqual([["a\nb"]]);
});

test("a user name that worked is used again, and forgotten when the login fails", () => {
  const none = () => {};
  const x = Object.assign(Object.create(Term.prototype), { prefs: global, up: 0, tries: 0, user: "bob", stream: null, mark: none, xterm: { write: none }, hooks: { state: none, lost: none, waiting: none, log: none, term: none, files: none } }) as { up: number; user: string; ended(text: string, error: boolean, retry?: boolean): void };
  x.ended("no answer", true, true);
  expect(x.user).toBe("bob");
  x.up = 1;
  x.ended("connection lost", false, true);
  expect(x.user).toBe("bob");
  x.up = 0;
  x.ended("refused", true);
  expect(x.user).toBe("");
});

test("the text to check is what is marked, or the newest lines in one piece each", () => {
  const read = (rows: [string, boolean?][], marked = "", limit?: number) => {
    const line = ([s, isWrapped = false]: [string, boolean?]) => ({ isWrapped, translateToString: (trim: boolean) => (trim ? s.trimEnd() : s) });
    const x = Object.assign(Object.create(Term.prototype), { xterm: { getSelection: () => marked, buffer: { active: { length: rows.length, getLine: (i: number) => line(rows[i]) } } } }) as InstanceType<typeof Term>;
    return x.plainText(limit);
  };
  expect(read([["sw1#show log  "], ["Interface Gi1/0/1 "], ["is down   ", true], ["sw1#    "], ["     "]])).toEqual({ text: "sw1#show log\nInterface Gi1/0/1 is down\nsw1#", marked: false });
  expect(read([["a"]], "only this")).toEqual({ text: "only this", marked: true });
  expect(read([["old"], ["new"]], " ", 4)).toEqual({ text: "new", marked: false });
});

test("a session is production by itself or by its folder", () => {
  const { x, guarded } = make();
  for (const [own, folder, on] of [[undefined, true, true], [undefined, false, false], [false, true, false], [true, false, true]] as const) {
    x.applySession({ production: own, promptNames: ["cr1"] }, outer({ production: folder }));
    expect(guarded).toHaveBeenLastCalledWith(on, ["cr1"]);
  }
});

test("what is known about the name in the prompt is added to, and kept for a move", () => {
  const { x, device } = make(), told = () => (x as unknown as { told: { device: object } }).told.device;
  x.settle({ now: "cr1", home: "", hushed: "" });
  x.settle({ home: "cr1" });
  x.settle({ now: "cr2" });
  expect(device).toHaveBeenLastCalledWith({ now: "cr2", home: "cr1", hushed: "" });
  expect(told()).toEqual({ now: "cr2", home: "cr1", hushed: "" });
});

test("a name in the prompt waits for the names that are known", async () => {
  const { x, guarded, device } = make(), st = {};
  const y = Object.assign(x as unknown as { called(st: unknown, now: string): Promise<void> }, { stream: st });
  let read!: (v: [Settings, Effective]) => void;
  void x.follow(() => new Promise((ok) => { read = ok; }));
  const told = y.called(st, "cr2"), old = y.called({}, "cr9");
  await Promise.resolve();
  expect(device).not.toHaveBeenCalled();
  read([{ production: true, promptNames: ["cr1"] }, outer()]);
  await Promise.all([told, old]);
  expect(device.mock.calls).toEqual([[{ now: "cr2", raw: undefined }]]);
  expect(guarded.mock.invocationCallOrder[0]).toBeLessThan(device.mock.invocationCallOrder[0]);
});
