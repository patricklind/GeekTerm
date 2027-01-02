import { locale, t } from "./i18n";

/** When something was, in words. */
export const ago = (at: number) => {
  const s = (Date.now() - at) / 1000;
  if (s > -60 && s < 90) return t("just now");
  if (s > 0 && s < 5400) return t("{n} minutes ago", { n: Math.round(s / 60) });
  return new Date(at).toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" });
};
