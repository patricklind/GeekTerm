import { expect, test } from "vitest";
import { refusedLine } from "./send";
import { commandsOf, EMPTY, isRiskyScript, nameFor, read, unfinished, write, type Plan, type Step } from "./steps";

const files = import.meta.glob(["../../internal/script/testdata/steps.star", "../../internal/terminal/record.go"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const every: Plan = { save: true, steps: [
  { kind: "commands", text: "enable" }, { kind: "password" },
  { kind: "commands", text: "show version\nconfigure terminal\ninterface Gi1/0/1\n description \"Uplink\" \\ æ\nend\ncopy run tftp:" },
  { kind: "answer", text: "10.0.0.9" }, { kind: "answer", text: "" }, { kind: "pause", seconds: 0 }, { kind: "commands", text: "reload" }, { kind: "wait", text: "[confirm]", seconds: 5 }, { kind: "key", text: "n" }, { kind: "commands", text: "show clock" }] };

test("steps give the code that the core is tested with, and come back from it", () => {
  // internal/script/steps_test.go runs the same file.
  expect(write(every)).toBe(files["../../internal/script/testdata/steps.star"]);
  expect(read(write(every))).toEqual(every);
  expect(read(write({ ...every, save: false }))).toEqual({ ...every, save: false });
});

test("a refusal is known by the same words as in a recording", () => {
  const doer = /const doer = `([^`]*)`/.exec(files["../../internal/terminal/record.go"])![1];
  const taped = `${doer}print(run("show clock"))\ndo("conf t")\ndo("end")\nsend("enable\\n")\nsend_password()\nwait("sw1#")\nsend("reload\\n")\nif wait("[confirm]") == None:\n    fail("no question: [confirm]")\nsend("y")\n`;
  expect(read(taped)).toEqual({ save: false, steps: [{ kind: "commands", text: "show clock\nconf t\nend\nenable" }, { kind: "password" }, { kind: "commands", text: "reload" }, { kind: "wait", text: "[confirm]", seconds: 30 }, { kind: "key", text: "y" }] });
  const pattern = /find\("(.*?)", answer\)/.exec(doer)![1];
  expect(write(EMPTY)).toContain(pattern);
});

test("the old example is shown as steps", () => {
  expect(read('out = run("show version")\nprint(out)\nsave(session.name + "_" + now() + ".txt", out)\n')).toEqual({ save: true, steps: [{ kind: "commands", text: "show version" }] });
});

test("code that does more stays code", () => {
  // What the steps would do in another way, or hide.
  for (const s of ['run("terminal length 0")\n', 'send("enable\\n")\nsend_password()\nwait("done")\nrun("show clock")\n', 'sleep(7200)\n', 'sleep(1)\nsend("\\u0003")\n', 'run("show clock\\u0015reload")\n', 'run("show clock\\u202ex")\n', 'run("show clock")\nsend_password()\n', 'send("a\\n")\nsend("b\\n")\n'])
    expect(read(s), s).toBeNull();
  for (const s of ["", "\n", "# only a remark\n", 'run("a")\n# remember this\n', "for i in range(3):\n    run(\"a\")\n", 'x = run("a")\nprint(y)\n', 'run("a", timeout=5)\n', 'save("x", "y")\n', 'do("a")\n', 'print(run("a")\n', 'send("a\\nb\\n")\n', 'wait("#", timeout=5)\n', 'if wait("a") == None:\n    print("b")\n', write(every) + 'print("more")\n', write(every).replace('answers = []', 'answers = [1]')])
    expect(read(s), s).toBeNull();
});

test("what is written in a command cannot become code", () => {
  for (const text of ['a")\nsend("reload', 'say "x" \\" \\\\', "tab\there", "u\u2028v\x07"]) {
    const lines = write({ steps: [{ kind: "commands", text }], save: false }).split("\n");
    const own = lines.slice(write({ steps: [], save: false }).split("\n").length - 2).filter(Boolean);
    expect(own.length).toBe(commandsOf(text).length);
    for (const l of own) expect(l).toMatch(/^(do|show)\("(?:[^"\\]|\\.)*"\)$/);
  }
});

test("a script gets a name that is free", () => {
  expect(nameFor({ save: true, steps: [{ kind: "commands", text: "\nshow version\nx" }] }, [], "Script")).toBe("show version");
  expect(nameFor({ save: true, steps: [{ kind: "commands", text: "show version" }] }, ["Show version", "show version (2)"], "Script")).toBe("show version (3)");
  expect(nameFor(EMPTY, [], "Script")).toBe("Script");
  expect([...nameFor({ save: true, steps: [{ kind: "commands", text: "x".repeat(99) }] }, [], "")].length).toBeLessThanOrEqual(64);
});

test("a dangerous command is found, however it is written", () => {
  const steps = (...list: Step[]) => isRiskyScript(write({ steps: list, save: true })), commands = (text: string): Step => ({ kind: "commands", text });
  expect(steps(commands("show version"))).toBe(false);
  expect(isRiskyScript(write(EMPTY))).toBe(false);
  for (const text of ["show version\nreload", "\treload", "write\terase"]) expect(steps(commands(text)), text).toBe(true);
  expect(steps(commands("show clock"), { kind: "key", text: "r" }, { kind: "key", text: "e" }, { kind: "key", text: "l" }, { kind: "answer", text: "oad" })).toBe(true);
  for (const code of ['run("\\u0072eload")', 'run("\\x72eload")', 'run("\\162eload")', 'run("show clock\\u0015reload")', "for x in [1]:\n    run('reload')", 'send("write\\terase\\n")']) expect(isRiskyScript(code), code).toBe(true);
});

test("a step that is not filled in is told of", () => {
  expect(unfinished(EMPTY)).toBe(1);
  expect(unfinished(every)).toBe(0);
  expect(unfinished({ save: true, steps: [every.steps[0], { kind: "wait", text: "", seconds: 3 }] })).toBe(2);
});

test("the refused line is found", () => {
  expect(refusedLine("refused at line 2: % Invalid input", ["vlan 40", " vlan 9999"])).toBe("vlan 9999");
  expect(refusedLine("x\nrefused at line 1: y", ["a"])).toBe("a");
  expect(refusedLine("refused at line 9: y", ["a"])).toBe("");
  expect(refusedLine("the prompt did not come back", ["a"])).toBe("");
});
