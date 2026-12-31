import { renderToString } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Folder, Session } from "./api";

vi.mock("@wailsio/runtime", () => ({ Call: { ByName: () => new Promise(() => {}) }, Clipboard: {}, Events: { On: () => () => {} }, Stream: () => ({}), Browser: {}, Window: {} }));
vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {} }));
vi.stubGlobal("document", { createElement: () => ({ style: {} }), documentElement: { style: {} }, addEventListener() {} });
vi.stubGlobal("navigator", { platform: "MacIntel", language: "en" });

const { FolderDialog, QuestionDialog, SessionDialog } = await import("./dialogs");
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

test("a question at the login is in the language of the user, and the user name cannot be empty", () => {
  setLanguage("da");
  const ask = (q: object) => renderToString(<QuestionDialog name="" reply={nothing} q={{ kind: "auth", host: "h:22", text: "", ...q } as never} />);
  const name = ask({ text: "User name", fields: [{ label: "User name", echo: true, required: true }] });
  expect(name).toContain("Brugernavn");
  expect(name).toMatch(/<input[^>]* required=""/);
  const pass = ask({ text: "The password was rejected.\nWelcome", fields: [{ label: "Password", echo: false }] });
  expect(pass).toContain("Adgangskoden blev afvist.\nWelcome");
  expect(pass).not.toMatch(/<input[^>]* required=""/);
  expect(ask({ kind: "hostkey", certificate: { subject: "", issuer: "", until: "", sha256: "", why: "it has expired" } })).toContain("det er udløbet");
  setLanguage("en");
});
