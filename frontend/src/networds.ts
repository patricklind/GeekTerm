// The network tools in plain words: what a person may have pasted, and what a
// result means. Nothing here reads the summary of ping, as that is in the
// language of the system.
import type { NetPort as Port } from "./api";
import { t } from "./i18n";
import { pingTime } from "./logic";

/** The name or address in a pasted web address or host:port, and the port if one was written. */
export function typedHost(text: string): { host: string; port: string } {
  let s = text.trim().replace(/^[a-z][a-z\d+.-]*:\/\//i, "").replace(/[/?#].*$/, "");
  s = s.slice(s.lastIndexOf("@") + 1);
  const m = /^\[([^\]]*)\](?::(\d{1,5}))?$/.exec(s) ?? /^([^:]*):(\d{1,5})?$/.exec(s); // more colons are an IPv6 address
  return m ? { host: m[1], port: m[2] ?? "" } : { host: s, port: "" };
}

/** For DNS, where a name can have a slash, as in 0/25.2.0.192.in-addr.arpa. */
export const typedName = (text: string) => (/^[a-z][a-z\d+.-]*:\/\//i.test(text.trim()) || !/\.arpa\.?$/i.test(text.trim()) ? typedHost(text).host : text.trim());

/** For the owner, where a network, an AS number and a MAC address keep what they have. */
export function typedOwner(text: string): string {
  const s = text.trim(), { host } = typedHost(s);
  if (/^[a-z][a-z\d+.-]*:\/\//i.test(s) || /^[\d.]+:\d+$/.test(s) || /\.[a-z][a-z\d-]*\.?$/i.test(host) && !/^[\da-f]{4}(\.[\da-f]{1,4})+$/i.test(host)) return host;
  return s;
}

/** Only one IPv4 address was written, so nothing is known of the network it is in. */
export const lacksSize = (text: string) => /^\s*\d{1,3}(\.\d{1,3}){3}\s*$/.test(text);

/** A port from a pasted address is checked together with the others. */
export const withPort = (ports: string, port: string) => (!port || ports.split(/[\s,;]+/).includes(port) ? ports : [ports.trim(), port].filter(Boolean).join(", "));

/** Small packets have no room for a time, so the answer is known by the rest of the line. */
export const answered = (line: string) => !!pingTime(line) || /\b(ttl|hlim)=\d/i.test(line);

/** What a ping was asked to do; count is 0 when it was stopped or had no end. */
export interface Ran { host: string; count: number; early: boolean }

/** early: it was stopped before silence could mean anything. */
export function pingWords(lines: string[], { host, count, early }: Ran): string[] {
  const n = lines.filter(answered).length;
  if (!lines.length || !n && early) return [];
  if (!n) return [t("No answer. It may be off, or it may ignore ping, as many devices do. Try Ports.")];
  if (n < count) return [t("{host} answers, but only {n} of {count} times. The connection loses some of what is sent.", { host, n, count })];
  return [t("{host} answers. The connection to it works.", { host })];
}

export const routeWords = () => [t("Each line is one step on the way. * means that the step did not answer, which is common. If the last lines are all *, the route stops there or the rest does not answer.")];

/** One line for each kind of answer that came. */
export function portWords(states: Port["state"][]): string[] {
  const all: [Port["state"], string][] = [
    ["open", t("Open port: a program answers.")],
    ["closed", t("Closed: the device answers, but no program uses the port.")],
    ["silent", t("No answer: a firewall may stop it, or the device is off.")],
    ["blocked", t("Blocked: the connection was not allowed out from where the check is made.")],
    ["unreachable", t("Cannot be reached: there is no way to the device. Check the address, the network and the VPN.")],
    ["failed", t("No connection: the server could not connect, and did not say why.")],
  ];
  return all.filter(([k]) => states.includes(k)).map(([, x]) => x);
}

/** Words that people look for, by menu action. Used by the palette and the search in Settings. */
export const searchWords = (): Record<string, string> => ({
  network: t("ping traceroute route port scan DNS lookup subnet mask IP address MAC owner whois"),
  "key-map": t("shortcut hotkey keyboard"),
  backup: t("backup copy save database"),
  sync: t("sync cloud share"),
  theme: t("dark mode light mode night"),
  highlight: t("colour colours words"),
  report: t("error problem help support feedback"),
  hostkeys: t("fingerprint known hosts trust"),
  credentials: t("password login user name"),
  keys: t("private key public key"),
  settings: `${t("preferences options")} ${t("Theme")} ${t("dark mode light mode night")} ${t("Language")}`,
  update: t("upgrade new version"),
  data: t("encrypt encryption move folder"),
  "lock-setup": t("lock password screen"),
  forget: t("lock passwords clear"),
});
