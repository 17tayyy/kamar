import { locale } from "./i18n";

const relative = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
const day = new Intl.DateTimeFormat(locale, { weekday: "short", day: "numeric", month: "short" });
const time = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" });
const full = new Intl.DateTimeFormat(locale, { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });

// ago says how long ago or from now a time is, in words.
export function ago(when?: string): string {
  if (!when) return "";
  const s = (new Date(when).getTime() - Date.now()) / 1000;
  const a = Math.abs(s);
  if (a < 45) return relative.format(Math.round(s), "second");
  if (a < 2700) return relative.format(Math.round(s / 60), "minute");
  if (a < 64800) return relative.format(Math.round(s / 3600), "hour");
  if (a < 30 * 86400) return relative.format(Math.round(s / 86400), "day");
  return day.format(new Date(when));
}

export function at(when?: string): string {
  if (!when) return "";
  const d = new Date(when);
  const today = new Date();
  return d.toDateString() === today.toDateString() ? time.format(d) : full.format(d);
}

export function shortRepo(repo: string): string {
  return repo.includes("/") ? repo.split("/").pop()! : repo;
}
