import { renderToString } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Folder, Session } from "./api";

vi.mock("@wailsio/runtime", () => ({ Call: { ByName: () => new Promise(() => {}) }, Clipboard: {}, Events: { On: () => () => {} }, Stream: () => ({}), Browser: {}, Window: {} }));
vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {} }));
vi.stubGlobal("document", { createElement: () => ({ style: {} }), documentElement: { style: {} }, addEventListener() {} });
vi.stubGlobal("navigator", { platform: "MacIntel", language: "en" });

const { FolderDialog, SessionDialog } = await import("./dialogs");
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
