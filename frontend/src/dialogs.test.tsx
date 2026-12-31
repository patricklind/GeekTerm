import { renderToString } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Folder, Session } from "./api";

vi.mock("@wailsio/runtime", () => ({ Call: { ByName: () => new Promise(() => {}) }, Clipboard: {}, Events: { On: () => () => {} }, Stream: () => ({}), Browser: {}, Window: {} }));
vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {} }));
vi.stubGlobal("document", { createElement: () => ({ style: {} }), documentElement: { style: {} }, addEventListener() {} });
vi.stubGlobal("navigator", { platform: "MacIntel", language: "en" });

const { FolderDialog, MoveToDialog, ProfileDialog, QuestionDialog, QuickDialog, RefField, SessionDialog, Trouble, UsedDialog } = await import("./dialogs");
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

test("a question at the login is in the language of the user, and the user name cannot be empty", () => {
  setLanguage("da");
  const ask = (q: object) => renderToString(<QuestionDialog name="" reply={nothing} q={{ kind: "auth", host: "h:22", text: "", ...q } as never} />);
  const name = ask({ text: "User name", fields: [{ label: "User name", echo: true, required: true }] });
  expect(name).toContain("Brugernavn");
  expect(name).toMatch(/<input[^>]* required=""/);
  const pass = ask({ text: "The password was rejected.\nWelcome", fields: [{ label: "Password", echo: false }] });
  expect(pass).toContain("Adgangskoden blev afvist.\nWelcome");
  expect(pass).not.toMatch(/<input[^>]* required=""/);
  // A script in a local terminal asks without a host.
  expect(ask({})).toContain("Log ind på h:22");
  expect(ask({ host: "" })).not.toContain("Log ind på");
  expect(ask({ kind: "hostkey", certificate: { subject: "", issuer: "", until: "", sha256: "", why: "it has expired" } })).toContain("det er udløbet");
  setLanguage("en");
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
