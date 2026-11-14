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

// clock is how long since a time, as a running clock: 4:07, or 1:04:07 past an hour.
export function clock(since?: string): string {
  if (!since) return "";
  const s = Math.max(0, Math.floor((Date.now() - new Date(since).getTime()) / 1000));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = String(s % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${sec}` : `${m}:${sec}`;
}

// lasted says how long something took, in words: 42 s, 6 min, 1 h 20 min.
export function lasted(from?: string, to?: string): string {
  if (!from || !to) return "";
  const s = Math.max(0, Math.round((new Date(to).getTime() - new Date(from).getTime()) / 1000));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  return `${Math.floor(s / 3600)} h ${Math.round((s % 3600) / 60)} min`;
}

// hoursSince is how many hours ago a time was.
export function hoursSince(when?: string): number {
  return when ? (Date.now() - new Date(when).getTime()) / 3600000 : 0;
}
