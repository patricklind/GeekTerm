import { expect, test } from "vitest";
import { plain } from "./update";

test("the notes of a version are shown without the marks of Markdown", () => {
  expect(plain("### New features\n- **MTR** and **iperf3**, with `-s`\n  * more\n\n### Fixes\n- 2 * 3 * 4, #1 and a_b"))
    .toBe("New features\n• MTR and iperf3, with -s\n  • more\n\nFixes\n• 2 * 3 * 4, #1 and a_b");
  expect(plain("**not closed\n<b>x</b>")).toBe("**not closed\n<b>x</b>");
});
