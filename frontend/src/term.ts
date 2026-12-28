// One terminal: an xterm.js instance bound to a stream into the Go core.
import { isShut } from "./shut";
import { FitAddon } from "@xterm/addon-fit";
import { SearchAddon } from "@xterm/addon-search";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { WebglAddon } from "@xterm/addon-webgl";
import { Terminal } from "@xterm/xterm";
import { Clipboard, Stream } from "@wailsio/runtime";
import type { KeyMap, Preferences } from "./api";
import { t, terr } from "./i18n";
import { coloured } from "./colours";
import { Highlighter } from "./highlight";
import { themeOf } from "./schemes";
import { asksSecret, cleanPaste, keystrokes, retryDelay, runsOnPaste, type Quick } from "./logic";

export type Spec = { sessionId: string } | { quick: Quick } | { local: true };
export type State = "connecting" | "connected" | "closed";
export interface Question {
  kind: "hostkey" | "hostkey-changed" | "auth" | "unlock"; host: string; text: string;
  fingerprint?: string; recorded?: string[]; certificate?: { subject: string; issuer: string; until: string; sha256: string; why: string }; fields?: { label: string; echo: boolean }[]; remember?: boolean;
}
export interface Hooks {
  state(s: State): void;
  question(id: number, q: Question): void;
  /** The question was answered somewhere else. */
  withdrawn(id: number): void;
  /** Resolves true when the user agrees to paste. */
  confirmPaste(text: string): Promise<boolean>;
  link(url: string): void;
  focus(): void;
  log(s: LogState): void;
  /** Whether the key was used for something else than typing. */
  key(e: KeyboardEvent): boolean;
  /** Whether it is about to connect again by itself, and when that is known, when. */
  waiting(on: boolean, next?: Retry): void;
  /** Something happened while the terminal was out of sight. */
  mark(what: Mark): void;
  /** Names the connected terminal, for scripts. */
  term(id: string): void;
  /** The other end has started to send files, or waits for some. */
  offer(dir: "send" | "receive"): void;
  /** Colours, kind of equipment and keys of the session itself. */
  look(scheme: string, kind: string, keys: KeyMap[], charset: string): void;
  /** Names the terminal for moving files; empty when it cannot. */
  files(id: string): void;
}
export type Mark = "" | "output" | "bell" | "lost";
const MARKS: Mark[] = ["", "output", "bell", "lost"]; // the later ones say more
export interface Retry { at: number; n: number; of: number }
export type LogState = "off" | "on" | "paused";

const enc = new TextEncoder(), dec = new TextDecoder();
const DATA = 0, CONTROL = 1, PASTE = 2, RAW = 3; // RAW is a report from the mouse: bytes, not text
const mac = navigator.platform.startsWith("Mac");

const still = matchMedia("(prefers-reduced-motion: reduce)");
let audio: AudioContext | null = null, rang = 0;
/** A short tone, at most once a second. */
function beep() {
  if (performance.now() - rang < 1000) return;
  rang = performance.now();
  audio ??= new AudioContext();
  const o = audio.createOscillator(), g = audio.createGain(), at = audio.currentTime;
  o.frequency.value = 880;
  g.gain.setValueAtTime(0.08, at);
  g.gain.exponentialRampToValueAtTime(0.001, at + 0.15);
  o.connect(g).connect(audio.destination);
  o.start();
  o.stop(at + 0.16);
}

// Web views allow about 16 WebGL contexts per page; the rest use the DOM renderer.
const MAX_WEBGL = 12;
let webgl = 0;

export class Term {
  readonly el = document.createElement("div");
  readonly search = new SearchAddon();
  readonly xterm: Terminal;
  state: State = "closed";
  private fitter = new FitAddon();
  private stream: ReturnType<typeof Stream> | null = null;
  private gl: WebglAddon | null = null;
  private opened = false;
  private unacked = 0;
  private finding = false;
  private pasting = false;
  private heard = 0; // when output last arrived
  private sending: Promise<boolean> = Promise.resolve(true);
  private marks: Highlighter;
  private gone = false;
  private seen = false; // on the screen now
  private marked: Mark = "";
  private own = ""; // colours of the session itself
  private ackTimer = 0;
  private up = 0; // when the connection was made, 0 when there is none
  private tries = 0;
  private retryTimer = 0;
  private wish = 0; // counts what the user has asked for
  private observer: ResizeObserver;

