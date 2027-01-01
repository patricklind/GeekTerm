import { describe, expect, test } from "vitest";
import { diagnose, groupFindings, MAX_DIAGNOSTIC_CHARS } from "./diagnostics";
import { rankFaults } from "./playbook";

describe("offline terminal diagnostics", () => {
  test("reports an error-disabled interface and ranks local catalogue scenarios", async () => {
    const findings = diagnose("Gi1/0/1 is err-disabled, line protocol is down");
    expect(findings).toHaveLength(1);
    expect(findings[0]).toMatchObject({ severity: "alarm", title: "Interface is error-disabled" });
    expect((await rankFaults(`${findings[0].title} ${findings[0].evidence}`, "", 5)).length).toBeGreaterThan(0);
  });

  test("recognizes Junos physical link state and administrative disablement", () => {
    expect(diagnose("Physical interface: ge-0/0/0, Enabled, Physical link is Down")[0]).toMatchObject({ severity: "warning", title: "Interface is down" });
    expect(diagnose("Physical interface: ge-0/0/1, Disabled, Physical link is Down")[0]).toMatchObject({ severity: "info", title: "Interface is administratively down" });
  });

  test("recognizes Linux ip-link down state and nonzero RX drops", () => {
    expect(diagnose("2: enp0s31f6: <BROADCAST,MULTICAST> mtu 1500 state DOWN mode DEFAULT")[0].title).toBe("Interface is down");
    expect(diagnose("RX errors: 0 dropped: 4")[0].title).toBe("Interface has errors or dropped traffic");
  });

  test("reports positive counters without treating zero as a fault", () => {
    const positive = diagnose("0 CRC, 3 input errors, 0 output errors");
    expect(positive).toHaveLength(1);
    expect(positive[0].title).toBe("Interface has errors or dropped traffic");
    expect(diagnose("0 CRC, 0 input errors, 0 output errors")[0].title).toBe("No supported fault was found in the captured output");
    expect(diagnose("RX errors: 0, dropped: 0, overruns: 0")[0].title).toBe("No supported fault was found in the captured output");
  });

  test("compares optical receive power with the threshold in the same interface block", () => {
    const findings = diagnose([
      "Te0/0/1 is up, line protocol is up",
      "Rx optical power: -16.0 dBm",
      "Rx optical power low warning threshold: -15.0 dBm",
      "Rx optical power low alarm threshold: -18.0 dBm",
    ].join("\n"));
    expect(findings).toHaveLength(1);
    expect(findings[0]).toMatchObject({ severity: "warning", title: "Received optical power is below the low warning threshold" });
    expect(findings[0].evidence).toContain("-16.0 dBm");
    expect(findings[0].evidence).toContain("-15.0 dBm");
  });

  test("does not apply a threshold from another interface", () => {
    const findings = diagnose([
      "Te0/0/1 is up, line protocol is up",
      "Rx optical power: -17 dBm",
      "Te0/0/2 is up, line protocol is up",
      "Rx optical power low warning threshold: -15 dBm",
    ].join("\n"));
    expect(findings).toHaveLength(1);
    expect(findings[0].title).toBe("Optical Rx power found without a device threshold");
  });

  test("strips ANSI sequences and gives safe empty-output guidance", () => {
    expect(diagnose("\u001b[31mGi1/0/1 is down, line protocol is down\u001b[0m")[0].title).toBe("Interface is down");
    expect(diagnose("\u001b]0;window title\u0007Gi1/0/2 is down, line protocol is down")[0].title).toBe("Interface is down");
    // One without an end hides no other line, and many take no time.
    const down = "Gi1/0/2 is down, line protocol is down";
    expect(diagnose(`\u001b]0;title\n${down}\n\u001b\\`)[0].title).toBe("Interface is down");
    expect(diagnose(`\u001b]0;a\u0007${down}\n\u001b]0;b\u001b\\`)[0].title).toBe("Interface is down");
    const from = performance.now();
    expect(diagnose(`${"\u001b]".repeat(100_000)}\n${down}`)[0].title).toBe("Interface is down");
    diagnose("1,".repeat(125_000));
    diagnose(`rx power: -3 dBm\nrx power low alarm${" ".repeat(250_000)}x`);
    diagnose("1 CRC ".repeat(43_000));
    diagnose("frame:1 ".repeat(32_000));
    expect(performance.now() - from).toBeLessThan(2000);
    expect(diagnose("   ")[0]).toMatchObject({ severity: "info", title: "No terminal output to analyze" });
  });

  test("rejects oversized pasted output before parsing", () => {
    expect(diagnose("x".repeat(MAX_DIAGNOSTIC_CHARS + 1))[0]).toMatchObject({ severity: "warning", title: "Terminal output is too large to analyze" });
  });

  test("long rows of the same take no longer than their length", () => {
    // The time grew with the square of the length: 2 to 6 seconds for each of these.
    const n = 65536, rows = (s: string) => s.repeat(n / s.length);
    for (const [name, text] of [
      ["header", `RX: bytes packets errors${rows(" ")}1`],
      ["counter", rows("1,")],
      ["ansi", rows("\u001b]")],
      ["threshold", `rx power: -5 dBm\nrx power low alarm${rows(" ")}x`],
    ]) {
      const from = performance.now();
      diagnose(text);
      expect(performance.now() - from, name).toBeLessThan(1000);
    }
    // Just below the limit for a line, where the patterns themselves have to be quick.
    const from = performance.now();
    diagnose("rx power: -5 dBm\n" + [`RX: bytes packets errors${" ".repeat(4000)}1`, "1,".repeat(2000), `rx power low alarm${" ".repeat(4000)}x`].join("\n").concat("\n").repeat(21));
    expect(performance.now() - from).toBeLessThan(1000);
  });

  test("rows of digits and letters do not hold up the window", () => {
    // Each line took the square of its length: most of a second for these.
    for (const unit of ["1", "a1", "1."]) {
      const text = `${unit.repeat(4095).slice(0, 4095)}\n`.repeat(63), from = performance.now();
      diagnose(text);
      expect(performance.now() - from, unit).toBeLessThan(250);
    }
    // The name was looked for once for each counter in a line: some seconds.
    const name = `${"1".repeat(1000)}2${"1".repeat(1000)}`, line = (i: number) => `${"1".repeat(3000)}${i} ${"1 CRC ".repeat(200)}`.slice(0, 4095);
    const text = [`${name} is up`, ...Array.from({ length: 61 }, (_, i) => line(i))].join("\n"), from = performance.now();
    expect(diagnose(text)).toHaveLength(61);
    expect(performance.now() - from).toBeLessThan(1000);
  });

  test("a name of an interface has a digit, or is one of those without", () => {
    const of = (name: string) => diagnose(`${name} is up\n7 input errors`)[0].evidence;
    for (const name of ["Gi1/0/1", "1", "lo", "LO", "mgmt", "mgmt_x", "ge-0/0/1.0"]) expect(of(name), name).toBe(`${name}: 7 input errors`);
    for (const name of ["this", "lox", "xlo", "amgmt"]) expect(of(name), name).toBe("7 input errors");
  });

  test("says so when a long line was left out", () => {
    const left = "Lines of more than 4096 characters were left out", long = "Gi1/0/9 is down, line protocol is down ".padEnd(4097, "x");
    expect(diagnose(`${long}\nGi1/0/1 is down, line protocol is down`).map((f) => f.title)).toEqual(["Interface is down", left]);
    expect(diagnose(long).map((f) => f.title)).toEqual([NOTHING, left]);
    expect(diagnose(long.slice(0, 4096)).map((f) => f.title)).toEqual(["Interface is down"]);
  });

  test("reads the numbers before the name of a counter", () => {
    const counted = "Interface has errors or dropped traffic";
    for (const text of ["1,234 CRC", "0 CRC, 3 input errors", "in,5 CRC", "(7 drops)", "x5,3 overruns"]) expect(diagnose(text)[0].title, text).toBe(counted);
    for (const text of ["0,000 CRC", "x5 CRC", ", CRC"]) expect(diagnose(text)[0].title, text).toBe(NOTHING);
  });

  const NOTHING = "No supported fault was found in the captured output";
  test("finds a port with a description in the table of ports", () => {
    const table = (state: string, name = "Uplink to core") => `Port      Name               Status       Vlan       Duplex  Speed Type\nGi1/0/5   ${name.padEnd(18)} ${state.padEnd(12)} 10           auto   auto 10/100/1000BaseTX`;
    expect(diagnose(table("err-disabled"))).toMatchObject([{ severity: "alarm", title: "Interface is error-disabled" }]);
    expect(diagnose(table("notconnect"))).toMatchObject([{ severity: "warning", title: "Interface is down" }]);
    expect(diagnose(table("connected"))[0].title).toBe(NOTHING);
    expect(diagnose(table("connected", "was err-disabled 1"))[0].title).toBe(NOTHING);
    expect(diagnose("The port was err-disabled 10 full days ago")[0].title).toBe(NOTHING);
  });

  test("finds what a log says as the equipment writes it", () => {
    const down = "The log says that an interface went down";
    for (const [line, title] of [
      ["*Mar  1 00:04:11.123: %LINK-3-UPDOWN: Interface GigabitEthernet1/0/1, changed state to down", down],
      ["Dec 31 12:00:00: %LINEPROTO-5-UPDOWN: Line protocol on Interface Gi1/0/1, changed state to down", down],
      ["RP/0/RSP0/CPU0:Dec 31 12:00:00.123 : ifmgr[234]: %PKT_INFRA-LINK-3-UPDOWN : Interface GigabitEthernet0/0/0/1, changed state to Down", down],
      ["2026 Dec 31 12:00:00 n9k %ETHPORT-5-IF_DOWN_LINK_FAILURE: Interface Ethernet1/1 is down (Link failure)", down],
      ["Dec 31 2026 12:00:00 HUAWEI %%01IFNET/4/IF_STATE(l)[3]:Interface GigabitEthernet0/0/1 has turned into DOWN state.", down],
      ["Dec 31 12:00:00  mx1 mib2d[1234]: SNMP_TRAP_LINK_DOWN: ifIndex 520, ifAdminStatus up(1), ifOperStatus down(2), ifName ge-0/0/1", down],
      ["Dec 31 12:00:00: %PM-4-ERR_DISABLE: bpduguard error detected on Gi1/0/5, putting Gi1/0/5 in err-disable state", "The log says that an interface was error-disabled"],
    ]) expect(diagnose(line).map((f) => f.title), line).toEqual([title]);
    for (const line of [
      "Dec 31 12:00:00: %LINK-3-UPDOWN: Interface GigabitEthernet1/0/1, changed state to up",
      "Dec 31 12:00:00: %LINEPROTO-5-UPDOWN: Line protocol on Interface Gi1/0/1, changed state to up",
      "Dec 31 12:00:00: %PM-4-ERR_RECOVER: Attempting to recover from bpduguard err-disable state on Gi1/0/5",
    ]) expect(diagnose(line)[0].title, line).toBe(NOTHING);
  });

  test("finds the counters of Linux", () => {
    const counted = "Interface has errors or dropped traffic";
    for (const text of [
      "        RX errors 5  dropped 0  overruns 0  frame 5",
      "        TX errors 0  dropped 0 overruns 0  carrier 7  collisions 0",
      "     rx_crc_errors: 12",
      "     port.rx_dropped: 3",
    ]) expect(diagnose(text).map((f) => f.title), text).toEqual([counted]);
    const link = (errors: number, dropped: number) => `2: eth0: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc mq state UP mode DEFAULT group default qlen 1000
    link/ether 02:00:00:00:00:01 brd ff:ff:ff:ff:ff:ff
    RX: bytes  packets  errors  dropped missed  mcast
    8127381    81273    ${errors}       ${dropped}       0       12
    TX: bytes  packets  errors  dropped carrier collsns
    912837     9128     0       0       0       0`;
    expect(diagnose(link(5, 3))).toMatchObject([{ title: counted, evidence: "eth0: RX errors 5, dropped 3" }]);
    for (const text of [link(0, 0), "RX errors 0  dropped 0  overruns 0  frame 0\nTX errors 0  dropped 0 overruns 0  carrier 0  collisions 0", "rx_crc_errors: 0\nrx_packets: 81273"]) expect(diagnose(text)[0].title, text).toBe(NOTHING);
  });

  test("does not take a threshold that stands before the measurement for the measurement", () => {
    const text = (rx: string) => ["Te0/0/1 is up, line protocol is up", "Rx optical power low alarm threshold: -18.0 dBm", "Rx optical power low warning threshold: -15.0 dBm", `Rx optical power: ${rx} dBm`].join("\n");
    expect(diagnose(text("-5.0"))[0].title).toBe(NOTHING);
    expect(diagnose(text("-16.0"))).toMatchObject([{ severity: "warning", evidence: "Te0/0/1: Rx optical power: -16.0 dBm; low warning threshold -15.0 dBm" }]);
    expect(diagnose(text("-20.0"))).toMatchObject([{ severity: "alarm" }]);
  });

  test("knows common messages in the log of Cisco equipment", () => {
    const title = (l: string) => diagnose(l)[0].title;
    expect(title("*Mar  1 00:10:11.123: %CDP-4-NATIVE_VLAN_MISMATCH: Native VLAN mismatch discovered on Gi1/0/1 (10), with sw2 Gi1/0/1 (20).")).toBe("The two ends of a link have different native VLANs");
    expect(title("%CDP-4-DUPLEX_MISMATCH: duplex mismatch discovered on Fa0/1 (not half duplex)")).toBe("The two ends of a link have different duplex");
    expect(title("%SW_MATM-4-MACFLAP_NOTIF: Host 0011.2233.4455 in vlan 1 is flapping between port Gi1/0/1 and port Gi1/0/2")).toBe("A MAC address moves between ports");
    expect(title("%OSPF-5-ADJCHG: Process 1, Nbr 10.0.0.2 on Vlan10 from FULL to DOWN, Neighbor Down: Dead timer expired")).toBe("The log says that a routing neighbour went down");
    expect(title("%BGP-5-ADJCHANGE: neighbor 10.0.0.2 Down Interface flap")).toBe("The log says that a routing neighbour went down");
    for (const up of ["%OSPF-5-ADJCHG: Process 1, Nbr 10.0.0.2 on Vlan10 from LOADING to FULL, Loading Done", "%BGP-5-ADJCHANGE: neighbor 10.0.0.2 Up"]) expect(title(up)).toBe("No supported fault was found in the captured output");
  });

  test("puts the same fault on many ports together, the worst first", () => {
    const groups = groupFindings(diagnose("Gi1/0/3 is down, line protocol is down\nGi1/0/4 is down, line protocol is down\nGi1/0/1 is err-disabled, line protocol is down"));
    expect(groups.map((g) => [g.severity, g.evidence.length])).toEqual([["alarm", 1], ["warning", 2]]);
  });

  test("tells which interface the counters are of", () => {
    const text = "sw1#show interfaces\nGi1/0/1 is up, line protocol is up\n  7 input errors, 7 CRC\nGi1/0/2 is up, line protocol is up\n  7 input errors, 7 CRC\nsw1#show x\n  9 input errors";
    expect(diagnose(text).map((f) => f.evidence)).toEqual(["Gi1/0/1: 7 input errors, 7 CRC", "Gi1/0/2: 7 input errors, 7 CRC", "9 input errors"]);
  });
});

test("a counter is never put on the port before", () => {
  const of = (text: string) => diagnose(text).filter((x) => /errors/.test(x.title)).map((x) => x.evidence);
  expect(of("Vlan10 is up, line protocol is up, autostate enabled\nEthernet1/1 is up\n7 input errors")).toEqual(["Ethernet1/1: 7 input errors"]);
  expect(of("Gi1/0/1 is up, line protocol is up\nGi1/0/2 is reset, line protocol is down\n9 input errors")).toEqual(["Gi1/0/2: 9 input errors"]);
});
