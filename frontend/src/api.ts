// Typed access to the Go services. Calls travel over the web view's own
// scheme handler; no port is opened.
import { Call } from "@wailsio/runtime";
import { terr, type Lang } from "./i18n";

export interface Settings {
  username?: string;
  port?: number;
  credentialId?: string;
  /** The only SSH key to offer: a file, or agent:system:SHA256:…; empty leaves it to the profile. */
  key?: string;
  jumpHostId?: string;
  keepaliveSec?: number;
  connectTimeoutSec?: number;
  termType?: string;
  logEnabled?: boolean;
  agentForwarding?: boolean;
  legacyAlgorithms?: boolean;
  allowPlaintext?: boolean;
  forwards?: string[];
  /** An address, empty for none, or a saved one; see proxies.tsx. */
  proxy?: string;
  proxyCredentialId?: string;
  proxyCommand?: string;
  serial?: Serial;
  logName?: string; logAppend?: boolean; logDaily?: boolean; logLine?: string; logHeader?: string; logFooter?: string;
  charDelayMs?: number; lineDelayMs?: number; pastePrompt?: string;
  antiIdleSec?: number; antiIdleText?: string;
  remoteCommand?: string;
  deviceKind?: string; configCommand?: string; noPager?: boolean;
  /** What keys do, before those of the folder and of the program. */
  maps?: KeyMap[];
  /** The colours of the terminal; empty follows the settings. */
  scheme?: string;
  /** What the equipment writes in; empty is UTF-8. */
  charset?: string;
  /** The width of the terminal; 0 follows the window. */
  columns?: number;
  /** Equipment where a mistake is felt by others. */
  production?: boolean;
  /** What the equipment of this session calls itself, where that is not the name of the session. */
  promptNames?: string[];
  fontFamily?: string; fontSize?: number; scrollback?: number; screenReader?: boolean; lineHeight?: number; letterSpacing?: number;
  cursorStyle?: "block" | "bar" | "underline"; cursorBlink?: boolean; boldBright?: boolean; contrast?: number;
  bell?: "off" | "mark" | "sound"; activity?: boolean; scrollSpeed?: number; fastScroll?: number; typeScrolls?: boolean; keepErased?: boolean;
  separators?: string; rightClick?: "menu" | "paste"; middlePaste?: boolean; confirmPaste?: boolean; copySelect?: boolean; linkClick?: boolean; forceSelect?: boolean;
  reconnect?: boolean; retries?: number; optionMeta?: boolean;
  loginSteps?: LoginStep[];
}
/** An SSH key file, named by id: the interface never chooses a path itself. */
export interface KeyInfo { id: string; path: string; type: string; fingerprint: string; comment: string; public: string; encrypted: boolean; putty: boolean; cert: string }
export interface Inventory { id: string; kind: "" | "librenms" | "gns3" | "eveng" | "cml"; name: string; url: string; tokenRef: string; pin: string; filter: string; machines: boolean; group: "" | "site" | "role"; byName: boolean; credentialId: string; folderId: string; user: string; plain: boolean }
export interface InventoryPreview {
  id: string; unlock: string; folder: string; same: number; logins: string[]; plain: boolean;
  certificate: { fingerprint: string; subject: string; issuer: string; until: number; reason: string; changed: boolean; trusted: boolean } | null;
  new: { key: string; name: string; host: string; folder: string; info: string; known: boolean }[];
  changed: { session: string; name: string; host: string; newName: string; newHost: string }[];
  gone: { name: string; reason: string }[]; skipped: { name: string; reason: string }[];
}
export interface AgentKey { key: string; fingerprint: string; type: string; comment: string; public: string }
export interface KeyTarget { user: string; address: string }
export interface KeyInstallResult { added: boolean; sessionSaved: boolean; saveError: string }
export interface LoginStep { wait: string; send: "text" | "username" | "password" | "otp"; text?: string; credentialId?: string }
/** What the command line asked for. */
export interface Opening { sessions: Item[]; quick: { host: string; port: number; user: string }[]; errors: string[] }
export interface Change { ids: string[]; keys: string[]; settings: Settings; addTags: string[]; removeTags: string[] }
export interface Serial { baud?: number; dataBits?: number; parity?: string; stopBits?: string; flow?: string }
export interface Folder { id: string; parentId: string; name: string; settings: Settings; sessionCount: number }
export interface Item { id: string; folderId: string; name: string; host: string; protocol: string; favorite: boolean }
export interface Session extends Item { description: string; tags: string[]; meta: Record<string, string>; settings: Settings }
export interface Effective extends Required<Omit<Settings, "forwards" | "serial" | "promptNames">> { origin: Record<string, string> }
export interface Tree { folders: Folder[]; rootCount: number; favorites: Item[]; recent: Item[] }
export interface Profile {
  id: string; name: string; username: string; usernameRef: string; passwordRef: string; otpRef: string;
  keyPath: string; certPath?: string; passphraseRef: string; agentSocket: string;
}
export interface OPEntry { id: string; label: string; info: string }
export interface OPField { label: string; purpose: string; type: string; ref: string }
export interface Preferences { theme: "system" | "dark" | "light"; language: "system" | Lang; fontFamily: string; fontSize: number; scrollback: number; copySelect: boolean; screenReader: boolean; commandBar: boolean; highlight: boolean; highlights: Highlight[]; reconnect: boolean; restore: "off" | "tabs" | "connect"; updates: "ask" | "off" | "tell" | "fetch"; optionMeta: boolean; rightClick: "menu" | "paste"; middlePaste: boolean;
  uiSize: number; darkScheme: string; lightScheme: string; lineHeight: number; letterSpacing: number; cursorStyle: "block" | "bar" | "underline"; cursorBlink: boolean; boldBright: boolean; contrast: number;
  bell: "off" | "mark" | "sound"; activity: boolean; notices: boolean; scrollSpeed: number; fastScroll: number; typeScrolls: boolean; keepErased: boolean; separators: string; linkClick: boolean; forceSelect: boolean;
  confirmPaste: boolean; confirmClose: boolean; reuse: boolean; retries: number; lockMinutes: number; logDir: string; shell: string; defaults: Settings; /** Functions that are turned off; see features.ts. */ off: string[] }