  constructor(readonly spec: Spec, private prefs: Preferences, private dark: boolean, private hooks: Hooks, private idle = false) {
    this.el.className = "xt";
    this.xterm = new Terminal({
      allowProposedApi: true, ...this.look(prefs, dark),
      // OSC 8 links can show one address and open another, so the real one is confirmed.
      linkHandler: { activate: (_e, uri) => hooks.link(uri) },
    });
    this.marks = new Highlighter(this.xterm);
    this.marks.refresh(themeOf(prefs, dark));
    this.xterm.loadAddon(this.fitter);
    this.xterm.loadAddon(this.search);
    this.xterm.loadAddon(new Unicode11Addon());
    this.xterm.unicode.activeVersion = "11";
    this.xterm.loadAddon(new WebLinksAddon((e, uri) => { if (this.prefs.linkClick || e.metaKey || e.ctrlKey) hooks.link(uri); }));
    this.xterm.attachCustomKeyEventHandler((e) => {
      if (e.type !== "keydown" || !hooks.key(e)) return true;
      e.preventDefault();
      return false;
    });
    this.xterm.onData((d) => this.input(enc.encode(d), d));
    this.xterm.onBinary((d) => this.input(Uint8Array.from(d, (ch) => ch.charCodeAt(0)), d, RAW));
    this.xterm.onResize(({ cols, rows }) => this.control({ type: "resize", cols, rows }));
    this.xterm.onBell(() => {
      if (this.prefs.bell === "off") return;
      if (this.prefs.bell === "sound") beep();
      this.mark("bell");
    });
    this.xterm.onSelectionChange(() => {
      if (this.prefs.copySelect && !this.finding && this.xterm.hasSelection()) void Clipboard.SetText(this.xterm.getSelection());
    });
    this.el.addEventListener("focusin", () => hooks.focus());
    // Capture, so nothing reaches xterm.js before it has been checked.
    this.el.addEventListener("paste", (e) => {
      e.preventDefault();
      e.stopImmediatePropagation();
      void this.paste(e.clipboardData?.getData("text/plain") ?? "");
    }, true);
    // One out of sight is fitted when it is shown; fitting them all makes a drag slow.
    this.observer = new ResizeObserver(() => { if (this.seen) this.fit(); });
    this.observer.observe(this.el);
  }

  private look(p: Preferences, isDark: boolean) {
    return {
      fontFamily: `${p.fontFamily ? `"${p.fontFamily}", ` : ""}ui-monospace, "SF Mono", Menlo, "Cascadia Mono", Consolas, "DejaVu Sans Mono", monospace`,
      fontSize: p.fontSize, scrollback: p.scrollback, theme: themeOf(p, isDark, this.own), minimumContrastRatio: p.contrast, screenReaderMode: p.screenReader,
      lineHeight: p.lineHeight, letterSpacing: p.letterSpacing, cursorStyle: p.cursorStyle, cursorBlink: p.cursorBlink && !still.matches, drawBoldTextInBrightColors: p.boldBright,
      wordSeparator: p.separators, scrollSensitivity: p.scrollSpeed, fastScrollSensitivity: p.fastScroll, scrollOnUserInput: p.typeScrolls, scrollOnEraseInDisplay: p.keepErased, macOptionClickForcesSelection: p.forceSelect,
      macOptionIsMeta: p.optionMeta, rightClickSelectsWord: mac && p.rightClick === "menu",
    };
  }

