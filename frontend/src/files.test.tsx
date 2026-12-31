import type { ReactElement, ReactNode } from "react";
import { beforeEach, expect, test, vi } from "vitest";
import type { Entry, Listing } from "./api";

// There is no DOM in these tests. The panel is called as the function that it
// is, with hooks that keep their values between calls, and what it returns is
// searched for the parts that a user acts on.
const hooks = vi.hoisted(() => ({ kept: [] as unknown[], at: 0 }));
vi.mock("react", async (original) => {
  const cell = <T,>(first: () => T) => { const i = hooks.at++; if (!(i in hooks.kept)) hooks.kept[i] = first(); return i; };
  const useState = (first: unknown) => {
    const i = cell(() => (typeof first === "function" ? first() : first));
    return [hooks.kept[i], (v: unknown) => { hooks.kept[i] = typeof v === "function" ? v(hooks.kept[i]) : v; }];
  };
  return { ...(await original<object>()), useState, useRef: (v: unknown) => hooks.kept[cell(() => ({ current: v }))], useMemo: (f: () => unknown) => f(), useCallback: (f: unknown) => f, useEffect: (f: () => void) => { cell(() => f() ?? null); } };
});
const events = vi.hoisted(() => ({}) as Record<string, (e: unknown) => void>);
vi.mock("@wailsio/runtime", () => ({ Events: { On: (n: string, f: (e: unknown) => void) => { events[n] = f; return () => {}; } } }));
vi.mock("./ui", () => ({ Modal: "modal", ContextMenu: "menu", Icon: "icon", Row: "row", amount: () => "", usePace: () => 0 }));
const api = vi.hoisted(() => ({ files: vi.fn(), transfers: vi.fn(async () => []), deleteFiles: vi.fn(async () => {}), renameFile: vi.fn(async () => {}), permissions: vi.fn(async () => {}), makeFolder: vi.fn(async () => {}), download: vi.fn(async () => true), chooseFiles: vi.fn(), compareFiles: vi.fn(), upload: vi.fn(async () => {}) }));
vi.mock("./api", () => ({ api, message: String }));
vi.stubGlobal("document", { documentElement: {}, querySelector: () => null });

const { FilesPanel } = await import("./files");
const { setLanguage } = await import("./i18n");
setLanguage("en");

type El = ReactElement<Record<string, any>>;
const parts = (n: ReactNode): El[] => (Array.isArray(n) ? n.flatMap(parts) : n && typeof n === "object" && "props" in n ? [n as El, ...parts((n as El).props.children)] : []);
const text = (n: ReactNode): string => (Array.isArray(n) ? n.map(text).join("") : n && typeof n === "object" && "props" in n ? text((n as El).props.children) : typeof n === "string" ? n : "");
let term = 0;
const draw = () => { hooks.at = 0; return parts(FilesPanel({ term: `t${term}`, title: "srv", onClose() {} })); };
const settle = () => new Promise((r) => setTimeout(r));
const file = (name: string, dir = false) => ({ name, dir, size: 1, mode: "", perm: "644", modified: 0, link: false }) as Entry;
const listing = (path: string, entries: Entry[], total = entries.length): Listing => ({ path, entries, total });
const row = (name: string) => draw().find((e) => e.props.role === "option" && text(e.props.children).includes(name))!;
const list = () => draw().find((e) => e.props.role === "listbox")!;
const press = (key: string) => list().props.onKeyDown({ key, preventDefault() {} });
const modal = () => draw().find((e) => e.type === "modal");
// The window for a name is a component of its own.
const named = () => draw().find((e) => typeof e.type === "function" && e.props.pattern)!;

let arrive: (l: Listing) => void;
/** The panel shows /old, and /old/sub has been opened but is not there yet. */
beforeEach(async () => {
  hooks.kept = []; term++;
  vi.clearAllMocks();
  api.files.mockReset().mockResolvedValueOnce(listing("/old", [file("sub", true), file("same")]));
  draw();
  await settle();
  row("same").props.onClick({});
  api.files.mockImplementationOnce(() => new Promise((r) => { arrive = r; }));
});
const openSub = () => row("sub").props.onDoubleClick();
const other = async () => { arrive(listing("/old/sub", [file("same"), file("else")])); await settle(); expect(list().props["aria-label"]).toBe("/old/sub"); api.files.mockResolvedValue(listing("/old", [])); };

test("what is deleted is in the folder where it was chosen", async () => {
  openSub();
  press("Delete");
  await other();
  const says = text(modal()!.props.children);
  await modal()!.props.onSubmit();
  expect(api.deleteFiles.mock.calls).toEqual([[`t${term}`, "/old", ["same"]]]);
  expect(says).toContain("/old");
  await settle();
  expect(list().props["aria-label"]).toBe("/old/sub"); // the user is not sent back
});

test("so is what gets another name", async () => {
  openSub();
  press("F2");
  await other();
  await named().props.onSubmit("new");
  expect(api.renameFile.mock.calls).toEqual([[`t${term}`, "/old", "same", "new"]]);
});

