// The functions that can be turned off in the settings. The core has the same
// list, in internal/app/features.go, and refuses what is off; this only decides
// what is shown.
export const FUNCTIONS = ["files", "modem", "tftp", "commands", "scripts", "configs", "schedules", "network", "diagnose", "inventory", "scratchpad"] as const;
export type Fn = (typeof FUNCTIONS)[number];

/** Those that are of no use without another. */
export const NEEDS: Partial<Record<Fn, Fn>> = { schedules: "configs", diagnose: "network" };

export const NAMES: Record<Fn, string> = {
  files: "Files (SFTP and SCP)", modem: "File through the terminal", tftp: "TFTP server", commands: "Saved commands", scripts: "Scripts", configs: "Configurations",
  schedules: "Scheduled reading", network: "Network tools", diagnose: "Diagnose", inventory: "Equipment from servers and labs", scratchpad: "Scratchpad",
};

export const isOff = (list: readonly string[], f: Fn): boolean => list.includes(f) || (!!NEEDS[f] && list.includes(NEEDS[f]!));

let off: readonly string[] = [];
export const setOff = (list: readonly string[]) => { off = list; };

/** Whether a function is on. */
export const has = (f: Fn): boolean => !isOff(off, f);

/** The function a menu choice belongs to, if it is one that is off. Choices are named after their function. */
export const offFor = (action: string): Fn | null => { const f = action === "show-scripts" ? "scripts" : action === "measure" ? "network" : FUNCTIONS.find((x) => x === action); return f && !has(f) ? f : null; };

/** The list as it is now, with what was changed here since it was first seen. */
export const mergeOff = (now: readonly string[], was: readonly string[], mine: readonly string[]): string[] =>
  [...now.filter((x) => mine.includes(x) || !was.includes(x)), ...mine.filter((x) => !was.includes(x) && !now.includes(x))];
