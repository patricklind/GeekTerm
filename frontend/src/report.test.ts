import { expect, test, vi } from "vitest";
vi.mock("./ui", () => ({ CopyButton: "copy", Modal: "modal", Row: "row" }));
vi.mock("./api", () => ({ api: {}, message: String }));

test("a copied report holds what was written and what the window says goes with it", async () => {
  const { reportText } = await import("./report");
  expect(reportText(" It stops ", "I pressed x\n", { version: "1.2.3", system: "macOS (arm64)" })).toBe("It stops\n\nI pressed x\n\nGeekTerm 1.2.3, macOS (arm64)");
});
