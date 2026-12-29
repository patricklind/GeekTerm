import { describe, expect, test } from "vitest";
import { diagnose, MAX_DIAGNOSTIC_CHARS } from "./diagnostics";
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
    expect(diagnose("   ")[0]).toMatchObject({ severity: "info", title: "No terminal output to analyze" });
  });

  test("rejects oversized pasted output before parsing", () => {
    expect(diagnose("x".repeat(MAX_DIAGNOSTIC_CHARS + 1))[0]).toMatchObject({ severity: "warning", title: "Terminal output is too large to analyze" });
  });
});
