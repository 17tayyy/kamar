import type { TaskLine } from "~/data/work";
import { isToday, workdaysAgo } from "~/data/workday";
import { locale, t, type Key } from "~/i18n";
import { commonArgs, reasonsOf } from "./reasons";

const relative = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
const day = new Intl.DateTimeFormat(locale, { weekday: "short", day: "numeric", month: "short" });
const time = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" });
const full = new Intl.DateTimeFormat(locale, { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });

// ago says how long ago or from now a time is, in words, and at its hour, with its day when it is not of today. Both go by
// the day of work, and agoByDate and atByDate by the calendar, as the brain does.
export const ago = (when?: string) => agoBy(when, (s) => (s < 0 ? -workdaysAgo(when!) : Math.round(s / 86400)));
export const agoByDate = (when?: string) => agoBy(when, (s) => Math.round(s / 86400));
export const at = (when?: string) => atBy(when, isToday);
export const atByDate = (when?: string) => atBy(when, (d) => d.toDateString() === new Date().toDateString());

function agoBy(when: string | undefined, daysOf: (seconds: number) => number): string {
  if (!when) return "";
  const s = (new Date(when).getTime() - Date.now()) / 1000;
  const a = Math.abs(s);
  if (a < 45) return relative.format(Math.round(s), "second");
  if (a < 2700) return relative.format(Math.round(s / 60), "minute");
  const days = a < 64800 ? 0 : daysOf(s);
  if (!days) return relative.format(Math.round(s / 3600), "hour");
  if (a < 30 * 86400) return relative.format(days, "day");
  return day.format(new Date(when));
}

function atBy(when: string | undefined, today: (at: Date) => boolean): string {
  if (!when) return "";
  const d = new Date(when);
  return (today(d) ? time : full).format(d);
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

// took says a number of seconds in words, as lasted does.
export function took(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return `${s} s`;
  const m = Math.round(s / 60);
  return m < 60 ? `${m} min` : `${Math.floor(m / 60)} h ${m % 60} min`;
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

// usd says an estimated cost in dollars, or a dash when it is unknown.
export function usd(n?: number): string {
  return n === undefined ? "–" : dollars.format(n);
}

// severitySays is how much a finding of a reviewer matters, in words; one that is not known, as it comes.
export const severitySays = (severity: string): string => (severity === "blocker" || severity === "major" || severity === "minor" ? t(`severity.${severity}`) : severity);

// withoutRef is a title that ends in its own reference, as those of the pull requests of Linear's issues, without it.
export function withoutRef(title: string, ref?: string) {
  const says = title.replace(/\)\.$/, ")");
  return ref && says.endsWith(` (${ref})`) ? says.slice(0, -ref.length - 3) : title;
}

// titled is a title as the lists have it: with no reference beside its own, and without what a commit begins by.
export function titled(title: string, ref?: string) {
  const says = withoutRef(title, ref);
  const bare = says.replace(/^(feat|fix|docs|chore|refactor|test|perf|build|ci|style|revert)(\([^)]*\))?!?:\s+/, "");
  // A name of the code keeps its first letter.
  return bare === says || !/^\p{Ll}+(?![\p{L}\d_./(-])/u.test(bare) ? bare : bare.charAt(0).toUpperCase() + bare.slice(1);
}
