// Whether a terminal marked as production is on the equipment it is meant for.
// The core finds the name in the prompt; see internal/terminal/device.go.

/** What is added to the name of a device for one of its parts. */
const PART = /-(re[01]|stby|standby|sdby|sp|dfc\d+)$/;
/** What people add to the name of a session for the way in. In a prompt it is another device. */
const WAY = /[-_\s]+(console|con|mgmt|oob|ssh|telnet|serial)$/i;
const plain = (s: string) => s.trim().toLowerCase().replace(/[_\s]+/g, "-").replace(PART, "");

/** The same device, with or without the domain. */
export function sameDevice(a: string, b: string): boolean {
  const [x, y] = [plain(a), plain(b)];
  return !!x && !!y && (x === y || x.startsWith(`${y}.`) || y.startsWith(`${x}.`));
}
/** As sameDevice, for what a person has written. */
const means = (written: string, device: string) => sameDevice(written, device) || sameDevice(written.trim().replace(WAY, ""), device);
const words = (title: string) => title.split(/[\s()[\]{},;:/|@]+/).filter(Boolean);
/** Whether the name of a session says which device it is. */
export const named = (title: string, device: string) => means(title, device) || words(title).some((w) => means(w, device));
/** sw1, fw-aarhus and "SW1 - Floor 2" have the name of equipment; "Core in Aarhus", 10.0.0.1 and Firewall do not. */
const likeDevice = (title: string) => !/^[\da-f]*:[\da-f:.]*$/i.test(title.trim()) && ((/^[a-z][\w.-]*$/i.test(title.trim()) && /[\d_-]/.test(title)) || words(title).some((w) => /^[a-z]{2}[\w.-]*\d/i.test(w)));

/** R1 and R2, or "Core Aarhus 1" and core-aarhus-2: two of a kind, so the name of the session did say which. */
const sibling = (title: string, device: string) => {
  const bare = (s: string) => plain(s).split(".")[0].replace(/\d+/g, "");
  return [title, ...words(title)].some((w) => /\d/.test(w) && /[a-z]/.test(bare(w)) && bare(w) === bare(device));
};

export interface Names { /** Of the session. */ title: string; /** What its equipment is known to call itself. */ known: string[]; /** The one this connection was on when it was right. */ home: string; /** In the prompt now. */ now: string; /** All that was in [sw1-Vlanif10], when now is a guess from there. */ raw?: string }
/**
 * "first" is a name to remember, as the session does not say what it should be.
 * "other" is another device than the session is for, and "moved" is another than
 * the connection was on before.
 */
export type Met = "" | "same" | "first" | "other" | "moved";
export function meet({ title, known, home, now, raw }: Names): Met {
  if (!now) return "";
  if (raw) {
    // Only a name that cannot be the right one counts, and none is remembered by itself.
    const parts = raw.split("-"), met = [now, ...parts.map((_, i) => parts.slice(0, i + 1).join("-"))].map((n) => meet({ title, known, home, now: n }));
    return met.every((m) => m === "other" || m === "moved") ? met[0] : "";
  }
  if (named(title, now) || known.some((k) => sameDevice(k, now))) return "same";
  if (home) return sameDevice(home, now) ? "same" : "moved";
  return known.length || likeDevice(title) || sibling(title, now) ? "other" : "first";
}

/** What to note when the terminal is where it should be, or nothing when it is noted already. */
export const atHome = (met: Met, { now, home, hushed }: { now: string; home: string; hushed: string }) => ((met === "same" || met === "first") && (home !== now || hushed) ? { home: now, hushed: "" } : undefined);
