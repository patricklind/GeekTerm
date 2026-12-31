import { expect, test, vi } from "vitest";
import type { Effective, Preferences, Settings } from "./api";

// What decides which settings a terminal follows, without a screen to draw on.
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Stream: () => ({}) }));
vi.mock("@xterm/addon-webgl", () => ({ WebglAddon: class {} }));
vi.mock("@xterm/xterm", () => ({ Terminal: class {} }));
vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {} }));
vi.stubGlobal("navigator", { platform: "MacIntel" });
vi.stubGlobal("document", { documentElement: {} });

vi.mock("./schemes", () => ({ themeOf: () => ({}) }));

const { Term } = await import("./term");
const { setLanguage } = await import("./i18n");
setLanguage("en");
const global = { fontSize: 13, reconnect: false } as Preferences;
const outer = (o: Partial<Effective> = {}, origin = {}) => ({ ...o, origin }) as Effective;

type Inside = Pick<InstanceType<typeof Term>, "applySession" | "follow" | "preferences"> & { dress(l: object): void };
const make = (prefs = global) => {
  const stop = vi.fn();
  const x = Object.assign(Object.create(Term.prototype), { prefs, globalPrefs: prefs, sessionSettings: null, inherited: null, turn: 0, gone: false, own: "", columns: 0, asked: 0, told: {},
    xterm: { options: {} }, marks: { kind: "", refresh() {} }, hooks: { look() {} }, fit() {}, look: () => ({}), stopRetry: stop }) as Inside;
  return { x, stop };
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
