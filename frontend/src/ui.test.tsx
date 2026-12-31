import { renderToString } from "react-dom/server";
import { expect, test, vi } from "vitest";

vi.mock("@wailsio/runtime", () => ({ Call: { ByName: () => new Promise(() => {}) }, Clipboard: {}, Events: { On: () => () => {} } }));
vi.stubGlobal("navigator", { platform: "MacIntel", language: "en" });

const { Modal, nameField, Row, Several } = await import("./ui");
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

/** A field without a page around it. */
const field = (tagName: string, start: Record<string, string> = {}) => {
  const at = { ...start };
  return { at, querySelector: () => ({ tagName, getAttribute: (k: string) => at[k] ?? null, setAttribute: (k: string, v: string) => { at[k] = v; }, removeAttribute: (k: string) => { delete at[k]; } }) };
};
test("the explanation below a field describes it and is not in its name", () => {
  const html = renderToString(<Row label="Port" hint="Usually 22"><input /></Row>), id = /<span id="([^"]+)">Port<\/span>/.exec(html)?.[1];
  expect(id).toBeTruthy();
  expect(html).toContain(`<small id="${id}h">Usually 22</small>`);
  const f = field("INPUT");
  nameField(f, "n", "nh", true);
  expect(f.at).toEqual({ "aria-labelledby": "n", "aria-describedby": "nh" });
  nameField(f, "n", "nh", true); // drawn again
  expect(f.at["aria-describedby"]).toBe("nh");
  nameField(f, "n", "nh", false); // the explanation went away
  expect(f.at).toEqual({ "aria-labelledby": "n" });
});
test("a field keeps the name and the description it has", () => {
  const f = field("SELECT", { "aria-label": "Unit", "aria-describedby": "other" });
  nameField(f, "n", "nh", true);
  expect(f.at).toEqual({ "aria-label": "Unit", "aria-describedby": "other nh" });
  const b = field("BUTTON");
  nameField(b, "n", "nh", true);
  expect(b.at).toEqual({});
});
test("the explanation also describes a field for several sessions", () => {
  const html = renderToString(<Several value={{ keys: new Set(["port"]), toggle() {} }}><Row k="port" label="Port" hint="Usually 22"><input /></Row></Several>);
  const id = /<small id="([^"]+)">/.exec(html)?.[1];
  expect(html).toContain(`<fieldset aria-label="Port" aria-describedby="${id}"`);
});