export type Colour = "red" | "yellow" | "green" | "cyan" | "blue" | "magenta";
export interface Highlight { pattern: string; color: Colour; case: boolean }
export interface Command { name: string; text: string; enter: boolean; confirm: boolean; folder: string }
/** A kind of equipment and what suits it. */
export interface Equipment { id: string; name: string; prompt: string; pager: string; commands: string[]; marks: Highlight[] }
export interface NamedLayout { name: string; layout: string }
export interface KeyMap { key: string; menu: string; text: string }
export interface Left { what: string; count: number; items: { name: string; detail: string }[] }
export interface Template { id: string; name: string; session: Session }
export interface Preview { id: string; source: string; name: string; sessions: number; folders: number; existing: number; profiles: string[]; keys: string[]; columns: string[]; left: Left[] }
export interface Choices { where: string; inherit: boolean; folder: string; skipExisting: boolean; profiles: boolean; keys: boolean; columns: boolean }
export interface Entry { name: string; size: number; mode: string; perm: string; modified: number; dir: boolean; link: boolean }
export interface Listing { path: string; entries: Entry[]; total: number }
export interface Transfer { id: string; term: string; name: string; up: boolean; state: "waiting" | "running" | "done" | "failed" | "cancelled"; error: string; total: number; done: number; files: number; skipped: number; to: string; /** It can go on from where it stopped. */ resume: boolean }
export interface LockState { set: boolean; locked: boolean; minutes: number }
/** Terminal colours made or imported by the user; the bright ones are last. */
export interface OwnScheme { id: string; name: string; dark: boolean; background: string; foreground: string; cursor: string; selection: string; colours: string[] }
export interface Script { id: string; name: string; source: string }
export interface ScriptEvent { run: string; term: string; name: string; state: "running" | "done" | "failed" | "stopped"; line: string; error: string }
/** Files through the terminal itself. */
export interface Move { id: string; term: string; protocol: string; up: boolean; name: string; done: number; size: number; state: "running" | "done" | "failed" | "stopped"; error: string; saved: string[] | null; folder: string }
export interface NetAsk { tool: "ping" | "trace" | "ports" | "plot" | "mtr" | "speed"; host: string; family: string; count: number; size: number; whole: boolean; ports: string; through: string; /** seconds between, for plot and mtr */ every: number; names: boolean; /** whose networks, the most steps and how many times, for the same; 0 is as usual and until it is stopped */ as: boolean; hops: number; times: number; /** and the rest for speed */ port: number; way: "up" | "down" | "both"; seconds: number; streams: number; udp: boolean; mbits: number; begin: boolean }
/** What came of one packet. hop is 0 when only the host is asked; last is the step that is the host, or 0. */
export interface NetEcho { at: number; round: number; hop: number; last: number; from: string; ms: number; state: "answer" | "step" | "refused" | "lost"; /** what the packet had on it in an MPLS network */ mpls?: NetLabel[] | null }
export interface NetLabel { label: number; class: number; ttl: number }
/** What was looked up about an address: its name, or whose network it is in. */
export interface NetFound { address: string; name: string; as: number; owner: string }
export interface NetSpeed { back: boolean; second: number; bits: number; done: boolean; bytes: number; resent: number; lost: number; packets: number; jitter: number }
export interface UpdateState { state: "off" | "idle" | "checking" | "latest" | "available" | "fetching" | "ready" | "restarting"; version: string; notes: string; page: string; percent: number; error: string; cannot: string; admin: boolean }
export interface NetPort { port: number; name: string; state: "open" | "closed" | "silent" | "blocked" | "unreachable" | "failed"; ms: number }
export interface NetEvent { id: string; line: string; port: NetPort | null; echo: NetEcho | null; name: NetFound | null; speed: NetSpeed | null; end: boolean; error: string }
export interface CLIAnalysisFinding { id: string; vendor: string; platform: string; subsystem: string; messageId: string; eventClass: string; faultType: string; meaning: string; evidence: string; safeNextCheck: string; possibleCauses: string; confidence: string; sourceTitle: string; sourceUrl: string; line?: number }
export interface CLIAnalysisEvent { term: string; finding: CLIAnalysisFinding }
export interface DnsRecord { type: string; value: string; error: string }
export interface Subnet { address: string; network: string; mask: string; wildcard: string; broadcast: string; first: string; last: string; hosts: string; use: string; parts: string[]; total: string }
export interface PlannedSubnet { request: number; count: string; prefix: string }
export interface Mac { colons: string; dots: string; hyphens: string; link: string; group: boolean; local: boolean; known: string; number: number; maker: string; block: string }
export interface Owner { kind: "address" | "as" | "mac"; text: string; /** the name that was written */ asked: string; use: string; range: string; name: string; holder: string; country: string; abuse: string[]; changed: string; registry: string; mac: Mac | null }
export interface TftpEvent { id: string; peer: string; name: string; up: boolean; done: number; size: number; state: "running" | "done" | "failed" | "refused"; error: string }
export interface TftpState { on: boolean; settings: { folder: string; port: number; allow: string; write: boolean }; addresses: string[]; log: TftpEvent[] }
/** Saved configurations of equipment. */
export interface Device { device: string; name: string; host: string; count: number; at: number; seen: number }
export interface ConfigVersion { id: string; device: string; name: string; host: string; kind: string; at: number; seen: number; lines: number }
/** All that is sent to equipment, or why nothing can be. */
export interface ChangePlan { term: string; prompt: string; error: string; plan: { kind: string; name: string; before: string[]; lines: string[]; after: string[]; whole: boolean; maybe: string; save: string; byHand: boolean; risks: { line: number; why: "cut" | "lose" | "certificate" }[] } | null }
export interface ConfigChange { run: string; term: string; name: string; state: ScriptEvent["state"]; step: "waiting" | "before" | "sending" | "keeping" | "after"; error: string; total: number; lines: number; undone: boolean; said: string[]; before: ConfigVersion | null; after: ConfigVersion | null; same: boolean }
export interface DiffRow { op: " " | "-" | "+" | "@"; a: number; b: number; text: string }
export interface Difference { rows: DiffRow[]; added: number; removed: number; cut: boolean }
export interface ConfigHit { id: string; device: string; name: string; line: number; text: string; section: string }
export interface HostKey { host: string; type: string; fingerprint: string; /** Servers with it are refused. */ revoked: boolean }
export interface NewHost { host: string; keys: string[]; old: string[] }
/** A known_hosts file that has been read; nothing is trusted yet. */
export interface HostKeyImport { id: string; path: string; new: NewHost[]; more: number; changed: NewHost[]; same: number; refused: string[]; revoked: number; hidden: number; untried: number; skipped: number }
export interface Proxy { id: string; name: string; address: string; credentialId: string }
/** When to read which configurations; day 0 is Sunday. */
export interface Schedule { id: string; name: string; on: boolean; at: string; days: number[]; late: boolean; whole: boolean; folder: string; sessions: string[]; since: number; tries: number; wait: number }
export interface ScheduleResult { session: string; name: string; state: "first" | "changed" | "same" | "failed"; error: string; away: boolean }
export interface ScheduleRun { due: number; started: number; ended: number; missed: boolean; error: string; results: ScheduleResult[] }
export interface ScheduleState extends Schedule { names: Record<string, string>; next: number; running: boolean; done: number; total: number; again: number; last: ScheduleRun | null }
export interface ScheduleEnd { name: string; changed: number; failed: number; same: number; error: string }
/** direct: a report can be sent without the browser and an account. */
export interface ReportState { direct: boolean; version: string; system: string }
export interface Info { version: string; os: string; arch: string; dataDir: string; logDir: string; language: Lang; shells: { id: string; name: string }[]; noUpdate: string }
/** What is needed before the data can be opened: "", "place", "drive", "key", or "repair" when it is there but does not open. */
export interface SetupState { need: string; dir: string; standard: string; language: string; fixed: boolean; problem: string }
export interface SetupResult { need: string; action: string }
export interface PlaceChoice { dir: string; data: boolean; error: string }
export interface DataState { dir: string; standard: string; fixed: boolean; cloud: string; encrypted: boolean; next: string; old: string; failed: string; ready: number; kept: { name: string; dir: string; at: number }[]; restored: Restored | null }
/** What uses a profile: the first ones, and how many there are. */
export interface Uses { items: { kind: "session" | "folder" | "proxy" | "source"; name: string }[]; count: number }
/** A backup that was chosen. password: it must be typed. */
export interface BackupInfo { name: string; at: number; encrypted: boolean; password: boolean }
export interface Restored { at: number; kept: string; empty: boolean; sync: boolean; failed: string; /** Something would have opened or run by itself, and does not any more. */ quiet?: boolean; /** Sessions and folders that start a program on this computer to connect. */ programs?: number; /** Sessions that were allowed old encryption, and are not any more. */ legacy?: number }
export interface Place { kind: string; name: string; path: string }
export interface SyncState { on: boolean; dir: string; kind: string; busy: boolean; last: number; error: string; skipped: string[]; others: { name: string; at: number }[]; missing: { name: string; what: string }[]; damaged?: boolean;
  /** Without a cloud program; see near.tsx. */ direct: boolean; /** Of this computer. */ name: string; addresses: string[]; /** That others reach it at; 0 is closed. */ port: number; computers: SyncComputer[]; offer: { code: string; until: number } | null; /** Who came by the last code, or why nobody did. */ met: string; metError: string }
