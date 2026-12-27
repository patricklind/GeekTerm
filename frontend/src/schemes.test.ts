import { expect, test } from "vitest";
import { allSchemes, contrast, copyOf, schemeName, SCHEMES, setOwn, themeOf } from "./schemes";

test("every colour can be read on its background", () => {
  for (const { id, name, theme } of SCHEMES) {
    for (const [k, v] of Object.entries(theme)) {
      expect(v, `${name} ${k}`).toMatch(/^#[0-9a-f]{6}$/);
      if (["background", "cursorAccent", "selectionBackground"].includes(k) || (!id && k === "black")) continue;
      expect(contrast(v as string, theme.background), `${name} ${k}`).toBeGreaterThanOrEqual(3);
    }
    expect(contrast(theme.foreground, theme.selectionBackground!), name).toBeGreaterThanOrEqual(4.5);
  }
});

test("a scheme that is gone becomes the standard one", () => {
  expect(themeOf({ darkScheme: "gone", lightScheme: "" }, true)).toBe(SCHEMES[0].theme);
  expect(themeOf({ darkScheme: "", lightScheme: "overcast" }, false).background).toBe("#e4e8ec");
});

test("the user's own schemes are used like the others", () => {
  const mine = { ...copyOf(SCHEMES[1], "own-abcdefgh", "Standard"), background: "#010203" };
  expect(mine.colours).toHaveLength(16);
  setOwn([mine]);
  expect(themeOf({ darkScheme: "own-abcdefgh", lightScheme: "" }, true).background).toBe("#010203");
  expect(themeOf({ darkScheme: "", lightScheme: "" }, false, "own-abcdefgh").brightRed).toBe(SCHEMES[1].theme.brightRed);
  expect(schemeName(allSchemes().at(-1)!)).toBe("Standard");
  setOwn([]);
  expect(themeOf({ darkScheme: "own-abcdefgh", lightScheme: "" }, true)).toBe(SCHEMES[0].theme);
});
