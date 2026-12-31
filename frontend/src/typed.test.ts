import { expect, test } from "vitest";
import { typedSecrets } from "./typed";

const setup = () => {
  const gone: string[][] = [];
  return { gone, x: typedSecrets(async (refs) => { gone.push(refs); }) };
};
const rest = () => new Promise((done) => setTimeout(done));

test("a cancelled dialog gives back what it put in the keychain", async () => {
  const { gone, x } = setup();
  x.add("keychain://a");
  x.add("keychain://b");
  expect(gone).toEqual([]);
  x.close();
  await rest();
  expect(gone).toEqual([["keychain://a", "keychain://b"]]);
  // This one was still on its way to the keychain.
  x.add("keychain://c");
  expect(gone[1]).toEqual(["keychain://c"]);
});

test("nothing is asked for when nothing was typed", async () => {
  const { gone, x } = setup();
  x.close();
  await rest();
  expect(gone).toEqual([]);
});

test("a save that is under way comes first, also when it fails", async () => {
  for (const ok of [true, false]) {
    const { gone, x } = setup();
    let end = () => {};
    const saved = x.save(new Promise<string>((yes, no) => { end = () => (ok ? yes("p") : no(new Error("x"))); }));
    x.add("keychain://a");
    x.close();
    await rest();
    expect(gone).toEqual([]);
    end();
    await saved.catch(() => {});
    await rest();
    expect(gone).toEqual([["keychain://a"]]);
  }
});
