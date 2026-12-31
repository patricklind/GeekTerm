import type { ReactElement, ReactNode } from "react";
import { expect, test, vi } from "vitest";
import type { Preferences } from "./api";

const hooks = vi.hoisted(() => ({ kept: [] as unknown[], at: 0 }));
vi.mock("react", async (original) => {
  const cell = <T,>(first: () => T) => { const i = hooks.at++; if (!(i in hooks.kept)) hooks.kept[i] = first(); return i; };
  const useState = (first: unknown) => { const i = cell(() => (typeof first === "function" ? first() : first)); return [hooks.kept[i], (v: unknown) => { hooks.kept[i] = typeof v === "function" ? v(hooks.kept[i]) : v; }]; };
  return { ...(await original<object>()), useState, useId: () => "id", useMemo: (f: () => unknown) => f(), useEffect: (f: () => void) => { cell(() => f() ?? null); } };
});
vi.mock("./ui", () => ({ Modal: "modal", Icon: "icon" }));
vi.mock("./api", () => ({ api: { info: async () => null, defaultPreferences: async () => null }, message: String }));
vi.stubGlobal("document", { documentElement: {}, createElement: () => ({ getContext: () => null }) });

type El = ReactElement<Record<string, any>>;
const parts = (n: ReactNode): El[] => (Array.isArray(n) ? n.flatMap(parts) : n && typeof n === "object" && "props" in n ? [n as El, ...parts((n as El).props.children)] : []);
const text = (n: ReactNode): string => (Array.isArray(n) ? n.map(text).join("") : n && typeof n === "object" && "props" in n ? text((n as El).props.children) : typeof n === "string" ? n : "");

test("the search in the settings finds what is on the buttons, and everyday words", async () => {
  const { SettingsDialog } = await import("./settings"), { setLanguage } = await import("./i18n");
  const find = (q: string) => {
    const draw = () => { hooks.at = 0; return parts(SettingsDialog({ prefs: { defaults: {}, off: [], fontFamily: "", theme: "system" } as unknown as Preferences, preview() {}, open() {}, onSaved() {}, onClose() {} })); };
    draw().find((e) => e.props.type === "search")!.props.onChange({ target: { value: q } });
    return draw().filter((e) => e.props.className === "line").map(text).join("\n");
  };
  setLanguage("en");
  for (const [q, want] of [["back up", "Back up database…"], ["backup", "Back up database…"], ["host keys", "Host keys…"], ["shortcut", "Keys…"], ["bug", "Report a bug…"], ["highlighting", "Highlighting…"], ["dark mode", "Theme"]]) expect(find(q), q).toContain(want);
  expect(find("nothing like this")).toBe("");
  setLanguage("da");
  for (const [q, want] of [["sikkerhedskopi", "Sikkerhedskopiér database…"], ["genvej", "Taster…"], ["fejl", "Rapportér en fejl…"]]) expect(find(q), q).toContain(want);
  setLanguage("en");
});