test("a menu that is open stays with its folder", async () => {
  openSub();
  row("same").props.onContextMenu({ clientX: 0, clientY: 0, preventDefault() {}, stopPropagation() {} });
  const items = draw().find((e) => e.type === "menu")!.props.at.items as ({ label: string; run: () => void } | null)[];
  await other();
  items.find((x) => x?.label === "Permissions…")!.run();
  await named().props.onSubmit("600");
  expect(api.permissions.mock.calls).toEqual([[`t${term}`, "/old", "same", 0o600]]);
  items.find((x) => x?.label === "Delete…")!.run();
  await modal()!.props.onSubmit();
  expect(api.deleteFiles.mock.calls).toEqual([[`t${term}`, "/old", ["same"]]]);
});

test("and a new folder", async () => {
  openSub();
  draw().find((e) => e.type === "button" && text(e) === "New folder")!.props.onClick();
  await other();
  await named().props.onSubmit("made");
  expect(api.makeFolder.mock.calls).toEqual([[`t${term}`, "/old", "made"]]);
});

test("the folder is read again when it is still shown", async () => {
  press("Delete");
  api.files.mockReset().mockResolvedValue(listing("/old", [file("sub", true)]));
  await modal()!.props.onSubmit();
  await settle();
  expect(api.files.mock.calls).toEqual([[`t${term}`, "/old"]]);
  expect(row("same")).toBeUndefined();
});

test("that some are missing is told outside the list, where it is seen", async () => {
  openSub();
  arrive(listing("/old/sub", [file("a"), file("b")], 7000));
  await settle();
  const note = (all: El[]) => all.some((e) => e.type === "p" && text(e).includes("Only 2 of 7000 are shown."));
  expect(note(draw())).toBe(true);
  expect(note(parts(list().props.children))).toBe(false);
});

const later = <T,>() => { let done!: (v: T) => void; return { wait: new Promise<T>((r) => { done = r; }), done }; };
const button = { getBoundingClientRect: () => ({ left: 7, bottom: 9 }) };
const uploadMenu = () => {
  draw().find((e) => e.type === "button" && text(e) === "Upload")!.props.onClick({ currentTarget: button });
  return draw().find((e) => e.type === "menu")!.props.at.items as { run: () => void }[];
};

test("files go to the folder that was shown when they were asked for", async () => {
  const pick = later<string>();
  api.chooseFiles.mockReturnValueOnce(pick.wait);
  api.compareFiles.mockResolvedValue({ inUse: [] });
  openSub();
  const items = uploadMenu();
  await other(); // while the menu is open
  draw();
  items[0].run();
  pick.done("p");
  await settle();
  expect(api.compareFiles.mock.calls).toEqual([[`t${term}`, "/old", "p"]]);
  expect(api.upload.mock.calls).toEqual([[`t${term}`, "/old", "p", false]]);
});

test("files that are dropped go to the folder they were dropped on", async () => {
  const same = later<unknown>();
  api.compareFiles.mockReturnValueOnce(same.wait);
  openSub();
  events.dropped({ data: { term: `t${term}`, pick: "p" } });
  await other();
  draw();
  same.done({ inUse: [] });
  await settle();
  expect(api.upload.mock.calls).toEqual([[`t${term}`, "/old", "p", false]]);
});

test("the question whether to replace waits for the window that is open", async () => {
  const one = later<unknown>(), two = later<unknown>();
  api.compareFiles.mockReturnValueOnce(one.wait).mockReturnValueOnce(two.wait);
  for (const pick of ["p1", "p2"]) events.dropped({ data: { term: `t${term}`, pick } });
  press("Delete");
  const title = modal()!.props.title;
  one.done({ inUse: ["first"] });
  two.done({ inUse: ["second"] });
  await settle();
  expect(modal()!.props.title).toBe(title);
  modal()!.props.onClose();
  expect(text(modal()!.props.children)).toContain("first");
  await modal()!.props.onSubmit();
  expect(text(modal()!.props.children)).toContain("second");
  modal()!.props.onClose();
  expect(modal()).toBeUndefined();
  expect(api.deleteFiles).not.toHaveBeenCalled();
  expect(api.upload.mock.calls).toEqual([[`t${term}`, "/old", "p1", true]]);
});

test("what is in the menu of a file can be reached from a button", async () => {
  const more = () => draw().find((e) => e.type === "button" && text(e) === "More…")!;
  expect(more().props.disabled).toBe(false); // "same" is chosen
  more().props.onClick({ currentTarget: button });
  const at = draw().find((e) => e.type === "menu")!.props.at;
  expect([at.x, at.y]).toEqual([7, 9]);
  expect(at.items.filter(Boolean).map((x: { label: string }) => x.label)).toEqual(["Download…", "Rename…", "Permissions…", "Delete…"]);
  at.items.find((x: { label: string } | null) => x?.label === "Delete…").run();
  await modal()!.props.onSubmit();
  expect(api.deleteFiles.mock.calls).toEqual([[`t${term}`, "/old", ["same"]]]);
});
test("and is about nothing when nothing is chosen", () => {
  row("same").props.onClick({ metaKey: true });
  expect(draw().find((e) => e.type === "button" && text(e) === "More…")!.props.disabled).toBe(true);
});