  apply(p: Preferences, isDark: boolean) {
    this.prefs = p;
    this.dark = isDark;
    if (!p.reconnect) this.stopRetry();
    Object.assign(this.xterm.options, this.look(p, isDark));
    this.marks.refresh(themeOf(p, isDark, this.own));
    this.fit();
  }

  /** Called once the element is in the document. */
  mount() {
    if (!this.opened) {
      this.opened = true;
      this.xterm.open(this.el);
      this.fit();
      if (this.idle) this.note(t("Press Enter to connect"));
      else this.connect();
    }
  }

  private mark(what: Mark) {
    if (this.seen || MARKS.indexOf(what) <= MARKS.indexOf(this.marked)) return;
    this.hooks.mark((this.marked = what));
  }
  visible(v: boolean) {
    this.seen = v;
    if (v && this.marked) this.hooks.mark((this.marked = ""));
    if (v && !this.gl && this.opened && webgl < MAX_WEBGL) {
      try {
        const gl = new WebglAddon();
        gl.onContextLoss(() => this.dropGL());
        this.xterm.loadAddon(gl);
        this.gl = gl;
        webgl++;
      } catch { /* the DOM renderer stays active */ }
    } else if (!v) this.dropGL();
    if (v) this.fit();
  }
  private dropGL() {
    if (!this.gl) return;
    this.gl.dispose();
    this.gl = null;
    webgl--;
  }

  fit() {
    if (this.opened && this.el.offsetWidth > 20 && this.el.offsetHeight > 20) this.fitter.fit();
  }
  focus() { this.xterm.focus(); }

  connect() {
    if (this.stream) return;
    clearTimeout(this.retryTimer);
    this.retryTimer = 0;
    this.hooks.waiting(false);
    this.up = 0;
    const st = (this.stream = Stream("terminal"));
    st.binaryType = "arraybuffer";
    this.unacked = 0;
    this.set("connecting");
    st.onopen = () => this.control({ type: "open", ...this.spec, cols: this.xterm.cols, rows: this.xterm.rows });
    st.onmessage = (ev: MessageEvent) => {
      if (this.stream !== st) return;
      const b = new Uint8Array(ev.data as ArrayBuffer);
      if (b[0] === DATA) {
        const data = b.subarray(1);
        if (!this.seen && this.prefs.activity) this.mark("output");
        this.xterm.write(data, () => { this.heard = performance.now(); if (this.stream === st) this.ack(data.length); });
        return;
      }
      const m = JSON.parse(dec.decode(b.subarray(1)));
      if (m.type === "notice") this.note(terr(m.text));
      else if (m.type === "question") this.hooks.question(m.id, m.question);
      else if (m.type === "withdrawn") this.hooks.withdrawn(m.id);
      else if (m.type === "modem") this.hooks.offer(m.text);
      else if (m.type === "look") {
        const kind = m.kind ?? "";
        this.hooks.look(m.text ?? "", kind, m.keys ?? [], m.charset ?? "");
        if (this.own === (m.text ?? "") && this.marks.kind === kind) return;
        this.own = m.text ?? "";
        this.marks.kind = kind;
        this.apply(this.prefs, this.dark);
      }
      else if (m.type === "log") this.hooks.log(m.state);
      else if (m.type === "state") {
        if (m.state === "closed") this.ended(m.text, m.error, m.retry);
        else {
          if (m.state === "connected") { this.up = performance.now(); this.hooks.term(m.term ?? ""); this.hooks.files(m.files ? m.term : ""); }
          this.set(m.state);
        }
      }
    };
    st.onclose = () => { if (this.stream === st) this.ended("", false); };
  }

