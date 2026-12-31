import { renderToString } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Folder, Session } from "./api";

vi.mock("@wailsio/runtime", () => ({ Call: { ByName: () => new Promise(() => {}) }, Clipboard: {}, Events: { On: () => () => {} }, Stream: () => ({}), Browser: {}, Window: {} }));
vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {} }));
vi.stubGlobal("document", { createElement: () => ({ style: {} }), documentElement: { style: {} }, addEventListener() {} });
vi.stubGlobal("navigator", { platform: "MacIntel", language: "en" });

const { FolderDialog, MoveToDialog, ProfileDialog, QuestionDialog, QuickDialog, SessionDialog } = await import("./dialogs");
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
const draw = (x: Partial<Session>) => renderToString(<SessionDialog initial={{ ...session, ...x } as Session} folders={[]} connect={nothing} onClose={nothing} />);

test("a session asks for an address in plain words, and hides what few need", () => {
  const html = draw({ id: "", settings: {} });
  expect(html).toContain("Name or IP address, such as 10.0.0.5");
  expect(html).toContain("Save a password…");
  expect(html).toMatch(/<details class="fold"><summary>SSH key and jump host/);
  expect(draw({ settings: { jumpHostId: "s2" } })).toMatch(/<details class="fold" open=""><summary>SSH key and jump host/);
});
test("port forwards are fields, apart from those that say more", () => {
  const html = draw({ settings: { forwards: ["L 8080:intranet:80", "L 0.0.0.0:81:intranet:80"] } });
  expect(html).toContain('value="8080"');
  expect(html).toContain('value="intranet"');
  expect(html).toContain('value="L 0.0.0.0:81:intranet:80"');
});
test("a new host is told of with its fingerprint and what to do with it", () => {
  const html = renderToString(<QuestionDialog q={{ kind: "hostkey", host: "sw1", text: "", fingerprint: "SHA256:abc" }} name="sw1" reply={nothing} />);
  expect(html).toContain("SHA256:abc");
  expect(html).toContain("Ask whoever runs the server");
});
test("the other windows can be drawn", () => {
  expect(renderToString(<QuickDialog recent={[session]} onClose={nothing} onConnect={nothing} open={nothing} />)).toContain("Connects with SSH.");
  const folders = [{ id: "f1", parentId: "", name: "Site", settings: {} }, { id: "f2", parentId: "f1", name: "Rack", settings: {} }] as unknown as Folder[];
  const move = renderToString(<MoveToDialog name="Site" not="f1" folders={folders} land={async () => {}} onClose={nothing} />);
  expect(move).toContain("(top level)");
  expect(move).not.toContain("Rack");
  const profile = { id: "", name: "sw1", username: "admin", usernameRef: "", passwordRef: "", otpRef: "", keyPath: "", passphraseRef: "", agentSocket: "system" };
  expect(renderToString(<ProfileDialog initial={profile} keychain done={nothing} onClose={nothing} />)).toContain("Save in keychain");
  expect(renderToString(<ProfileDialog initial={profile} done={nothing} onClose={nothing} />)).not.toContain("Save in keychain");
});
