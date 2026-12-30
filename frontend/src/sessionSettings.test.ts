import { describe, expect, it } from "vitest";
import type { Effective, Preferences, Settings } from "./api";
import { resetTerminalOverride, withTerminalSettings } from "./sessionSettings";

const global = { fontSize: 13, cursorBlink: true, bell: "mark" } as Preferences;
const folder = { fontSize: 16, cursorBlink: false, bell: "sound", origin: { fontSize: "Operations", cursorBlink: "Operations", bell: "settings" } } as unknown as Effective;

describe("terminal settings inheritance", () => {
  it("resolves folder values over current global values and leaves global-origin values dynamic", () => {
    const got = withTerminalSettings(global, {}, folder);
    expect(got.fontSize).toBe(16);
    expect(got.cursorBlink).toBe(false);
    expect(got.bell).toBe("mark");
  });

  it("uses session values over folders, including explicit false, and resets to inherited", () => {
    const local: Settings = { cursorBlink: true, fontSize: 20 };
    const got = withTerminalSettings(global, local, folder);
    expect(got.fontSize).toBe(20);
    expect(got.cursorBlink).toBe(true);
    expect(resetTerminalOverride("cursorBlink")).toEqual({ cursorBlink: undefined });
    expect(withTerminalSettings(global, { fontSize: 20 }, folder).cursorBlink).toBe(false);
  });

  it("keeps overrides isolated between sessions", () => {
    const first = withTerminalSettings(global, { fontSize: 20 }, folder);
    const second = withTerminalSettings(global, {}, folder);
    expect(first.fontSize).toBe(20);
    expect(second.fontSize).toBe(16);
    expect(folder.fontSize).toBe(16);
  });
});
