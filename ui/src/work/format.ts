import type { TaskLine } from "~/data/work";
import { locale, t, type Key } from "~/i18n";
import { commonArgs, reasonsOf } from "./reasons";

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
  return took(Math.round((new Date(to).getTime() - new Date(from).getTime()) / 1000));
}

// took says a number of seconds in words, as lasted does.
export function took(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  return `${Math.floor(s / 3600)} h ${Math.round((s % 3600) / 60)} min`;
}

// hoursSince is how many hours ago a time was.
export function hoursSince(when?: string): number {
  return when ? (Date.now() - new Date(when).getTime()) / 3600000 : 0;
}

// say says a reason by its code, in the apps' language, with what is particular to the task after it.
function say(code: string, args: Record<string, string>): string {
  const said = t(("why." + code) as Key, { ...args, at: at(args.at) });
  return args.what ? said + ": " + args.what : said;
}

// whyText is why a task stopped short, in the apps' language when kamar wrote the reason.
export function whyText(why?: string): string {
  return reasonsOf(why)
    .map((r) => (r.code ? say(r.code, r.args) : r.args.what))
    .join("; ");
}

// What follows these is the names of the checks, and not the error of a program.
const named = ["gates", "gatesUnchanged"];

// whyWords is whyText with only what kamar says in the apps' language: neither a reason it did not write nor the error
// that follows one of its own, which come as they were. Empty when nothing is left.
export function whyWords(why?: string): string {
  return reasonsOf(why)
    .flatMap(({ code, args: { what, ...args } }) => (code ? say(code, named.includes(code) && what ? { ...args, what } : args) : []))
    .join("; ");
}

// whysText is the reason many tasks share, by the code the metrics count it by; why is its text when it has none.
export function whysText(code: string, why: string): string {
  const args = commonArgs(code);
  return args ? say(code, args) : why;
}

// stopText says who stopped a task or left it short, how long ago and why, as "Stopped by you from the phone 2 hours
// ago: no longer needed"; empty when the task is not stopped. A task stopped before kamar kept who says so.
export function stopText(task: Pick<TaskLine, "state" | "why" | "stopped">): string {
  const s = task.stopped;
  if (!s) {
    if (task.state === "cancelled" && (!task.why || reasonsOf(task.why)[0].code === "stopped")) return t("stop.old");
    return "";
  }
  const when = ago(s.at);
  let who: string;
  switch (s.by) {
    case "user":
      who = s.name ? t("stop.byUserFrom", { name: s.name, when }) : t("stop.byUser", { when });
      break;
    case "session":
      who = !s.name ? t("stop.byAnySession", { when }) : t(s.machine ? "stop.bySessionOn" : "stop.bySession", { name: s.name.slice(0, 8), machine: s.machine || "", when });
      break;
    case "cli":
      who = t(s.machine ? "stop.byCLIOn" : "stop.byCLI", { machine: s.machine || "", when });
      break;
    default:
      who = t(s.machine ? "stop.byKamarOn" : "stop.byKamar", { machine: s.machine || "", when });
  }
  const why = s.by === "kamar" ? whyText(s.reason) : s.reason?.trim() || (s.proposal ? t("why.proposal", { id: s.proposal }) : "");
  return why ? who + ": " + why : who;
}

const units = Object.fromEntries((["minute", "hour", "day"] as const).map((u) => [u, new Intl.NumberFormat(locale, { style: "unit", unit: u, unitDisplay: "narrow" })])) as Record<
  "minute" | "hour" | "day",
  Intl.NumberFormat
>;

// short says how long ago a time was in a few characters, for a list on a phone: 17 min, 3 h, 2 d.
export function short(when?: string): string {
  if (!when) return "";
  const a = Math.abs((Date.now() - new Date(when).getTime()) / 1000);
  if (a < 45) return relative.format(0, "second");
  if (a < 2700) return units.minute.format(Math.round(a / 60));
  if (a < 64800) return units.hour.format(Math.round(a / 3600));
  if (a < 30 * 86400) return units.day.format(Math.round(a / 86400));
  return new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" }).format(new Date(when));
}

const dollars = new Intl.NumberFormat(locale, { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 2 });
const compact = new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: 1 });

// usd says an estimated cost in dollars, or a dash when it is unknown.
export function usd(n?: number): string {
  return n === undefined ? "–" : dollars.format(n);
}

// tokenCount says a number of tokens in short, as 1.2M.
export function tokenCount(n: number): string {
  return compact.format(n);
}

// pct says a rate as a percentage, or a dash without one.
export function pct(r?: number): string {
  return r === undefined ? "–" : `${Math.round(r * 100)} %`;
}

// severitySays is how much a finding of a reviewer matters, in words; one that is not known, as it comes.
export const severitySays = (severity: string): string => (severity === "blocker" || severity === "major" || severity === "minor" ? t(`severity.${severity}`) : severity);
