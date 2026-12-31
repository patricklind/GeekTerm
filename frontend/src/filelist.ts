// What the file panel works out, without a server or a page.

/** Where something was in a list that has been read again: at the same name, or else at the same place. */
export function placeIn(before: string[], after: string[], at: number): number {
  const i = after.indexOf(before[at]);
  return i >= 0 ? i : Math.max(0, Math.min(at, after.length - 1));
}

/** Read, write and run, as they are in a digit of the permissions. */
export const BITS = [4, 2, 1] as const;
const digit = (perm: string, i: number) => (/^[0-7]$/.test(perm[i] ?? "") ? Number(perm[i]) : 0);
/** Whether the owner (0), the group (1) or the rest (2) has a permission. */
export const allows = (perm: string, who: number, bit: number) => (digit(perm, who) & bit) > 0;
/** The three digits with one permission given or taken. */
export const allow = (perm: string, who: number, bit: number, on: boolean) =>
  [0, 1, 2].map((i) => { const n = digit(perm, i); return i !== who ? n : on ? n | bit : n & ~bit; }).join("");
