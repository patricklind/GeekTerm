import { expect, test } from "vitest";
import { isShut, setShut, whenOpen } from "./shut";

test("what must wait for the lock runs once, when it opens", () => {
  const seen: string[] = [];
  whenOpen(() => seen.push("now"));
  setShut(true);
  expect(isShut()).toBe(true);
  whenOpen(() => seen.push("later"));
  whenOpen(() => seen.push("never"))();
  setShut(true);
  expect(seen).toEqual(["now"]);
  setShut(false);
  setShut(true);
  setShut(false);
  expect(seen).toEqual(["now", "later"]);
});
