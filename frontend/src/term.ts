// One terminal: an xterm.js instance bound to a stream into the Go core.
import { isShut } from "./shut";
import { FitAddon } from "@xterm/addon-fit";
import { SearchAddon } from "@xterm/addon-search";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { WebglAddon } from "@xterm/addon-webgl";
import { Terminal } from "@xterm/xterm";
import { Clipboard, Stream } from "@wailsio/runtime";
import type { Effective, KeyMap, Preferences, Settings } from "./api";
import { t, terr } from "./i18n";
import { coloured } from "./colours";
import { PatternSearch } from "./find";
import { Highlighter } from "./highlight";
import { themeOf } from "./schemes";
import { columnsOf, cursorScrollLeft, Modes, screenOf } from "./screen";
import { asksSecret, cleanPaste, countHits, keystrokes, literal, retryDelay, runsOnPaste, type Hits, type Quick } from "./logic";
import { withTerminalSettings } from "./sessionSettings";

export type Spec = { sessionId: string } | { quick: Quick } | { local: true };
export type State = "connecting" | "connected" | "closed";
export interface Question {
  kind: "hostkey" | "hostkey-changed" | "auth" | "unlock"; host: string; text: string; /** What the server wrote. It can write anything. */ said?: string;
  fingerprint?: string; recorded?: string[]; certificate?: { subject: string; issuer: string; until: string; sha256: string; why: string }; fields?: { label: string; echo: boolean; required?: boolean }[]; remember?: boolean;
}
export interface Hooks {
  /** why: the reason a connection ended, when there is one. */
  state(s: State, why?: string): void;
  question(id: number, q: Question): void;
  /** The question was answered somewhere else. */
  withdrawn(id: number): void;
  /** Resolves true when the user agrees to paste. */
  confirmPaste(text: string, required: boolean): Promise<boolean>;
  /** A file has the connection now, so nothing else gets through. */
  moving(): boolean;
  /** Nothing was pasted, and why. */
  unpasted(why: "offline" | "moving"): void;
  link(url: string): void;
  focus(): void;
  /** told: the program says so, and not a connection that ended or went to another window. */
  log(s: LogState, told?: boolean): void;
  /** Whether the key was used for something else than typing. */
  key(e: KeyboardEvent): boolean;
  /** Whether it is about to connect again by itself, and when that is known, when. */
  waiting(on: boolean, next?: Retry): void;
  /** Something happened while the terminal was out of sight. */
  mark(what: Mark): void;
  /** A connection ended that nobody here has ended. */
  lost(): void;
  /** Names the connected terminal, for scripts. */
  term(id: string): void;
  /** The other end has started to send files, or waits for some. */
  offer(dir: "send" | "receive"): void;
  /** Colours, kind of equipment and keys of the session itself. */
  look(scheme: string, kind: string, keys: KeyMap[], charset: string): void;
  /** Whether the session is marked as production, and what its equipment is known to call itself. */
  guarded(on: boolean, known: string[]): void;
  /** What the equipment calls itself now. */
  device(d: Device): void;
  /** Names the terminal for moving files; empty when it cannot. */
  files(id: string): void;
  /** Another window has it now, with its connection. */
  moved(): void;
  /** It was on its way to another window, but is still here. */
  stayed(): void;
}
export type Mark = "" | "output" | "bell" | "lost";
const MARKS: Mark[] = ["", "output", "bell", "lost"]; // the later ones say more
/** now: the name in the prompt. raw: what it was cut from, when that is a guess. home: the one that was right in this connection. hushed: one the user has seen the warning about. */
export interface Device { now: string; raw?: string; home: string; hushed: string }
const NOWHERE: Device = { now: "", home: "", hushed: "" };
interface Look { scheme: string; kind: string; keys: KeyMap[]; charset: string; columns?: number }
/** What a terminal takes along to another window, beside its screen. */
const BAR = 14; // the room xterm.js keeps for its scroll bar
interface Baggage { look?: Look; term: string; files: string; log: LogState; offer: string; device?: Device; cols: number; rows: number; /** See Term.user. */ user?: string; userAt?: string; /** It has a connection. */ up: boolean; /** The equipment has chosen this many columns. */ asked?: number }
export interface Retry { at: number; n: number; of: number }
export type LogState = "off" | "on" | "paused";

