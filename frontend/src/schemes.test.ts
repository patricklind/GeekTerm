import { expect, test } from "vitest";
import { SCHEMES, themeOf } from "./schemes";

const light = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)).reduce((s, c, i) => s + c * [0.2126, 0.7152, 0.0722][i], 0);
const contrast = (a: string, b: string) => { const [x, y] = [light(a), light(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };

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