  private ended(text: string, error: boolean, retry = false) {
    const st = this.stream, wish = this.wish;
    // One that has just been made and is lost again counts as another failure.
    if (this.up && performance.now() - this.up > 30_000) this.tries = 0;
    // Only what was connected comes back by itself, and only when the network
    // was the reason: never after a refused login or a logout.
    const again = retry && this.prefs.reconnect && (this.up > 0 || this.tries > 0) && this.tries < this.prefs.retries;
    if (!again) this.tries = 0;
    if (this.up > 0 && (error || retry)) this.mark("lost");
    this.stream = null;
    st?.close();
    this.set("closed");
    this.hooks.waiting(again);
    this.hooks.log("off");
    this.hooks.term("");
    this.hooks.files("");
    // Runs once all earlier output is parsed.
    this.xterm.write("", () => {
      this.resetModes();
      this.note(`${t("Disconnected")}${text ? `: ${terr(text)}` : ""}`, error ? 31 : 33);
      if (again && wish === this.wish && !this.stream && !this.gone) this.retry();
      else if (!this.stream) this.note(t("Press Enter to reconnect"));
    });
  }

  private retry() {
    const wait = retryDelay(this.tries++);
    this.note(t("Reconnecting in {n} s. Press Enter to do it now, or Esc to stop.", { n: Math.round(wait) }));
    clearTimeout(this.retryTimer);
    this.hooks.waiting(true, { at: Date.now() + wait * 1000, n: this.tries, of: this.prefs.retries });
    this.retryTimer = window.setTimeout(() => this.connect(), wait * 1000);
  }
  private stopRetry() {
    if (!this.retryTimer) return;
    clearTimeout(this.retryTimer);
    this.retryTimer = this.tries = 0;
    this.hooks.waiting(false);
    this.note(t("Press Enter to reconnect"));
  }

  /** Undoes what a program that was cut off left switched on. */
  private resetModes() {
    // Leaving the alternate screen also restores a saved cursor, so it is only
    // done when a program left it on.
    const alt = this.xterm.buffer.active.type === "alternate" ? "\x1b[?1049l" : "";
    this.xterm.write(`${alt}\x1b[?1l\x1b>\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1004l\x1b[?2004l\x1b[?25h\x1b[0m\r\n`);
  }

  /** The search selects what it finds, which must not reach the clipboard. */
  find(text: string, back: boolean, regex: boolean): boolean {
    this.finding = true;
    try { return back ? this.search.findPrevious(text, { regex }) : this.search.findNext(text, { regex }); } finally { this.finding = false; }
  }

  private set(s: State) { this.state = s; this.hooks.state(s); }

  /** Text from the core has already lost its control characters there. */
  private note(text: string, colour = 90) {
    this.xterm.write(`\x1b[${colour}m${cleanPaste(text).replace(/\r?\n/g, "\r\n")}\x1b[0m\r\n`);
  }

  private ack(n: number) {
    this.unacked += n;
    const flush = () => {
      clearTimeout(this.ackTimer);
      this.ackTimer = 0;
      if (this.unacked) this.control({ type: "ack", bytes: this.unacked });
      this.unacked = 0;
    };
    if (this.unacked >= 128 * 1024) flush();
    else if (!this.ackTimer) this.ackTimer = window.setTimeout(flush, 20);
  }

  private frame(type: number, body: Uint8Array) {
    if (!this.stream || this.stream.readyState !== 1) return;
    const b = new Uint8Array(body.length + 1);
    b[0] = type;
    b.set(body, 1);
    this.stream.send(b);
  }
  private control(v: object) { this.frame(CONTROL, enc.encode(JSON.stringify(v))); }
  private input(b: Uint8Array, text: string, kind = this.pasting ? PASTE : DATA) {
    if (this.state === "closed") {
      if (text === "\r") this.connect();
      else if (text === "\x1b" || text === "\x03") this.stopRetry();
    } else this.frame(kind, b);
  }
  reply(id: number, ok: boolean, values: string[] = [], remember = false) { this.control({ type: "reply", id, ok, values, remember }); }

