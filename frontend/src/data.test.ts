import { expect, test } from "vitest";
import { clockWrong } from "./data";

test("a file from the future means that a clock is wrong", () => {
  const now = Date.UTC(2027, 0, 1);
  expect(clockWrong(now + 3_600_000, now)).toBe(true);
  expect(clockWrong(now + 60_000, now)).toBe(false); // clocks are never quite alike
  expect(clockWrong(now - 86_400_000, now)).toBe(false); // it has not written for a day
});
