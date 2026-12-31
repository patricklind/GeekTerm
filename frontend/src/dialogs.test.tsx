import { renderToString } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Folder, Session } from "./api";

vi.mock("@wailsio/runtime", () => ({ Call: { ByName: () => new Promise(() => {}) }, Clipboard: {}, Events: { On: () => () => {} }, Stream: () => ({}), Browser: {}, Window: {} }));
vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {} }));
vi.stubGlobal("document", { createElement: () => ({ style: {} }), documentElement: { style: {} }, addEventListener() {} });
vi.stubGlobal("navigator", { platform: "MacIntel", language: "en" });

const { FolderDialog, RefField, SessionDialog, Trouble, UsedDialog } = await import("./dialogs");
const { Way } = await import("./lock");
const { setLanguage } = await import("./i18n");
const nothing = () => {};
setLanguage("en");
const session = { id: "s1", folderId: "", name: "core-sw", protocol: "ssh", host: "sw1", description: "", tags: [], favorite: false, meta: {}, settings: { fontSize: 20 } } as unknown as Session;

test("the windows of a session and a folder can be drawn", () => {
  for (const x of [session, { ...session, id: "", settings: {} }, { ...session, protocol: "telnet" } as Session]) {
    const html = renderToString(<SessionDialog initial={x} folders={[]} connect={nothing} onClose={nothing} />);
    expect(html).toContain("Terminal settings");
    expect(html).toContain("Scrollback lines");
  }
  const folder = { id: "f1", parentId: "", name: "Site", settings: { bell: "off" } } as unknown as Folder;
  expect(renderToString(<FolderDialog initial={folder} folders={[]} onClose={nothing} />)).toContain("Terminal settings");
});

test("a program that is missing is explained, and other errors are only shown", () => {
  expect(renderToString(<Trouble err="the 1Password CLI (op) is not installed" />)).toContain("developer.1password.com");
  expect(renderToString(<Trouble err="Bitwarden is not logged in. Run “bw login” in a terminal first." />)).toContain("<code class=\"finger\">bw login</code>");
  expect(renderToString(<Trouble err="something else" />)).not.toContain("<button");
});

test("a reference shows the place it is in", () => {
  const field = (value: string) => renderToString(<RefField label="Password" none="Ask when connecting" keychain value={value} onChange={nothing} />);
  expect(field("op://v/i/f")).toMatch(/<option value="op" selected/);
  expect(field("keychain://x")).toContain("Saved in the keychain");
  expect(field("")).not.toContain("Keep the one");
});

test("what uses a profile is named", () => {
  const html = renderToString(<UsedDialog name="P" uses={{ items: [{ kind: "folder", name: "Site" }], count: 3 }} onClose={nothing} />);
  expect(html).toContain("<b>Site</b>");
  expect(html).toContain("and 2 more");
});

test("the way past a forgotten lock has the whole line", () => {
  expect(renderToString(<Way line="x --forget-lock" win />)).toContain("Windows+R");
  expect(renderToString(<Way line="x --forget-lock" />)).toContain("x --forget-lock");
});
