// Colours of the terminal. The values are our own; the test checks that every
// colour can be read on its background.
import type { ITheme } from "@xterm/xterm";
import type { OwnScheme } from "./api";
import { t } from "./i18n";

const NAMES = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"] as const;
/** Background, text, cursor and selection; the eight colours; the eight bright ones. */
function scheme(id: string, name: string, dark: boolean, base: string, plain: string, bright: string) {
  const [background, foreground, cursor, selectionBackground] = base.split(" "), a = plain.split(" "), b = bright.split(" ");
  const theme: ITheme & { background: string; foreground: string } = { background, foreground, cursor, cursorAccent: background, selectionBackground };
  NAMES.forEach((n, i) => { theme[n] = a[i]; theme[`bright${n[0].toUpperCase()}${n.slice(1)}` as "brightRed"] = b[i]; });
  return { id, name, dark, theme };
}
export type Scheme = ReturnType<typeof scheme>;
export const SCHEMES: Scheme[] = [
  scheme("", "Standard", true, "#10161f #d7dee8 #38d9a9 #2f5568",
    "#1c2532 #ff7a7a #4fd6a0 #e8c468 #6cb0ff #d59bff #5fd4e6 #c9d2de",
    "#6f7f93 #ff9d9d #7ff0c2 #ffe08f #9ccaff #e6c0ff #95ecf8 #ffffff"),
  scheme("server-room", "Server room", true, "#0b0d10 #d4d7da #5cc8ff #27455a",
    "#696f76 #ef6b62 #69c46d #d6b04c #5c9ded #bd83d9 #48bdb9 #c6cacd",
    "#858c94 #ff8f84 #91de91 #f0cf77 #8bbcff #d8a8ef #7ddcd7 #fafbfc"),
  scheme("copper-rack", "Copper rack", true, "#1d1714 #eaded3 #f0a05a #5a4030",
    "#84746a #ec7a62 #a3bd68 #e2ae57 #80a9cc #cf8faf #78b9a8 #d9cbbf",
    "#9d8b7f #ff9d85 #c0d98a #f8ca7e #a5c7e4 #e8b0ca #9cd5c5 #fff8f0"),
  scheme("deep-fjord", "Deep fjord", true, "#0c2230 #d3e3ea #ffc66b #1f5266",
    "#6b8696 #f58a80 #6bcf9b #e6c36a #72b5ee #c4a0ec #55cbd2 #c3d5dd",
    "#86a1b0 #ffaaa1 #95e6b9 #fbdc92 #a0d0fb #dcc0fa #8ce3e8 #f7fcff"),
  scheme("plum-dusk", "Plum dusk", true, "#211a2b #e6deee #f0a6d2 #4d3d66",
    "#81748f #f37f95 #86cc94 #e3bd72 #8cabf5 #d194ea #74c6d3 #d2c8dc",
    "#998ba8 #ffa3b3 #abe3b4 #f6d796 #afc6ff #e6b8f8 #9fe0ea #fffaff"),
  scheme("", "Standard", false, "#ffffff #1b2430 #0f8f6c #b9e3d7",
    "#1b2430 #c0272d #137a4d #8a6100 #1660b8 #8b35b5 #0b7285 #6a7685",
    "#566272 #a51d22 #0e6640 #6f4e00 #0f4c94 #702a93 #085b6a #3b4756"),
  scheme("office-daylight", "Office daylight", false, "#fbfcfd #1f2933 #0b7d5e #bfdff0",
    "#1f2933 #b8292f #1d7341 #805b00 #1d5fae #84369f #0f6d7c #68747f",
    "#4f5b67 #97191f #115a30 #654700 #134a8c #68257f #09545f #38434d"),
  scheme("drafting-paper", "Drafting paper", false, "#f7f1e3 #33302a #a6501e #e3d2a6",
    "#33302a #a8322a #4a6a1f #7d5a0c #2f5f94 #83407c #21695f #6f685b",
    "#5b5548 #88221c #385214 #614506 #204877 #682e62 #155047 #464136"),
  scheme("overcast", "Overcast", false, "#e4e8ec #222a32 #2b5fa8 #b7c9dd",
    "#222a32 #a6262e #20653c #6f4f00 #22569c #76328f #125f6d #5a6570",
    "#46515b #861820 #144e2c #573d00 #174279 #5c2371 #0b4a55 #333d47"),
];
/** The user's own beside those that come with the program. */
let own: Scheme[] = [];
const byUser = ({ id, name, dark, background, foreground, cursor, selection, colours }: OwnScheme) =>
  scheme(id, name, dark, [background, foreground, cursor, selection].join(" "), colours.slice(0, 8).join(" "), colours.slice(8).join(" "));
export const setOwn = (l: OwnScheme[]) => { own = l.map(byUser); };
export const allSchemes = () => [...SCHEMES, ...own];
export const schemeName = (s: Scheme) => (s.id.startsWith("own-") ? s.name : t(s.name));
/** A copy to start from. */
export function copyOf({ dark, theme: x }: Scheme, id: string, name: string): OwnScheme {
  const c = x as unknown as Record<string, string>, big = (n: string) => `bright${n[0].toUpperCase()}${n.slice(1)}`;
  return { id, name, dark, background: x.background, foreground: x.foreground, cursor: c.cursor, selection: c.selectionBackground, colours: [...NAMES.map((n) => c[n]), ...NAMES.map((n) => c[big(n)])] };
}
const light = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)).reduce((s, c, i) => s + c * [0.2126, 0.7152, 0.0722][i], 0);
/** From 1, which cannot be seen, to 21. */
export const contrast = (a: string, b: string) => { const [x, y] = [light(a), light(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };

/** The session's own, the one chosen in the settings, or the standard when it is not known any more. */
export function themeOf(p: { darkScheme: string; lightScheme: string }, dark: boolean, wanted = "") {
  const known = allSchemes(), mine = wanted && known.find((s) => s.id === wanted);
  if (mine) return mine.theme;
  const all = known.filter((s) => s.dark === dark);
  return (all.find((s) => s.id === (dark ? p.darkScheme : p.lightScheme)) ?? all[0]).theme;
}