const enc = new TextEncoder(), dec = new TextDecoder();
const DATA = 0, CONTROL = 1, PASTE = 2, RAW = 3, SCREEN = 4; // RAW is a report from the mouse: bytes, not text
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
  /** For regular expressions, which may take too long for the search above. */
  readonly patterns: PatternSearch;
  readonly xterm: Terminal;
  private prefs: Preferences;
  state: State = "closed";
  /** Why the last connection ended, in the words of the core. */
  why = "";
  private fitter = new FitAddon();
  private stream: ReturnType<typeof Stream> | null = null;
  private gl: WebglAddon | null = null;
  private opened = false;
  private unacked = 0;
  private finding = false;
  private selectionCopyTimer = 0;
  private selectionCopyQueue: Promise<void> = Promise.resolve();
  private pasting = false;
  private heard = 0; // when output last arrived
  private sending: Promise<boolean> = Promise.resolve(true);
  private marks: Highlighter;
  private gone = false;
  private seen = false; // on the screen now
  private marked: Mark = "";
  private own = ""; // colours of the session itself
  private globalPrefs: Preferences;
  private sessionSettings: Settings | null = null;
  private inherited: Effective | null = null;
  private turn = 0; // of the last question about the settings
  private ready: Promise<void> = Promise.resolve();
  private columns = 0; // a fixed width, 0 follows the window
  private asked = 0; // the width the equipment has chosen
  private ackTimer = 0;
  private up = 0; // when the connection was made, 0 when there is none
  private tries = 0;
  private retryTimer = 0;
  private wish = 0; // counts what the user has asked for
  private observer: ResizeObserver;
  private modes: Modes;
  // On its way to another window: nothing is typed here, and nothing is lost.
  private away = false;
  private hollow = false; // the stream is only for the move, as there is no connection
  private arriving = false; // keeps the size it had until its screen is drawn
  private packed: ((ticket: string) => void) | null = null;
  private quiet = false;
  /** The user name that was typed at the login, and worked. */
  user = "";
  /** Where that name was typed, in the words of the core, which uses it nowhere else. */
  private userAt = "";
  private told: { look?: Look; term: string; files: string; log: LogState; offer: string; device: Device } = { term: "", files: "", log: "off", offer: "", device: NOWHERE };

  constructor(readonly spec: Spec, prefs: Preferences, private dark: boolean, private hooks: Hooks, private idle = false, private ticket = "") {
    this.globalPrefs = prefs;
    this.prefs = prefs;
    this.el.className = "xt";
    this.xterm = new Terminal({
      allowProposedApi: true, ...this.look(prefs, dark),
      // OSC 8 links can show one address and open another, so the real one is confirmed.
      linkHandler: { activate: (_e, uri) => hooks.link(uri) },
    });
    this.modes = new Modes(this.xterm);
    this.marks = new Highlighter(this.xterm);
    this.marks.refresh(themeOf(prefs, dark));
    this.xterm.loadAddon(this.fitter);
    this.xterm.loadAddon(this.search);
    this.patterns = new PatternSearch(this.xterm, (col, row, cells) => this.markFound(col, row, cells));
    this.xterm.loadAddon(new Unicode11Addon());
    this.xterm.unicode.activeVersion = "11";
    this.xterm.loadAddon(new WebLinksAddon((e, uri) => { if (this.prefs.linkClick || e.metaKey || e.ctrlKey) hooks.link(uri); }));
    this.xterm.attachCustomKeyEventHandler((e) => {
      if (e.type !== "keydown" || !hooks.key(e)) return true;
      e.preventDefault();
      return false;
    });
    columnsOf(this.xterm, (cols) => {
      if (cols === this.asked) return;
      this.asked = cols;
      if (this.opened && !this.arriving) this.fit();
    });
    this.xterm.onData((d) => this.input(enc.encode(d), d));
    this.xterm.onBinary((d) => this.input(Uint8Array.from(d, (ch) => ch.charCodeAt(0)), d, RAW));
    this.xterm.onResize(({ cols, rows }) => this.control({ type: "resize", cols, rows }));
    this.xterm.onBell(() => {
      if (this.prefs.bell === "off") return;
      if (this.prefs.bell === "sound") beep();
      this.mark("bell");
    });
    this.xterm.onSelectionChange(() => this.scheduleSelectionCopy());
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

  /** What a screen reader calls the terminal, in the language of the program. */
  private callIt() {
    Object.assign(Terminal.strings, { promptLabel: t("Type in the terminal"), tooMuchOutput: t("Too much output to read aloud. Go to the lines to read them.") });
    this.xterm.textarea?.setAttribute("aria-label", t("Type in the terminal"));
  }

  apply(p: Preferences, isDark: boolean) {
    this.callIt();
    this.globalPrefs = p;
    this.prefs = this.withSessionSettings(p);
    this.dark = isDark;
    if (!this.prefs.reconnect) this.stopRetry();
    Object.assign(this.xterm.options, this.look(this.prefs, isDark));
    this.marks.refresh(themeOf(this.prefs, isDark, this.own));
    this.fit();
  }

  /**
   * Fetches what the session and its folders say. Only the latest answer counts,
   * and the terminal goes on as it is if the session is not there any more.
   */
  follow(read: () => Promise<[Settings, Effective]>): Promise<void> {
    const turn = ++this.turn;
    return (this.ready = read().then(([s, e]) => { if (turn === this.turn && !this.gone) this.applySession(s, e); }, () => {}));
  }

  applySession(settings: Settings, inherited: Effective) {
    this.sessionSettings = settings;
    this.inherited = inherited;
    this.hooks.guarded(settings.production ?? inherited.production, settings.promptNames ?? []);
    this.apply(this.globalPrefs, this.dark);
  }

  /** Notes what the user, or a comparison, has settled about the name in the prompt. */
  settle(d: Partial<Device>) { this.hooks.device((this.told.device = { ...this.told.device, ...d })); }

  /** A name in the prompt waits for the settings, or the first one would be taken for right before the known names have come. */
  private called(st: unknown, now: string, raw?: string) { return this.ready.then(() => { if (this.stream === st && !this.gone) this.settle({ now, raw }); }); }

  get preferences(): Preferences { return this.prefs; }

  private withSessionSettings(p: Preferences): Preferences {
    return withTerminalSettings(p, this.sessionSettings, this.inherited);
  }

  /** What is marked, or else the newest lines, for a check on this computer.
   *  A line that goes on below is one line, or a message would be cut in two. */
  plainText(limit = 256 * 1024): { text: string; marked: boolean } {
    const marked = this.xterm.getSelection();
    if (marked.trim()) return { text: marked.slice(0, limit), marked: true };
    const buffer = this.xterm.buffer.active, lines: string[] = [];
    let size = 0, rest = "";
    for (let i = buffer.length - 1; i >= 0 && lines.length < 1000 && size < limit; i--) {
      const row = buffer.getLine(i);
      if (!row) continue;
      const text = row.translateToString(!rest) + rest;
      if (row.isWrapped && i > 0 && text.length < limit) { rest = text; continue; }
      rest = "";
      lines.push(text.trimEnd());
      size += text.length + 1;
    }
    return { text: lines.reverse().join("\n").trim().slice(-limit), marked: false };
  }

  /** Called once the element is in the document. */
  mount() {
    if (!this.opened) {
      this.opened = true;
      this.callIt();
      this.xterm.open(this.el);
      this.fit();
      // The text comes at once, and the session may keep more lines than the rest.
      if (this.ticket) void this.ready.then(() => { if (!this.gone) this.listen((st) => { if (this.stream === st) this.control({ type: "move-join", ticket: this.ticket }); }); });
      else if (this.idle) this.note(t("Press Enter to connect"));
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
    if (!this.opened || this.arriving || this.el.offsetWidth <= 20 || this.el.offsetHeight <= 20) return;
    const cols = this.asked || this.columns, cell = () => (this.xterm as unknown as { _core: { _renderService: { dimensions: { css: { cell: { width: number } } } } } })._core._renderService.dimensions.css.cell.width;
    if (!cols) {
      if (this.el.classList.contains("wide")) { this.el.classList.remove("wide"); this.xterm.element!.style.width = ""; }
      return this.fitter.fit();
    }
    // Wider than the pane it is scrolled sideways, which takes a little height.
    const need = Math.ceil(cols * cell()) + BAR, wide = need > this.el.clientWidth;
    this.el.classList.toggle("wide", wide);
    this.xterm.element!.style.width = wide ? `${need}px` : "";
    const rows = this.fitter.proposeDimensions()?.rows;
    if (rows && (rows !== this.xterm.rows || cols !== this.xterm.cols)) this.xterm.resize(cols, rows);
  }
  /** Keeps the cursor visible in a fixed-width terminal. */
  private reveal() {
    if (!this.el.classList.contains("wide")) return;
    const cell = (this.xterm.element!.offsetWidth - BAR) / this.xterm.cols;
    this.el.scrollLeft = cursorScrollLeft(this.el.scrollLeft, this.el.clientWidth, cell, this.xterm.buffer.active.cursorX);
  }
  focus() { this.xterm.focus(); }

  connect() {
    if (this.stream) return;
    clearTimeout(this.retryTimer);
    this.retryTimer = 0;
    this.hooks.waiting(false);
    this.up = 0;
    this.set("connecting");
    this.listen(() => this.control({ type: "open", ...this.spec, user: this.user, userAt: this.userAt, cols: this.xterm.cols, rows: this.xterm.rows }));
  }

  private listen(hello: (st: ReturnType<typeof Stream>) => void) {
    const st = (this.stream = Stream("terminal"));
    st.binaryType = "arraybuffer";
    this.unacked = 0;
    st.onopen = () => hello(st);
    st.onmessage = (ev: MessageEvent) => {
      if (this.stream !== st) return;
      const b = new Uint8Array(ev.data as ArrayBuffer);
      if (b[0] === DATA) {
        const data = b.subarray(1);
        if (!this.seen && this.prefs.activity) this.mark("output");
        this.xterm.write(data, () => { this.heard = performance.now(); this.reveal(); if (this.stream === st) this.ack(data.length); });
        return;
      }
      if (b[0] === SCREEN) return this.xterm.write(b.subarray(1), () => this.reveal());
      const m = JSON.parse(dec.decode(b.subarray(1)));
      if (m.type.startsWith("move-")) return this.moving(st, m);
      if (m.type === "notice") this.note(terr(m.text));
      else if (m.type === "question") this.hooks.question(m.id, m.question);
      else if (m.type === "withdrawn") this.hooks.withdrawn(m.id);
      else if (m.type === "modem") this.hooks.offer((this.told.offer = m.text));
      else if (m.type === "look") this.dress({ scheme: m.text ?? "", kind: m.kind ?? "", keys: m.keys ?? [], charset: m.charset ?? "", columns: m.columns ?? 0 });
      else if (m.type === "device") this.called(st, m.text, m.raw);
      else if (m.type === "log") this.hooks.log((this.told.log = m.state), true);
      else if (m.type === "state") {
        if (m.state === "closed") this.ended(m.text, m.error, m.retry);
        else {
          if (m.user) { this.user = m.user; this.userAt = m.userAt ?? ""; }
          if (m.state === "connected") { this.up = performance.now(); this.told.offer = ""; this.settle(NOWHERE); this.hooks.term((this.told.term = m.term ?? "")); this.hooks.files((this.told.files = m.files ? m.term : "")); }
          this.set(m.state);
        }
      }
    };
    st.onclose = () => { if (this.stream === st) this.ended("", false); };
  }

  private dress(l: Look) {
    this.told.look = l;
    this.hooks.look(l.scheme, l.kind, l.keys, l.charset);
    const columns = l.columns ?? 0, same = this.columns === columns && !this.asked;
    this.columns = columns;
    this.asked = 0; // a new connection starts with its own width
    if (this.own === l.scheme && this.marks.kind === l.kind) { if (!same) this.fit(); return; }
    this.own = l.scheme;
    this.marks.kind = l.kind;
    this.apply(this.globalPrefs, this.dark);
  }

  // ---- going to another window ----
  /**
   * Gets ready to go on in another window, which needs the ticket. It is ""
   * when that cannot be now. Until somebody comes with it the terminal is here,
   * and after a while it is given back.
   */
  async leave(): Promise<string> {
    await this.sending; // several lines may be on their way
    if (this.away || this.gone || !this.opened || this.arriving || this.state === "connecting") return "";
    clearTimeout(this.retryTimer);
    if (this.retryTimer) this.hooks.waiting(false);
    this.retryTimer = this.tries = 0;
    this.away = true;
    this.quiet = false;
    const ready = new Promise<string>((done) => { this.packed = done; });
    if (this.stream) this.control({ type: "move-leave" }, true);
    else {
      this.hollow = true;
      this.listen(() => { this.control({ type: "move-idle" }, true); this.control({ type: "move-leave" }, true); });
    }
    return ready;
  }
  /** Calls it back. */
  stay() { this.quiet = true; this.control({ type: "move-stay" }, true); }

  private here(ticket = "") {
    this.away = false;
    this.packed?.(ticket);
    this.packed = null;
  }
  private moving(st: ReturnType<typeof Stream>, m: { type: string; ticket?: string; data?: Baggage }) {
    // What came before must be drawn first, and be told so.
    if (m.type === "move-left") this.xterm.write("", () => {
      if (this.stream !== st || !this.away) return;
      this.acked();
      for (const part of screenOf(this.xterm, this.modes)) this.frame(SCREEN, enc.encode(part), true);
      const data: Baggage = { ...this.told, user: this.user, userAt: this.userAt, cols: this.xterm.cols, rows: this.xterm.rows, up: this.state === "connected", asked: this.asked };
      this.control({ type: "move-pack", data }, true);
      this.packed?.(m.ticket!);
      this.packed = null;
    });
    else if (m.type === "move-back") {
      this.here();
      if (this.hollow) this.empty(); else this.control({ type: "resize", cols: this.xterm.cols, rows: this.xterm.rows });
      if (!this.quiet) this.hooks.stayed();
    } else if (m.type === "move-done" || m.type === "move-gone") {
      this.stream = null;
      st.close();
      this.hooks.moved();
    } else if (m.type === "move-arrived") {
      const d = m.data!;
      this.arriving = true;
      this.xterm.resize(d.cols, d.rows);
      this.hollow = !d.up;
      if (d.look) this.dress(d.look);
      this.asked = d.asked ?? 0;
      this.user = d.user ?? ""; this.userAt = d.userAt ?? "";
      this.told = { look: d.look, term: d.term, files: d.files, log: d.log, offer: d.offer, device: d.device ?? NOWHERE };
      if (!d.up) return;
      this.up = performance.now();
      this.hooks.term(d.term);
      this.hooks.files(d.files);
      this.hooks.log(d.log);
      this.hooks.device(this.told.device);
      if (d.offer) this.hooks.offer(d.offer as "send" | "receive");
      this.set("connected");
    } else if (m.type === "move-settled") this.xterm.write("", () => {
      if (this.gone) return;
      this.arriving = false;
      this.fit();
      this.reveal();
      if (this.stream !== st) return;
      if (!this.hollow) return this.control({ type: "resize", cols: this.xterm.cols, rows: this.xterm.rows });
      this.empty();
      this.set("closed");
    });
  }
  /** Ends a stream that had no connection. */
  private empty() {
    const st = this.stream;
    this.hollow = false;
    this.stream = null;
    st?.close();
  }

  private ended(text: string, error: boolean, retry = false) {
    if (this.away) this.here();
    if (this.hollow) { this.arriving = false; this.empty(); return this.set("closed"); }
    const st = this.stream, wish = this.wish;
    // One that has just been made and is lost again counts as another failure.
    if (this.up && performance.now() - this.up > 30_000) this.tries = 0;
    // Only what was connected comes back by itself, and only when the network
    // was the reason: never after a refused login or a logout.
    // It may be the name that is wrong now, so it is asked for again.
    if (!this.up && error && !retry) this.user = "";
    const again = retry && this.prefs.reconnect && (this.up > 0 || this.tries > 0) && this.tries < this.prefs.retries;
    if (!again) this.tries = 0;
    if (this.up > 0 && (error || retry)) this.mark("lost");
    if (this.up > 0) this.hooks.lost();
    this.stream = null;
    st?.close();
    this.why = text;
    this.set("closed", text && terr(text));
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
  find(text: string, back: boolean): boolean {
    this.patterns.stop();
    this.cancelSelectionCopy();
    this.finding = true;
    try { return back ? this.search.findPrevious(text) : this.search.findNext(text); } finally { this.finding = false; }
  }
  private markFound(col: number, row: number, cells: number) {
    this.cancelSelectionCopy();
    this.finding = true;
    try { this.xterm.select(col, row, cells); } finally { this.finding = false; }
    const top = this.xterm.buffer.active.viewportY;
    if (row < top || row >= top + this.xterm.rows) this.xterm.scrollLines(row - top - Math.floor(this.xterm.rows / 2));
  }

  /** How many there are, and which one is marked. Gives up counting before it is felt. */
  hits(text: string): Hits {
    if (!text) return { n: 0, at: 0, more: false };
    const b = this.xterm.buffer.active;
    function* lines() {
      for (let row = 0; row < b.length;) {
        const from = row;
        let s = b.getLine(row)!.translateToString(false);
        while (++row < b.length && b.getLine(row)!.isWrapped) s += b.getLine(row)!.translateToString(false);
        yield { row: from, text: s };
      }
    }
    return countHits(lines(), this.xterm.cols, new RegExp(literal(text), "gi"), this.xterm.getSelectionPosition()?.start, 1000, Date.now() + 100);
  }

  private cancelSelectionCopy() {
    clearTimeout(this.selectionCopyTimer);
    this.selectionCopyTimer = 0;
  }

  /** Copy after selection changes settle so drag-selection cannot race partial writes. */
  private scheduleSelectionCopy() {
    this.cancelSelectionCopy();
    if (!this.prefs.copySelect || this.finding || !this.xterm.hasSelection()) return;
    this.selectionCopyTimer = window.setTimeout(() => {
      this.selectionCopyTimer = 0;
      if (!this.prefs.copySelect || this.finding || !this.xterm.hasSelection()) return;
      const text = this.xterm.getSelection();
      if (!text) return;
      this.selectionCopyQueue = this.selectionCopyQueue.then(async () => {
        try { await Clipboard.SetText(text); } catch { /* A background selection copy is best-effort. */ }
      });
    }, 60);
  }

  private set(s: State, why = "") { this.state = s; this.hooks.state(s, why); }

  /** Text from the core has already lost its control characters there. */
  private note(text: string, colour = 90) {
    this.xterm.write(`\x1b[${colour}m${cleanPaste(text).replace(/\r?\n/g, "\r\n")}\x1b[0m\r\n`);
  }

  private ack(n: number) {
    this.unacked += n;
    if (this.unacked >= 128 * 1024) this.acked();
    else if (!this.ackTimer) this.ackTimer = window.setTimeout(() => this.acked(), 20);
  }
  private acked() {
    clearTimeout(this.ackTimer);
    this.ackTimer = 0;
    if (this.unacked) this.control({ type: "ack", bytes: this.unacked }, true);
    this.unacked = 0;
  }

  private frame(type: number, body: Uint8Array, always = false) {
    if (!this.stream || this.stream.readyState !== 1 || (this.away && !always)) return;
    const b = new Uint8Array(body.length + 1);
    b[0] = type;
    b.set(body, 1);
    this.stream.send(b);
  }
  private control(v: { type: string; [k: string]: unknown }, always = false) { this.frame(CONTROL, enc.encode(JSON.stringify(v)), always); }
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
        if (this.stream !== st || this.state !== "connected" || this.away) return false;
        this.frame(DATA, enc.encode(keys[i]));
      }
      return true;
    };
    return (this.sending = this.sending.then(run));
  }
  /** Sends what a mapped key stands for. Of several lines, those after a question for a password are dropped. */
  type(text: string): Promise<boolean> {
    if (this.state !== "connected") return Promise.resolve(true);
    if (this.away) return Promise.resolve(false);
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
    if (!text || !this.reached()) return;
    // It can be gone when the question has been answered.
    if (runsOnPaste(text) && (!(await this.hooks.confirmPaste(text, this.prefs.confirmPaste)) || !this.reached())) return;
    // The core may slow a paste down, so it must know that it is one.
    this.pasting = true;
    try { this.xterm.paste(text); } finally { this.pasting = false; }
    this.focus();
  }
  /** Whether a paste gets to the other end; it is told when not. */
  private reached(): boolean {
    const why = this.state !== "connected" ? "offline" : this.hooks.moving() ? "moving" : "";
    if (why) this.hooks.unpasted(why);
    return !why;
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
    this.cancelSelectionCopy();
    this.gone = true;
    const st = this.stream;
    this.stream = null;
    st?.close();
    this.observer.disconnect();
    clearTimeout(this.ackTimer);
    clearTimeout(this.retryTimer);
    this.dropGL();
    this.marks.dispose();
    this.patterns.dispose();
    this.xterm.dispose();
    this.el.remove();
  }
}
