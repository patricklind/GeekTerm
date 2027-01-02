import { expect, test, vi } from "vitest";
import { renderToString } from "react-dom/server";
import type { SyncComputer, SyncState } from "./api";

vi.mock("@wailsio/runtime", () => ({ Call: {}, Clipboard: {}, Events: { On: () => () => {} } }));
Object.assign(globalThis, { window: globalThis, document: { querySelector: () => null, documentElement: { lang: "" }, addEventListener() {}, removeEventListener() {} } });
const { codeDone, codeShape, how, Meet, NearDialog, together } = await import("./near");
(await import("./i18n")).setLanguage("en");

const pc = (x: Partial<SyncComputer>): SyncComputer => ({ id: "1", name: "office", at: 1, seen: 0, away: false, refused: false, address: "", via: "", ...x });

test("a code that is typed gets the shape of the one that is shown", () => {
  for (const [typed, want] of [["k7om4irt9wpl", "K70M-41RT-9WP1"], ["K70M - 41RT - 9WP1", "K70M-41RT-9WP1"], ["k70m4", "K70M-4"], ["K70M-", "K70M"], ["K70M-41RT-9WP1XYZ", "K70M-41RT-9WP1"], ["", ""], ["u!é", ""]])
    expect(codeShape(typed)).toBe(want);
  expect(codeDone("K70M-41RT-9WP1")).toBe(true);
  expect(codeDone("K70M-41RT-9WP")).toBe(false);
});

test("how it goes with a computer", () => {
  expect(how(pc({ refused: true, away: true, seen: 5 })).bad).toBe(true);
  expect(how(pc({ away: true, seen: 5 })).on).toBeFalsy();
  expect(how(pc({})).on).toBeFalsy();
  expect(how(pc({ seen: 5 })).on).toBe(true);
});

test("the headline is only good when all are connected", () => {
  const on = pc({ seen: 5 }), off = pc({ away: true });
  expect(together([])).toBe("No other computer yet");
  expect(together([off])).toBe("Waiting for the other computers");
  expect(together([on, off])).toBe("1 of 2 other computers are connected");
  expect(together([on, on])).toBe("The computers are kept alike");
});

test("the window shows each computer, and both ways to begin", () => {
  const state = { on: true, direct: true, name: "here", addresses: [], port: 47470, computers: [pc({ seen: 5, name: "office" }), pc({ id: "2", name: "", away: true })], offer: null, met: "", metError: "", error: "" } as unknown as SyncState;
  const load = async () => {};
  const html = renderToString(<NearDialog state={state} load={load} onClose={() => {}} off={() => {}} about={null} greet="office" />);
  expect(html).toContain("office is connected.");
  expect(html).toContain('aria-label="Remove office"');
  expect(html).toContain("No name");
  const meet = renderToString(<Meet state={state} load={load} met={() => {}} />);
  expect(meet.match(/<button/g)).toHaveLength(2);
  expect(meet.match(/data-next/g)).toHaveLength(1);
});
