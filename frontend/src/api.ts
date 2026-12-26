// Typed access to the Go services. Calls travel over the web view's own
// scheme handler; no port is opened.
import { Call } from "@wailsio/runtime";
import { terr } from "./i18n";

export interface Settings {
  username?: string;
  port?: number;
  credentialId?: string;
  jumpHostId?: string;
  keepaliveSec?: number;
  connectTimeoutSec?: number;
  termType?: string;
  logEnabled?: boolean;
  agentForwarding?: boolean;
  legacyAlgorithms?: boolean;
  allowPlaintext?: boolean;
  forwards?: string[];
  proxy?: string;
  proxyCredentialId?: string;
  proxyCommand?: string;
  serial?: Serial;
}
export interface Serial { baud?: number; dataBits?: number; parity?: string; stopBits?: string }
export interface Folder { id: string; parentId: string; name: string; settings: Settings; sessionCount: number }
export interface Item { id: string; folderId: string; name: string; host: string; protocol: string; favorite: boolean }
export interface Session extends Item { description: string; tags: string[]; meta: Record<string, string>; settings: Settings }
export interface Effective extends Required<Omit<Settings, "forwards" | "serial">> { origin: Record<string, string> }
export interface Tree { folders: Folder[]; rootCount: number; favorites: Item[]; recent: Item[] }
export interface Profile {
  id: string; name: string; username: string; usernameRef: string; passwordRef: string; otpRef: string;
  keyPath: string; passphraseRef: string; agentSocket: string;
}
export interface OPEntry { id: string; label: string; info: string }
export interface OPField { label: string; purpose: string; type: string; ref: string }
export interface Preferences { theme: "system" | "dark" | "light"; language: "da" | "en"; fontFamily: string; fontSize: number; scrollback: number; copySelect: boolean; screenReader: boolean; commandBar: boolean; highlight: boolean; highlights: Highlight[]; reconnect: boolean; restore: "off" | "tabs" | "connect" }
export type Colour = "red" | "yellow" | "green" | "cyan" | "blue" | "magenta";
export interface Highlight { pattern: string; color: Colour; case: boolean }
export interface Command { name: string; text: string; enter: boolean; confirm: boolean }
export interface Left { what: string; count: number; items: { name: string; detail: string }[] }
export interface Preview { id: string; source: string; name: string; sessions: number; folders: number; existing: number; profiles: string[]; keys: string[]; columns: string[]; left: Left[] }
export interface Choices { folder: string; skipExisting: boolean; profiles: boolean; keys: boolean; columns: boolean }
export interface HostKey { host: string; type: string; fingerprint: string }
export interface Info { version: string; os: string; arch: string; dataDir: string }

const bind = (service: string) => <T>(method: string, ...args: unknown[]): Promise<T> =>
  Call.ByName(`github.com/geekterm/geekterm/internal/app.${service}.${method}`, ...args) as unknown as Promise<T>;
const s = bind("SessionService");
const c = bind("CredentialService");
const y = bind("SystemService");
const w = bind("WorkspaceService");

export const api = {
  tree: () => s<Tree>("Tree"),
  children: (folder: string, offset: number, limit: number) => s<Item[]>("Children", folder, offset, limit),
  search: (q: string) => s<Item[]>("Search", q),
  session: (id: string) => s<Session>("Get", id),
  inherited: (folder: string) => s<Effective>("Inherited", folder),
  saveSession: (x: Session) => s<Session>("Save", x),
  deleteSessions: (ids: string[]) => s<void>("Delete", ids),
  moveSessions: (ids: string[], folder: string) => s<void>("Move", ids, folder),
  cloneSession: (id: string) => s<Session>("Clone", id),
  saveFolder: (f: Folder) => s<Folder>("SaveFolder", f),
  deleteFolder: (id: string) => s<void>("DeleteFolder", id),
  readImport: (openSSH: boolean) => s<Preview | null>("ReadImport", openSSH),
  import: (id: string, c: Choices) => s<number>("Import", id, c),
  export: (folder: string) => s<string>("Export", folder),

  profiles: () => c<Profile[]>("List"),
  saveProfile: (p: Profile) => c<Profile>("Save", p),
  deleteProfile: (id: string) => c<void>("Delete", id),
  storeInKeychain: (v: string) => c<string>("StoreInKeychain", v),
  opInstalled: () => c<boolean>("OPInstalled"),
  opVaults: () => c<OPEntry[]>("OPVaults"),
  opItems: (v: string) => c<OPEntry[]>("OPItems", v),
  opFields: (v: string, i: string) => c<OPField[]>("OPFields", v, i),

  info: () => y<Info>("Info"),
  preferences: () => y<Preferences>("Preferences"),
  savePreferences: (p: Preferences) => y<void>("SavePreferences", p),
  commands: () => y<Command[]>("Commands"),
  saveCommands: (c: Command[]) => y<void>("SaveCommands", c),
  serialPorts: () => y<string[]>("SerialPorts"),
  hostKeys: () => y<HostKey[]>("HostKeys"),
  forgetHostKey: (h: string) => y<void>("ForgetHostKey", h),
  openURL: (u: string) => y<void>("OpenURL", u),
  pickKeyFile: () => y<string>("PickKeyFile"),
  takeLayout: () => w<string>("Take"),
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
