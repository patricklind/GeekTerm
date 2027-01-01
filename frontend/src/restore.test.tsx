import { renderToString } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { BackupInfo, SetupState } from "./api";

vi.mock("@wailsio/runtime", () => ({ Application: {}, Call: { ByName: () => new Promise(() => {}) }, Clipboard: {}, Events: { On: () => () => {} } }));
vi.stubGlobal("document", { documentElement: {} });

const { BackupDone, keyOf, missing, RestoredDialog } = await import("./restore");
const { Gate } = await import("./welcome");
const { setLanguage } = await import("./i18n");
const nothing = () => {};
setLanguage("en");

test("every state before the data is open has a way on", () => {
  const at = (need: string, more: Partial<SetupState> = {}) => renderToString(<Gate first={{ need, dir: "/data", standard: "/std", language: "en", fixed: false, problem: "", ...more }} />);
  expect(at("place")).toContain("Put back a backup");
  expect(at("drive")).toContain("Put back a backup");
  expect(at("drive")).not.toContain("Start again with empty data"); // the data may only be away
  expect(at("key")).toContain("I do not have the password");
  const broken = at("repair", { problem: "file is not a database (26)" });
  for (const x of ["file is not a database (26)", "/data", "Try again", "Put back a backup", "Another folder", "Start again with empty data"]) expect(broken).toContain(x);
  expect(at("repair", { fixed: true })).not.toContain("Another folder");
});

test("a backup is not put back before what it needs is typed", () => {
  const info: BackupInfo = { name: "a.db", at: 1, encrypted: true, password: true };
  expect(missing(null, "x")).toBe(true);
  expect(missing(info, "")).toBe(true);
  expect(missing(info, "x")).toBe(false);
  expect(missing({ ...info, password: false }, "")).toBe(false);
  expect(missing(info, "x", true)).toBe(true);
  expect(missing(info, "x", true, "y")).toBe(false);
});

test("the key of a backup has the name that the core gives it", () => {
  expect(keyOf("/a.b/geekterm-2026-12-31.db")).toBe("/a.b/geekterm-2026-12-31.key");
  expect(keyOf("/a.b/copy")).toBe("/a.b/copy.key");
  expect(keyOf("C:\\x.y\\copy.db")).toBe("C:\\x.y\\copy.key");
  expect(renderToString(<BackupDone path="/x/copy.db" onClose={nothing} />)).toContain("/x/copy.key");
});

test("what was replaced is told, and where it is", () => {
  const v = { at: 1, kept: "/data/earlier-data-1", empty: false, sync: true, failed: "" };
  const html = renderToString(<RestoredDialog v={v} onClose={nothing} />);
  expect(html).toContain("/data/earlier-data-1");
  expect(html).toContain("The synchronisation is off");
  expect(renderToString(<RestoredDialog v={{ ...v, failed: "no room" }} onClose={nothing} />)).toContain("The data is as it was before");
});

test("what a backup may no longer do is told, and only when there is something", () => {
  const told = (legacy: number) => renderToString(<RestoredDialog v={{ at: 1, kept: "", empty: false, sync: false, failed: "", legacy }} onClose={nothing} />);
  expect(told(3)).toContain("Sessions that had it: 3.");
  expect(told(0)).not.toContain("old encryption");
});
