import { expect, test } from "vitest";
import { palette } from "./colours";

test("the 256-colour palette", () => {
  const theme = { black: "#010101", brightWhite: "#fefefe" };
  expect([0, 15, 16, 196, 21, 231, 232, 255].map((n) => palette(n, theme))).toEqual(["#010101", "#fefefe", "#000000", "#ff0000", "#0000ff", "#ffffff", "#080808", "#eeeeee"]);
});
