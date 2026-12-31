// Scripts without code. What a script does is shown as steps to fill in, and
// kept as the code that they make. That code, a recording, and a plain list of
// run(), print() and save() can be read back as steps. Any other code stays code.
import { cleanPaste, isRisky, showHidden } from "./logic";

export type Step =
  | { kind: "commands"; text: string }
  | { kind: "wait"; text: string; seconds: number }
  | { kind: "pause"; seconds: number }
  | { kind: "answer"; text: string }
  | { kind: "key"; text: string }
  | { kind: "password" };
export interface Plan { steps: Step[]; save: boolean }

export const MAX_SECONDS = 3600;
export const fresh = (kind: Step["kind"]): Step => kind === "wait" ? { kind, text: "", seconds: 30 } : kind === "pause" ? { kind, seconds: 5 } : kind === "password" ? { kind } : { kind, text: "" };
export const EMPTY: Plan = { steps: [{ kind: "commands", text: "" }], save: true };

/** Commands that only show something. If one is refused, the rest can go on. */
const SHOWS = /^(show|display|get|sh) /;
// The same words for a refusal as a recording has; steps.test.ts compares them.
export const REFUSED = String.raw`(?i)^\\s*(%+ ?(invalid|incomplete|ambiguous|unrecognized|unknown|bad|error|command)|error:|minor:|invalid|syntax error|bad command|unknown command|command fail|command parse error|.{0,20}unrecognized command)`;
const DOER = `def do(command):
    answer = run(command)
    if find("${REFUSED}", answer):
        fail("refused: " + command)
    return answer

`;
// Saved scripts begin with this. Once it is released it is not changed: a newer
// one must be read beside it, or what people have made turns into code.
const PRELUDE = `# Made from steps. It is shown as steps again as long as only they are changed.
answers = []

def show(command):
    answer = run(command)
    print("> " + command + "\\n" + answer)
    answers.append("> " + command + "\\n" + answer + "\\n")
    return answer

def do(command):
    if find("${REFUSED}", show(command)):
        fail("refused: " + command)

def ask(command):
    print("> " + command)
    answers.append("> " + command + "\\n")
    send(command + "\\n")

def said(text):
    text = text.strip()
    print(text)
    answers.append(text + "\\n")

def expect(text, seconds):
    got = wait(text, timeout=seconds)
    if got == None:
        fail("did not come: " + text)
    said(got)

def question():
    got = wait(r"\\n[^\\n]*[?:)\\]] ?$", timeout=30, regex=True)
    if got == None:
        fail("the equipment asked no question")
    said(got)

def ready():
    got = wait(r"\\n[^\\n]*[#>$] ?$", timeout=60, regex=True)
    if got != None:
        said(got)

`;
const SAVE = 'save(session.name + "_" + now() + ".txt", "\\n".join(answers))';

export const commandsOf = (text: string) => cleanPaste(text).split(/\r\n?|\n/).map((l) => l.trimEnd()).filter((l) => l.trim());
// Without the signs that no key writes, what is left is quoted alike in both languages.
const q = (s: string) => JSON.stringify(cleanPaste(s).replace(/[\u2028\u2029]/g, " "));
const secs = (n: number) => Math.min(MAX_SECONDS, Math.max(0, Number.isFinite(n) ? n : 0));

const blank = (s: Step) => (s.kind === "commands" ? !commandsOf(s.text).length : (s.kind === "wait" || s.kind === "key") && s.text === "");
/** The number of the first step that is not filled in, or 0. */
export const unfinished = ({ steps }: Plan) => steps.findIndex(blank) + 1;

export function write({ steps, save }: Plan): string {
  const all = steps.filter((s) => !blank(s));
  const lines = all.flatMap((s, i) => {
    const before = all[i - 1]?.kind, after = all[i + 1]?.kind;
    // An answer waits for its question, unless a step before it has done that.
    const asked = before === "commands" || before === "answer" || before === "key" || before === "password" ? ["question()"] : [];
    switch (s.kind) {
      case "commands": {
        // The prompt does not come back after one that asks something.
        const list = commandsOf(s.text), asks = after === "wait" || after === "answer" || after === "key" || after === "password";
        return [...(before === "answer" || before === "key" || before === "password" ? ["ready()"] : []), ...list.map((c, n) => `${asks && n === list.length - 1 ? "ask" : SHOWS.test(c.trimStart()) ? "show" : "do"}(${q(c)})`)];
      }
      case "wait": return [`expect(${q(s.text)}, ${secs(s.seconds)})`];
      case "pause": return [`sleep(${secs(s.seconds)})`];
      case "answer": return [...asked, `send(${q(s.text + "\n")})`];
      case "key": return [...asked, `send(${q(s.text)})`];
      case "password": return ["send_password()"];
    }
  });
  return `${PRELUDE}${lines.join("\n")}\n${save ? SAVE + "\n" : ""}`;
}