  /** Whether the program is asking for a password, judged by the text before the cursor. */
  get secretPrompt() {
    const b = this.xterm.buffer.active;
    let y = b.baseY + b.cursorY, line = b.getLine(y)?.translateToString(false, 0, b.cursorX) ?? "";
    while (line.length < 2000 && y > 0 && b.getLine(y)?.isWrapped) line = (b.getLine(--y)?.translateToString(false) ?? "") + line;
    return asksSecret(line);
  }
  /**
   * Sends a command as if it was typed. Later lines wait for the answer to the
   * one before, and are dropped if that is a question for a password.
   * Resolves false when lines were dropped.
   */
  command(text: string, enter: boolean): Promise<boolean> { return this.lines(keystrokes(text, enter)); }
  private lines(text: string): Promise<boolean> {
    const keys = text.match(/[^\r]*\r|[^\r]+$/g) ?? [""], st = this.stream;
    const run = async () => {
      for (let i = 0; i < keys.length; i++) {
        if (i) {
          const sent = performance.now(), now = () => performance.now();
          do await new Promise((r) => setTimeout(r, 30)); while (now() - sent < 1000 && !(this.heard > sent && now() - this.heard > 60));
          if (this.secretPrompt || isShut()) return false;
        }
        if (this.stream !== st || this.state !== "connected") return false;
        this.frame(DATA, enc.encode(keys[i]));
      }
      return true;
    };
    return (this.sending = this.sending.then(run));
  }
  /** Sends what a mapped key stands for. Of several lines, those after a question for a password are dropped. */
  type(text: string): Promise<boolean> {
    if (this.state !== "connected") return Promise.resolve(true);
    this.xterm.scrollToBottom();
    if (/\r./s.test(text)) return this.lines(text);
    this.frame(DATA, enc.encode(text));
    return Promise.resolve(true);
  }
  logging(action: "on" | "off" | "pause" | "resume") { this.control({ type: "log", action }); }
  /** Whether the program in the terminal wants the mouse for itself. */
  get mouse() { return this.xterm.modes.mouseTrackingMode !== "none"; }
  sendBreak() { this.control({ type: "break" }); }

  async paste(raw: string) {
    const text = cleanPaste(raw);
    if (!text) return;
    if (runsOnPaste(text) && !(await this.hooks.confirmPaste(text))) return;
    // The core may slow a paste down, so it must know that it is one.
    this.pasting = true;
    try { this.xterm.paste(text); } finally { this.pasting = false; }
    this.focus();
  }
  async pasteClipboard() { await this.paste(await Clipboard.Text()); }
  /** With colours, for programs that can show them. Must be called from a click. */
  copyColoured() {
    const c = coloured(this.xterm, this.xterm.options.theme!);
    if (!c) return this.copy();
    let done = false;
    const put = (e: ClipboardEvent) => {
      e.preventDefault();
      e.stopImmediatePropagation();
      e.clipboardData!.setData("text/plain", c.text);
      e.clipboardData!.setData("text/html", c.html);
      done = true;
    };
    document.addEventListener("copy", put, { capture: true, once: true });
    document.execCommand("copy");
    document.removeEventListener("copy", put, true);
    if (!done) this.copy();
  }
  copy() { if (this.xterm.hasSelection()) void Clipboard.SetText(this.xterm.getSelection()); }

  disconnect() {
    this.wish++;
    if (this.stream) this.ended("", false);
    else if (this.retryTimer) this.stopRetry();
    else if (this.state === "connecting") this.ended("", false);
    else this.hooks.waiting(false);
  }
  reconnect() {
    const wish = ++this.wish;
    this.tries = 0;
    const st = this.stream;
    this.stream = null;
    st?.close();
    this.set("connecting");
    this.hooks.log("off");
    this.hooks.term("");
    this.hooks.files("");
    this.xterm.write("", () => {
      if (this.gone || this.stream || wish !== this.wish) return;
      this.resetModes();
      this.connect();
    });
  }
  dispose() {
    this.gone = true;
    const st = this.stream;
    this.stream = null;
    st?.close();
    this.observer.disconnect();
    clearTimeout(this.ackTimer);
    clearTimeout(this.retryTimer);
    this.dropGL();
    this.marks.dispose();
    this.xterm.dispose();
    this.el.remove();
  }
}
