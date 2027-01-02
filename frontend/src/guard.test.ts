import { expect, test } from "vitest";
import { atHome, meet, sameDevice, type Names } from "./guard";

const at = (x: Partial<Names>) => meet({ title: "cr1", known: [], home: "", now: "cr1", ...x });

test.each([
  ["cr1", "CR1"], ["cr1", "cr1.example.net"], ["cr1.example.net", "cr1"], ["core_sw_1", "core-sw-1"], ["Core Aarhus 1", "core-aarhus-1"], ["mx1", "mx1-re0"], ["mx1-re1", "mx1-re0"], ["sw1", "sw1-sp"], ["sw1", "sw1-sdby"],
])("%s and %s are the same device", (a, b) => expect(sameDevice(a, b)).toBe(true));
test.each([["cr1", "cr2"], ["cr1", "cr10"], ["sw.aarhus.1", "sw.aarhus.2"], ["dc1-oob", "dc1-mgmt"], ["dc1-oob", "dc1"], ["", "cr1"], ["", ""]])("%s and %s are not", (a, b) => expect(sameDevice(a, b)).toBe(false));

test("nothing is said before there is a name, or when it is right", () => {
  expect(at({ now: "" })).toBe("");
  expect(at({})).toBe("same");
  for (const title of ["cr1-console", "cr1 mgmt", "cr1 (copy)", "Aarhus / cr1", "admin@cr1", "cr1: core", "CR1.example.net"]) expect(at({ title })).toBe("same");
});
test("a session that does not say what its equipment is called is told once", () => {
  for (const title of ["10.0.0.1", "2001:db8::1", "Core in Aarhus", "Firewall"]) {
    expect(at({ title })).toBe("first");
    expect(at({ title, known: ["cr1"] })).toBe("same");
    expect(at({ title, known: ["cr1"], now: "cr2" })).toBe("other");
  }
});
test("another name than that of the session is another device, until it is known", () => {
  expect(at({ now: "cr2" })).toBe("other");
  expect(at({ title: "fw-aarhus", now: "fw-odense" })).toBe("other");
  expect(at({ title: "dc1-oob", now: "dc1-mgmt" })).toBe("other");
  expect(at({ title: "Core Aarhus 1", now: "Core-Aarhus-2" })).toBe("other");
  for (const title of ["R1 (Aarhus)", "R1 - Floor 2"]) expect(at({ title, now: "R2.example.net" })).toBe("other");
  for (const title of ["cr1 (Aarhus)", "CR1 - Floor 2", "Aarhus cr1"]) expect(at({ title, now: "cr2" })).toBe("other");
  expect(at({ now: "cr2", known: ["cr2"] })).toBe("same");
  expect(at({ now: "cr1", known: ["cr2"] })).toBe("same");
});
test("going on to another device is told, and coming back is fine", () => {
  expect(at({ home: "cr1", now: "cr2" })).toBe("moved");
  expect(at({ home: "cr1", now: "cr1" })).toBe("same");
  expect(at({ title: "Core", home: "cr1", now: "cr2" })).toBe("moved");
  expect(at({ title: "Core", home: "cr1", now: "cr1-re1" })).toBe("same");
});

test("is careful with a name from a prompt such as [sw1-Vlanif10]", () => {
  const raw = (title: string, now: string, raw: string, x: Partial<Names> = {}) => at({ title, now, raw, ...x });
  expect(raw("sw1", "sw1", "sw1")).toBe("");
  expect(raw("sw-vlan10", "sw", "sw-vlan10")).toBe("");
  expect(raw("sw1", "sw1-odd", "sw1-odd")).toBe("");
  expect(raw("10.0.0.1", "sw1", "sw1")).toBe("");
  expect(raw("10.0.0.1", "sw1", "sw1-Vlanif10", { known: ["sw1"] })).toBe("");
  expect(raw("sw1", "sw2", "sw2-Vlanif10")).toBe("other");
  expect(raw("sw1", "sw2", "sw2", { home: "sw1" })).toBe("moved");
});

test("a warning that was put away comes again the next time", () => {
  const hushed = { now: "cr2", home: "cr1", hushed: "cr2" };
  expect(atHome("moved", hushed)).toBeUndefined();
  expect(atHome("same", { ...hushed, now: "cr1" })).toEqual({ home: "cr1", hushed: "" });
  expect(atHome("same", { now: "cr1", home: "cr1", hushed: "" })).toBeUndefined();
  expect(atHome("first", { now: "cr1", home: "", hushed: "" })).toEqual({ home: "cr1", hushed: "" });
});
