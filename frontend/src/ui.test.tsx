import { renderToString } from "react-dom/server";
import { expect, test, vi } from "vitest";

vi.mock("@wailsio/runtime", () => ({ Call: { ByName: () => new Promise(() => {}) }, Clipboard: {}, Events: { On: () => () => {} } }));
vi.stubGlobal("navigator", { platform: "MacIntel", language: "en" });

const { Modal } = await import("./ui");
const { addWord, announce, listen } = await import("./spoken");

test("a dialog has a place for messages, which is empty when it opens", () => {
  announce("came before");
  const html = renderToString(<Modal title="Settings" onClose={() => {}}><p>text</p></Modal>);
  expect(html).toMatch(/<div class="hear" role="status" aria-atomic="false"><\/div><\/dialog>$/);
});
test("those who listen hear each message, also the same one twice", () => {
  let all: { id: number; text: string }[] = [];
  const off = listen((w) => { all = addWord(all, w); });
  announce("sw1: Disconnected: connection lost");
  announce("sw1: Disconnected: connection lost");
  off();
  announce("later");
  expect(all.map((w) => w.text)).toEqual(["sw1: Disconnected: connection lost", "sw1: Disconnected: connection lost"]);
  expect(new Set(all.map((w) => w.id)).size).toBe(2);
});