const TEXT = String.raw`("(?:[^"\\]|\\.)*")`;
const whole = (s: string) => new RegExp(`^${s}$`);
const OWN = whole(String.raw`(?:show|do|ask)\(${TEXT}\)`), TAPED = whole(String.raw`do\(${TEXT}\)`), RUN = whole(String.raw`run\(${TEXT}\)|print\(run\(${TEXT}\)\)|([a-z_]\w*) = run\(${TEXT}\)`);
const EXPECT = whole(String.raw`expect\(${TEXT}, (\d+(?:\.\d+)?)\)`), ASKED = whole(String.raw`if wait\(${TEXT}\) == None:`), WAIT = whole(String.raw`wait\(${TEXT}\)`);
const SLEEP = whole(String.raw`sleep\((\d+(?:\.\d+)?)\)`), SEND = whole(String.raw`send\(${TEXT}\)`), PRINT = whole(String.raw`print\(([a-z_]\w*)\)`), SAVED = whole(String.raw`save\(session\.name \+ "_" \+ now\(\) \+ "\.txt", ([a-z_]\w*)\)`);
const unquote = (s: string): string | null => { try { return JSON.parse(s) as string; } catch { return null; } };
const sameAs = (a: Plan, b: Plan) => JSON.stringify(a) === JSON.stringify(b);

/** Whether the code is what steps make, and not something older or written by hand. */
export const isOwn = (source: string) => source.startsWith(PRELUDE);

/** The steps of a script, or null when it can only be shown as code. What the
 *  steps cannot say in the same way, such as a wait that goes on when nothing
 *  comes, or a change that may be refused, is not shown as if they could. */
export function read(source: string): Plan | null {
  const plan = isOwn(source) ? readOwn(source) : readOther(source);
  if (!plan?.steps.length) return null;
  // Signs that cannot be seen are only seen in the code.
  if (plan.steps.some((s) => "text" in s && showHidden(cleanPaste(s.text)) !== s.text)) return null;
  return plan;
}

const addCommand = (steps: Step[], c: string) => { const last = steps.at(-1); if (last?.kind === "commands") last.text += `\n${c}`; else steps.push({ kind: "commands", text: c }); };

function readOwn(source: string): Plan | null {
  const steps: Step[] = [];
  let save = false;
  for (const l of source.slice(PRELUDE.length).split("\n")) {
    let m: RegExpExecArray | null;
    if (!l || l === "question()" || l === "ready()") continue;
    if (l === SAVE) save = true;
    else if (l === "send_password()") steps.push({ kind: "password" });
    else if ((m = SLEEP.exec(l))) steps.push({ kind: "pause", seconds: Number(m[1]) });
    else if ((m = OWN.exec(l))) addCommand(steps, unquote(m[1]) ?? "");
    else if ((m = EXPECT.exec(l))) steps.push({ kind: "wait", text: unquote(m[1]) ?? "", seconds: Number(m[2]) });
    else if ((m = SEND.exec(l))) { const text = unquote(m[1]) ?? ""; steps.push(text.endsWith("\n") ? { kind: "answer", text: text.slice(0, -1) } : { kind: "key", text }); }
    else return null;
  }
  // Then nothing in it was overlooked.
  return write({ steps, save }) === source ? { steps, save } : null;
}

