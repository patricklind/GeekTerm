import { describe, expect, it } from "vitest";
import faults from "./network_faults.json";
import { rankFaults } from "./playbook";

describe("bundled offline NOC catalogue", () => {
  it("loads all 500 unique scenarios with required evidence and valid source URLs", () => {
    expect(faults).toHaveLength(500);
    expect(new Set(faults.map((fault) => fault.id)).size).toBe(500);
    for (const fault of faults) {
      for (const key of ["category", "title", "symptoms", "checks", "causes", "remediation", "validation", "severity"] as const) {
        expect(fault[key].trim(), `${fault.id}.${key}`).not.toBe("");
      }
      expect(fault.severity).toMatch(/^P[1-3](?:\b|\s|$)/);
      for (const source of fault.sources.split(";").map((value) => value.trim()).filter(Boolean)) {
        expect(new URL(source).protocol).toMatch(/^https?:$/);
      }
    }
  });

  it("ranks symptom matches ahead of context-only matches and explains the text evidence", async () => {
    const matches = await rankFaults("BGP neighbor down", "Cisco IOS XE", 10);
    expect(matches.length).toBeGreaterThan(0);
    expect(matches[0].reasons.length).toBeGreaterThan(0);
    expect(matches[0].guide.title.toLowerCase()).toContain("bgp");
  });

  it("returns no forced match for empty or unrelated input and bounds results", async () => {
    expect(await rankFaults("   ")).toEqual([]);
    expect(await rankFaults("violet banana observatory", "", 5)).toEqual([]);
    expect(await rankFaults("", "Fortinet", 5)).toEqual([]);
    expect(await rankFaults("network", "", 3)).toHaveLength(3);
  });

  it("treats platform context as a search hint without claiming platform validation", async () => {
    const matches = await rankFaults("packet loss", "Fortinet FortiGate", 20);
    expect(matches.some((item) => item.reasons.some((reason) => reason.kind === "platform"))).toBe(true);
    expect(matches.every((item) => item.guide.vendors !== undefined)).toBe(true);
  });
});
