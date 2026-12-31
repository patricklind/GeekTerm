import { expect, test, vi } from "vitest";
import type { Effective, Preferences, Settings } from "./api";

// What decides which settings a terminal follows, without a screen to draw on.
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Stream: () => ({}) }));
vi.mock("@xterm/addon-webgl", () => ({ WebglAddon: class {} }));
vi.mock("@xterm/xterm", () => ({ Terminal: class {} }));
vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {} }));
vi.stubGlobal("navigator", { platform: "MacIntel" });

vi.mock("./schemes", () => ({ themeOf: () => ({}) }));

const { Term } = await import("./term");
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