function readOther(source: string): Plan | null {
  const taped = source.startsWith(DOER);
  const lines = source.slice(taped ? DOER.length : 0).split("\n").map((l) => l.trimEnd()).filter(Boolean);
  const steps: Step[] = [], commands: string[] = [], notes: string[] = [];
  let save = false, held = ""; // held: the variable with the newest answer
  // Where it is: at a prompt, at a question that was waited for, or after
  // something was typed that nothing has waited for.
  let at: "prompt" | "question" | "typed" = "prompt";
  const asks = (l = "") => l === "send_password()" || ASKED.test(l);
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i];
    if (save) return null; // there is something after the end
    if (l.startsWith("# ")) { notes.push(l.slice(2)); continue; }
    let m = RUN.exec(l) ?? (taped ? TAPED.exec(l) : null);
    if (m) {
      const c = unquote(m[1] ?? m[2] ?? m[4]);
      // Steps stop at a change that is refused, and run() does not.
      if (!c?.trim() || /[\r\n]/.test(c) || !l.startsWith("do(") && !SHOWS.test(c.trimStart())) return null;
      if (m[3]) held = m[3];
      addCommand(steps, c);
      commands.push(c);
      at = "prompt";
    } else if ((m = PRINT.exec(l))) {
      if (m[1] !== held) return null;
    } else if ((m = SAVED.exec(l))) {
      if (m[1] !== held) return null;
      save = true;
    } else if (at === "prompt" && steps.length && asks(l)) {
      return null; // it looks for something that is not an answer to the command
    } else if (l === "send_password()") {
      steps.push({ kind: "password" });
      at = "typed";
    } else if ((m = SLEEP.exec(l))) {
      steps.push({ kind: "pause", seconds: Number(m[1]) });
      at = "question"; // what is typed next is typed at once
    } else if ((m = ASKED.exec(l))) {
      const text = unquote(m[1]);
      if (!text || !/^ {4}fail\("(?:[^"\\]|\\.)*"\)$/.test(lines[++i] ?? "")) return null;
      steps.push({ kind: "wait", text, seconds: 30 });
      at = "question";
    } else if ((m = WAIT.exec(l))) {
      // A recording waits like this for the prompt after an answer, and so do
      // steps that go on with a command.
      if (at !== "typed" || !/[#>$]$/.test(unquote(m[1]) ?? "") || !/^(do|run|send|print)\(/.test(lines[i + 1] ?? "")) return null;
      at = "prompt";
    } else if ((m = SEND.exec(l))) {
      const text = unquote(m[1]);
      if (text === null || /[\r\n]/.test(text.replace(/\n$/, ""))) return null;
      if (at === "question") {
        if (!text.endsWith("\n") && text.length !== 1) return null;
        steps.push(text.endsWith("\n") ? { kind: "answer", text: text.slice(0, -1) } : { kind: "key", text });
        at = "typed";
      } else { // a command that asks something
        if (at !== "prompt" || !text.trim() || !text.endsWith("\n") || !asks(lines[i + 1])) return null;
        addCommand(steps, text.slice(0, -1));
        commands.push(text.slice(0, -1));
        at = "typed";
      }
    } else return null;
  }
  // A remark would be lost, unless it only says what a command says.
  if (!steps.length || notes.some((n) => !commands.includes(n))) return null;
  const plan = { steps, save }, again = readOwn(write(plan));
  return again && sameAs(again, plan) ? plan : null; // such as a pause that is too long
}

// What a text in code stands for, as far as it can be told without running it.
const plainly = (source: string) => source.replace(/\\(?:x([0-9a-f]{2})|u([0-9a-f]{4})|U([0-9a-f]{8})|([0-7]{1,3})|(.))/gi, (_, x, u, U, o, c: string | undefined) => {
  if (c !== undefined) return c === "t" ? "\t" : /[nr]/.test(c) ? "\n" : c === "\\" ? "\\" : "\n";
  const n = o !== undefined ? parseInt(o, 8) : parseInt(x ?? u ?? U, 16);
  return n <= 0x10ffff ? String.fromCodePoint(n) : "\n";
});
/** Whether a script has a command that needs a yes. It is a safety net: code can
 *  put a command together in ways that cannot be seen. */
export function isRiskyScript(source: string): boolean {
  const plan = read(source);
  const text = plan ? plan.steps.map((s) => (s.kind === "commands" ? `\n${s.text}\n` : s.kind === "key" ? s.text : s.kind === "answer" ? `${s.text}\n` : s.kind === "password" ? "\n" : "")).join("") : "";
  // A sign such as Ctrl+U begins the line again.
  return isRisky(text) || isRisky(plainly(source).replace(/[\x00-\x08\x0b-\x1f\x7f-\x9f"'()\\]/g, "\n"));
}

/** A name for a script that got none: its first command, and a number if that is taken. */
export function nameFor({ steps }: Plan, taken: string[], other: string): string {
  const first = steps.flatMap((s) => (s.kind === "commands" ? commandsOf(s.text) : []))[0]?.trim() || other;
  const used = new Set(taken.map((x) => x.toLowerCase())), base = [...first].slice(0, 56).join("").trim();
  for (let n = 1; ; n++) { const name = n === 1 ? base : `${base} (${n})`; if (!used.has(name.toLowerCase())) return name; }
}
