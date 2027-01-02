import { renderToString } from "react-dom/server";
import { expect, test, vi } from "vitest";

vi.mock("@wailsio/runtime", () => ({ Call: { ByName: () => new Promise(() => {}) }, Clipboard: {}, Events: { On: () => () => {} } }));
vi.stubGlobal("navigator", { platform: "MacIntel", language: "en" });

const { atSpot, Modal, nameField, Row, Several, spotOf, turn } = await import("./ui");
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

/** A dialog with one list, whose rows have the buttons that are named, and one button after it. */
const listed = (rows: string[][], after = "New profile") => {
  const button = (name: string, li: unknown = null) => ({ tagName: "BUTTON", disabled: name.startsWith("-"), textContent: name, getAttribute: () => null, closest: () => li });
  const last = button(after), list = { children: [] as { parentElement: unknown; querySelectorAll: () => unknown[] }[], nextElementSibling: last };
  for (const names of rows) { const li = { parentElement: list, querySelectorAll: () => all }, all: unknown[] = names.map((n) => button(n, li)); list.children.push(li); }
  const buttons = () => [...list.children.flatMap((li) => li.querySelectorAll()), last];
  return { box: { querySelectorAll: (s: string) => (s === "button" ? buttons() : [list]) } as never, get: (name: string) => buttons().find((b) => (b as typeof last).textContent === name) as unknown as Element };
};
const three = [["Edit a", "Delete a"], ["Edit b", "Delete b"], ["Edit c", "Delete c"]];
/** Where the focus goes when the list comes back as another one. */
const back = (pressed: string, rows: string[][]) => { const was = listed(three), now = listed(rows); return atSpot(now.box, spotOf(was.box, was.get(pressed)))?.textContent; };
test("after a dialog about one row, the list has its place again", () => {
  expect(back("Edit b", three)).toBe("Edit b");
  expect(back("Edit b", [three[0], ["Edit x", "Delete x"], three[2]])).toBe("Edit x"); // it got another name
  expect(back("Edit b", [["Edit 0", "Delete 0"], ...three])).toBe("Edit b"); // it moved
  expect(back("New profile", three)).toBe("New profile");
});
test("and when the row is gone, the one that took its place, or what is after the list", () => {
  expect(back("Delete b", [three[0], three[2]])).toBe("Delete c");
  expect(back("Delete c", [three[0], three[1]])).toBe("Delete b");
  expect(back("Delete b", [three[0], ["Edit c", "-Delete c"]])).toBe("Edit c"); // a button that is off cannot have it
  expect(back("Delete a", [])).toBe("New profile");
});

test("a question waits for a dialog that is open, and then stays", () => {
  expect(turn(undefined, "p1:1", true)).toBeUndefined();
  expect(turn(undefined, "p1:1", false)).toBe("p1:1");
  expect(turn("p1:1", "p1:1", true)).toBe("p1:1"); // its own dialog is open now
  expect(turn("p1:1", "p2:1", true)).toBeUndefined();
  expect(turn("p1:1", undefined, true)).toBeUndefined();
});