export interface SyncComputer { id: string; name: string; at: number; seen: number; away: boolean; refused: boolean; /** Typed here. */ address: string; /** Where it was last reached. */ via: string }

const bind = (service: string) => <T>(method: string, ...args: unknown[]): Promise<T> =>
  Call.ByName(`github.com/geekterm/geekterm/internal/app.${service}.${method}`, ...args) as unknown as Promise<T>;
const s = bind("SessionService");
const c = bind("CredentialService");
const y = bind("SystemService");
const w = bind("WorkspaceService");
const f = bind("FileService");
const k = bind("KeyService");
const r = bind("ScriptService");
const g = bind("ConfigService");
const n = bind("InventoryService");
const m = bind("ModemService");
const d = bind("TftpService");
const e = bind("NetService");
const no = bind("NoticeService");
const up = bind("UpdateService");
const rep = bind("ReportService");
const su = bind("SetupService");
const da = bind("DataService");
const sy = bind("SyncService");

export const api = {
  setup: () => su<SetupState>("State"),
  setupPick: () => su<PlaceChoice | null>("Pick"),
  setupUse: (dir: string) => su<SetupResult>("Use", dir),
  setupAgain: () => su<SetupResult>("Again"),
  setupUnlock: (password: string) => su<SetupResult>("Unlock", password),
  setupPickBackup: () => su<BackupInfo | null>("PickBackup"),
  setupRestore: (password: string) => su<SetupResult>("Restore", password),
  setupEmpty: () => su<SetupResult>("Empty"),
  data: () => da<DataState>("State"),
  pickBackup: () => da<BackupInfo | null>("PickBackup"),
  restore: (lock: string, password: string) => da<void>("Restore", lock, password),
  cancelRestore: () => da<void>("CancelRestore"),
  restoreSeen: () => da<void>("RestoreSeen"),
  deleteKept: (name: string) => da<void>("DeleteKept", name),
  dataPick: () => da<PlaceChoice | null>("Pick"),
  moveData: (dir: string) => da<void>("Move", dir),
  deleteOldData: () => da<void>("DeleteOld"),
  encryptData: (password: string) => da<void>("Encrypt", password),
  decryptData: (password: string) => da<void>("Decrypt", password),
  dataPassword: (now: string, next: string) => da<void>("Password", now, next),
  welcome: () => da<boolean>("Welcome"),
  welcomeSeen: () => da<void>("WelcomeSeen"),
  sync: () => sy<SyncState>("State").then((x) => ({ ...x, skipped: x.skipped ?? [], others: x.others ?? [], missing: x.missing ?? [], addresses: x.addresses ?? [], computers: x.computers ?? [] })),
  syncPlaces: () => sy<Place[] | null>("Places"),
  syncPick: () => sy<string>("Pick"),
  syncLook: (dir: string) => sy<boolean>("Look", dir),
  /** Moves files that nobody has the password for. Gives the folder they are in now. */
  syncSetAside: (dir: string) => sy<string>("SetAside", dir),
  syncStart: (dir: string, password: string, join: boolean) => sy<void>("Start", dir, password, join),
  syncNow: () => sy<void>("Now"),
  syncOffer: () => sy<{ code: string; until: number }>("Offer"),
  syncWithdraw: () => sy<void>("Withdraw"),
  syncFind: () => sy<{ name: string; address: string }[] | null>("Find").then((l) => l ?? []),
  syncConnect: (address: string, code: string) => sy<void>("Connect", address, code),
  syncRemove: (id: string) => sy<void>("Remove", id),
  syncReach: (id: string, address: string) => sy<void>("Reach", id, address),
  syncRemake: () => sy<void>("Remake"),
  syncPassword: (password: string) => sy<void>("Password", password),
  syncStop: (all: boolean) => sy<void>("Stop", all),

  tree: () => s<Tree>("Tree"),
  children: (folder: string, offset: number, limit: number) => s<Item[]>("Children", folder, offset, limit),
  search: (q: string) => s<Item[]>("Search", q),
  session: (id: string) => s<Session>("Get", id),
  knowPrompt: (id: string, name: string) => s<void>("KnowPrompt", id, name),
  inherited: (folder: string) => s<Effective>("Inherited", folder),
  saveSession: (x: Session) => s<Session>("Save", x),
  deleteSessions: (ids: string[]) => s<void>("Delete", ids),
  moveSessions: (ids: string[], folder: string) => s<void>("Move", ids, folder),
  editSessions: (x: Change) => s<void>("Edit", x),
  below: (folder: string) => s<Item[]>("Below", folder),
  saveFolder: (f: Folder) => s<Folder>("SaveFolder", f),
  deleteFolder: (id: string) => s<void>("DeleteFolder", id),
  readImport: (from: "file" | "folder" | "openssh" | "putty") => s<Preview | null>("ReadImport", from),
  import: (id: string, c: Choices) => s<number>("Import", id, c),
  export: (folder: string, table: boolean) => s<string>("Export", folder, table),

  profiles: () => c<Profile[]>("List"),
  saveProfile: (p: Profile) => c<Profile>("Save", p),
  profileUses: (id: string) => c<Uses>("Uses", id),
  deleteProfile: (id: string) => c<void>("Delete", id),
  storeInKeychain: (v: string) => c<string>("StoreInKeychain", v),
  discardFromKeychain: (refs: string[]) => c<void>("DiscardFromKeychain", refs),
  scripts: () => r<Script[]>("List"),
  saveScript: (x: Script, before: string) => r<Script>("Save", x, before),
  deleteScript: (id: string) => r<void>("Delete", id),
  showScriptFiles: () => r<void>("ShowFiles"),
  startScript: (id: string, terms: string[]) => r<Record<string, string>>("Start", id, terms),
  stopScripts: (runs: string[]) => r<void>("Stop", runs),
  recordScript: (term: string) => r<void>("Record", term),
  stopRecording: (term: string) => r<string>("StopRecording", term),
  equipment: () => g<Equipment[]>("Kinds"),
  takeConfigs: (terms: string[]) => g<Record<string, string>>("Take", terms),
  planChange: (terms: string[], text: string) => g<ChangePlan[]>("PlanChange", terms, text),
  sendChange: (to: { term: string; kind: string; prompt: string }[], text: string, keep: boolean, risky: boolean) => g<Record<string, string>>("SendChange", to, text, keep, risky),
  stopConfigs: (runs: string[]) => g<void>("Stop", runs),
  devices: () => g<Device[]>("Devices"),
  configVersions: (device: string) => g<ConfigVersion[]>("Versions", device),
  configText: (id: string) => g<string>("Text", id),
  compareConfigs: (a: string, b: string) => g<Difference>("Compare", a, b),
  findInConfigs: (text: string) => g<{ hits: ConfigHit[]; skipped: string[] }>("Find", text),
  deleteConfigs: (ids: string[]) => g<void>("Delete", ids),
  exportConfig: (id: string) => g<string>("Export", id),
  schedules: () => g<ScheduleState[]>("Schedules"),
  saveSchedule: (x: Schedule, before: Schedule) => g<void>("SaveSchedule", x, before),
  deleteSchedule: (id: string) => g<void>("DeleteSchedule", id),
  runSchedule: (id: string) => g<void>("RunSchedule", id),
  stopSchedule: (id: string) => g<void>("StopSchedule", id),
  sshKeys: () => k<KeyInfo[]>("List"),
  agentKeys: (agent: "system" | "1password") => k<AgentKey[]>("InAgent", agent),
  openKey: () => k<KeyInfo | null>("Open"),
  makeKey: (kind: string, comment: string, pass: string) => k<KeyInfo | null>("Generate", kind, comment, pass),
  convertKey: (id: string, pass: string, comment: string, newPass: string) => k<KeyInfo | null>("Convert", id, pass, comment, newPass),
  keyToAgent: (id: string, pass: string, hours: number) => k<void>("AddToAgent", id, pass, hours),
  installKey: (id: string, term: string, sessionId: string, target: KeyTarget) => k<KeyInstallResult>("Install", id, term, sessionId, target),
  keyTarget: (term: string) => k<KeyTarget>("Target", term),
  secretSearch: (scheme: string, place: string, q: string) => c<OPEntry[]>("Search", scheme, place, q),
  secretFields: (scheme: string, place: string, id: string) => c<OPField[]>("Fields", scheme, place, id),
  unlock: (scheme: string, place: string, password: string) => c<void>("Unlock", scheme, place, password),
  pickKeePass: (place: string, key: boolean) => c<string>("PickKeePass", place, key),
  opInstalled: () => c<boolean>("OPInstalled"),
  opVaults: () => c<OPEntry[]>("OPVaults"),
  opItems: (v: string) => c<OPEntry[]>("OPItems", v),
  opFields: (v: string, i: string) => c<OPField[]>("OPFields", v, i),

  files: (term: string, dir: string, order: string, find: string) => f<Listing>("List", term, dir, order, find),
  makeFolder: (term: string, dir: string, name: string) => f<void>("Mkdir", term, dir, name),
  renameFile: (term: string, dir: string, from: string, to: string) => f<void>("Rename", term, dir, from, to),
  permissions: (term: string, dir: string, name: string, mode: number) => f<void>("Chmod", term, dir, name, mode),
  deleteFiles: (term: string, dir: string, names: string[]) => f<void>("Delete", term, dir, names),
  download: (term: string, dir: string, names: string[]) => f<boolean>("Download", term, dir, names),
  chooseFiles: (folder: boolean) => f<string>("Choose", folder),
  compareFiles: (term: string, dir: string, pick: string) => f<{ names: string[]; inUse: string[]; within?: boolean }>("Compare", term, dir, pick),
  upload: (term: string, dir: string, pick: string, replace: boolean) => f<void>("Upload", term, dir, pick, replace),
  uploadNew: (term: string, dir: string, pick: string) => f<void>("UploadNew", term, dir, pick),
  /** Opens the folder on this computer where a download was saved. */
  showTransfer: (id: string) => f<void>("Show", id),
  getScp: (term: string, from: string[]) => f<boolean>("GetSCP", term, from),
  putScp: (term: string, to: string) => f<boolean>("PutSCP", term, to),
  transfers: (term: string) => f<Transfer[]>("Transfers", term),
  cancelTransfer: (id: string) => f<void>("Cancel", id),
  resumeTransfer: (term: string, id: string) => f<void>("Resume", term, id),
  clearTransfers: (term: string) => f<void>("Clear", term),

  sendMove: (term: string, protocol: string) => m<boolean>("Send", term, protocol),
  receiveMove: (term: string, protocol: string, name: string) => m<boolean>("Receive", term, protocol, name),
  stopMove: (id: string) => m<void>("Stop", id),
  showMove: (id: string) => m<void>("Show", id),
  refuseMove: (term: string) => m<void>("Refuse", term),
  textFile: () => m<{ name: string; text: string } | null>("Text"),
  update: () => up<UpdateState>("State"),
  report: () => rep<ReportState>("State"),
  sendReport: (title: string, text: string) => rep<string>("Send", title, text),
  browseReport: (title: string, text: string) => rep<void>("Browser", title, text),
  checkUpdate: () => up<void>("Check"),
  fetchUpdate: () => up<void>("Fetch"),
  cancelUpdate: () => up<void>("Cancel"),
  restartUpdate: () => up<void>("Restart"),
  startNet: (id: string, x: NetAsk) => e<void>("Start", id, x),
  stopNet: (id: string) => e<void>("Stop", id),
  checkCli: (text: string) => e<CLIAnalysisFinding[]>("CheckCLI", text),
  cliAnalysis: (term: string, action: "enable" | "pause" | "resume" | "clear" | "disable") => e<void>("CLIAnalysis", term, action),
  lookup: (name: string, kind: string, server: string, through: string) => e<DnsRecord[]>("Lookup", name, kind, server, through),
  subnet: (text: string, split: number) => e<Subnet>("Subnet", text, split),
  planSubnets: (network: string, counts: string) => e<PlannedSubnet[]>("PlanSubnets", network, counts),
  tell: (what: string) => no<void>("Tell", what),
  owner: (text: string) => e<Owner>("Owner", text),
  makers: () => e<string>("Makers"),
  fetchMakers: () => e<string>("FetchMakers"),
  tftp: () => d<TftpState>("State"),
  tftpFolder: () => d<string>("Folder"),
  startTftp: (port: number, allow: string, write: boolean) => d<void>("Start", port, allow, write),
  stopTftp: () => d<void>("Stop"),

  info: () => y<Info>("Info"),
  showFolder: (what: "logs" | "data" | "scripts") => y<void>("ShowFolder", what),
  /** Closes the password managers and forgets what was typed. */
  forget: () => y<void>("Forget"),
  newWindow: () => w<void>("Open"),
  preferences: () => y<Preferences>("Preferences"),
  /** Saves only what is given; the rest stays as it was last saved. */
  changePreferences: (p: Partial<Preferences>) => y<void>("ChangePreferences", p),
  defaultPreferences: () => y<Preferences>("DefaultPreferences"),
  pickLogDir: () => y<string>("PickLogDir"),
  lockState: () => y<LockState>("LockState"),
  /** The line that starts GeekTerm without the lock, for this computer. */
  forgetLock: () => y<string>("ForgetLockLine"),
  lockNow: () => y<void>("LockNow"),
  openLock: (password: string) => y<void>("Unlock", password),
  active: () => y<void>("Active"),
  /** An empty new password keeps the one in use. */
  setLock: (now: string, next: string, minutes: number) => y<void>("SetLock", now, next, minutes),
  removeLock: (now: string) => y<void>("RemoveLock", now),
  schemes: () => y<OwnScheme[]>("Schemes"),
  saveScheme: (s: OwnScheme) => y<void>("SaveScheme", s),
  deleteScheme: (id: string) => y<void>("DeleteScheme", id),
  importSchemes: () => y<string[]>("ImportSchemes"),
  exportScheme: (id: string) => y<string>("ExportScheme", id),
  commands: () => y<Command[]>("Commands"),
  saveCommands: (c: Command[]) => y<void>("SaveCommands", c),
  layouts: () => y<NamedLayout[]>("Layouts"),
  keepLayout: (l: NamedLayout, replace: boolean) => y<void>("SaveLayout", l, replace),
  deleteLayout: (name: string) => y<void>("DeleteLayout", name),
  keys: () => y<KeyMap[]>("Keys"),
  saveKeys: (l: KeyMap[], before: KeyMap[]) => y<void>("SaveKeys", l, before),
  scratchpad: () => y<string>("Scratchpad"),
  saveScratchpad: (text: string) => y<void>("SaveScratchpad", text),
  serialPorts: () => y<string[]>("SerialPorts"),
  hostKeys: () => y<HostKey[]>("HostKeys"),
  forgetHostKey: (h: HostKey) => y<void>("ForgetHostKey", h),
  exportHostKeys: () => y<string>("ExportHostKeys"),
  readHostKeys: () => y<HostKeyImport | null>("ReadHostKeys"),
  importHostKeys: (id: string, replace: string[]) => y<number>("ImportHostKeys", id, replace),
  inventories: () => n<Inventory[]>("List"),
  saveInventory: (x: Inventory, before: Inventory, follow = false) => n<Inventory>("Save", x, before, follow),
  deleteInventory: (id: string) => n<void>("Delete", id),
  fetchInventory: (id: string, master: string) => n<InventoryPreview>("Fetch", id, master),
  importInventory: (id: string, c: { add: string[]; change: string[]; plain: boolean }) => n<number>("Import", id, c),
  templates: () => y<Template[]>("Templates"),
  saveTemplate: (x: Template) => y<void>("SaveTemplate", x),
  deleteTemplate: (id: string) => y<void>("DeleteTemplate", id),
  proxies: () => y<Proxy[]>("Proxies"),
  /** before is what the window began with. */
  saveProxy: (p: Proxy, before: Proxy) => y<Proxy>("SaveProxy", p, before),
  deleteProxy: (id: string) => y<void>("DeleteProxy", id),
  openURL: (u: string) => y<void>("OpenURL", u),
  pickKeyFile: () => y<string>("PickKeyFile"),
  startup: () => y<Item[]>("Startup"),
  setStartup: (ids: string[], on: boolean) => y<void>("SetStartup", ids, on),
  moveStartup: (id: string, down: boolean) => y<void>("MoveStartup", id, down),
  /** The tabs of the last run, and the sessions to connect at the start. */
  takeLayout: () => w<{ layout: string; sessions: Item[]; error: string; parcel: string }>("Take"),
  /** What the window shows, for its title and the other windows. */
  nameWindow: (name: string) => w<void>("Name", name),
  otherWindows: () => w<{ id: number; name: string }[]>("Others"),
  /** What is under a place outside this window: a window or 0, and where it is on the screen. */
  under: (x: number, y: number) => w<{ window: number; spot: { x: number; y: number } }>("Under", x, y, innerWidth, innerHeight),
  /** Passes terminals on to a window, or to a new one when it is 0. */
  give: (to: number, at: { x: number; y: number } | null, parcel: string) => w<void>("Give", to, at, parcel),
  saveLayout: (json: string) => w<void>("Save", json),
  backup: () => y<string>("Backup"),
};

/** Wails wraps Go errors as JSON; show only the message. */
export function message(e: unknown): string {
  const m = e instanceof Error ? e.message : String(e);
  try {
    const j = JSON.parse(m);
    if (typeof j?.message === "string") return terr(j.message);
  } catch { /* plain text */ }
  return terr(m);
}
