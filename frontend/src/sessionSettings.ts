import type { Effective, Preferences, Settings } from "./api";

export const terminalPreferenceKeys = ["fontFamily", "fontSize", "scrollback", "screenReader", "lineHeight", "letterSpacing", "cursorStyle", "cursorBlink", "boldBright", "contrast", "bell", "activity", "scrollSpeed", "fastScroll", "typeScrolls", "keepErased", "separators", "rightClick", "middlePaste", "confirmPaste", "copySelect", "linkClick", "forceSelect", "reconnect", "retries", "optionMeta"] as const;

/** Resolve session then folder settings over the current global preferences. */
export function withTerminalSettings(global: Preferences, local: Settings | null, inherited: Effective | null): Preferences {
  if (!local || !inherited) return global;
  const out: Record<string, unknown> = { ...global };
  for (const key of terminalPreferenceKeys) {
    const own = local[key];
    const folder = inherited.origin[key] !== "settings" ? inherited[key] : undefined;
    if (own !== undefined) out[key] = own;
    else if (folder !== undefined) out[key] = folder;
  }
  return out as unknown as Preferences;
}

/** A nil pointer value removes a local override and resumes inheritance. */
export function resetTerminalOverride<K extends typeof terminalPreferenceKeys[number]>(key: K): Pick<Settings, K> {
  return { [key]: undefined } as Pick<Settings, K>;
}
