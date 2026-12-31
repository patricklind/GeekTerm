import { expect, test } from "vitest";
import { allow, allows, placeIn } from "./filelist";

test("the cursor follows its file when others come and go", () => {
  expect(placeIn(["a", "b", "c"], ["0", "a", "b", "c"], 1)).toBe(2);
  expect(placeIn(["a", "b", "c"], ["a", "c"], 1)).toBe(1); // the one after it
  expect(placeIn(["a", "b"], ["a"], 1)).toBe(0);
  expect(placeIn(["a"], [], 0)).toBe(0);
  expect(placeIn([], ["a", "b"], 0)).toBe(0);
});

test("the boxes and the number of the permissions say the same", () => {
  expect([0, 1, 2].map((w) => [4, 2, 1].map((b) => allows("640", w, b)))).toEqual([[true, true, false], [true, false, false], [false, false, false]]);
  expect(allow("644", 0, 1, true)).toBe("744");
  expect(allow("744", 1, 4, false)).toBe("704");
  expect(allow("644", 2, 4, true)).toBe("644");
  // A number that is half written is no reason to fail.
  expect(allows("6", 2, 4)).toBe(false);
  expect(allows("9x", 0, 4)).toBe(false);
  expect(allow("6", 2, 4, true)).toBe("604");
  expect(allow("9x", 1, 1, true)).toBe("010");
});
