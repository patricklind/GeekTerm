import { expect, test } from "vitest";
import { setLanguage } from "./i18n";
import { answered, lacksSize, pingWords, portWords, typedHost, typedName, typedOwner, withPort } from "./networds";
import { lacksTerminal } from "./shortcuts";

globalThis.document ??= { documentElement: {} } as Document;
setLanguage("en");

test("a host is found in what was pasted", () => {
  for (const [text, host, port] of [
    ["https://example.com/page?x=1#y", "example.com", ""], ["example.com/", "example.com", ""], ["10.0.0.1:443", "10.0.0.1", "443"],
    ["ssh://me:secret@sw1.lan:2222", "sw1.lan", "2222"], ["admin@sw1", "sw1", ""], ["[2001:db8::1]:22", "2001:db8::1", "22"], ["[::1]", "::1", ""],
    ["2001:db8::1", "2001:db8::1", ""], ["fe80::1%en0", "fe80::1%en0", ""], ["  sw1 ", "sw1", ""], ["https://[2001:db8::1]/a:b@c", "2001:db8::1", ""], ["rødgrød.dk", "rødgrød.dk", ""], ["", "", ""],
  ]) expect(typedHost(text), text).toEqual({ host, port });
});

test("the owner of a web address is asked for by its name, and the rest is left as it is", () => {
  for (const [text, want] of [
    ["https://example.com/a", "example.com"], ["example.com/", "example.com"], ["example.com:443", "example.com"], ["8.8.8.8:53", "8.8.8.8"],
    ["192.0.2.0/24", "192.0.2.0/24"], ["2001:db8::/32", "2001:db8::/32"], ["10.0.0.0 255.0.0.0", "10.0.0.0 255.0.0.0"], ["AS64500", "AS64500"], ["1.10", "1.10"],
    ["0011.2233.aabb", "0011.2233.aabb"], ["00:00:5e:00:53:01", "00:00:5e:00:53:01"],
  ]) expect(typedOwner(text), text).toBe(want);
});

test("a pasted port is checked with the others, once", () => {
  expect(withPort("22, 443", "8443")).toBe("22, 443, 8443");
  expect(withPort("22, 443", "443")).toBe("22, 443");
  expect(withPort("", "80")).toBe("80");
  expect(withPort("22", "")).toBe("22");
});

test("an address without a size is noticed", () => {
  expect([" 10.0.0.1 ", "10.0.0.1/24", "10.0.0.1 255.0.0.0", "2001:db8::1", "10.0.0"].map(lacksSize)).toEqual([true, false, false, false, false]);
});

test("a ping is told in words", () => {
  const yes = "64 bytes from 10.0.0.1: icmp_seq=0 ttl=64 time=0.1 ms", no = "Request timeout for icmp_seq 1", ran = { host: "sw1", count: 2, early: false };
  expect(["8 bytes from 10.0.0.1: icmp_seq=0 ttl=64", "Svar fra 10.0.0.1: byte=32 tid<1ms TTL=128", "8 bytes from ::1, icmp_seq=0 hlim=64", no, "From 10.0.0.9 icmp_seq=1 Destination Host Unreachable", "PING 10.0.0.1 (10.0.0.1): 56 data bytes"].map(answered)).toEqual([true, true, true, false, false, false]);
  expect(pingWords([yes, yes], ran)[0]).toContain("works");
  expect(pingWords([yes, no], ran)[0]).toContain("only 1 of 2");
  expect(pingWords([yes, no], { ...ran, count: 0 })[0]).toContain("works"); // stopped, so nobody knows how many were sent
  expect(pingWords([no, no], ran)[0]).toContain("No answer");
  expect(pingWords([no], { ...ran, count: 0, early: true })).toEqual([]);
  expect(pingWords([], ran)).toEqual([]);
});

test("only the kinds of port that came are explained", () => {
  expect(portWords(["silent", "open", "open"]).map((x) => x.split(":")[0])).toEqual(["Open port", "No answer"]);
  expect(portWords([])).toEqual([]);
});

test("what needs a terminal says so, unless it does something without one", () => {
  expect(["find", "clear", "reconnect", "disconnect", "break", "log", "edit-session", "pane-left", "next-tab"].filter((a) => !lacksTerminal(a, false))).toEqual([]);
  expect(["close", "copy", "files", "modem", "split-right", "undo-move", "settings"].filter((a) => lacksTerminal(a, false))).toEqual([]);
  expect(lacksTerminal("find", true)).toBe(false);
});

test("a name for DNS keeps a slash that belongs to it", () => {
  expect(typedName(" 0/25.2.0.192.in-addr.arpa ")).toBe("0/25.2.0.192.in-addr.arpa");
  expect(typedName("https://sw1.example/login")).toBe("sw1.example");
  expect(typedName("sw1.example/login")).toBe("sw1.example");
});
