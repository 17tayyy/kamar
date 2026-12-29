import { few, goals, percent, type Figure, type Measure, type Share } from "~/data/performance";
import { locale, t } from "~/i18n";
import { usd } from "~/work/format";

export const dateOf = (week: string) => new Date(week + "T00:00:00Z");
const long = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", timeZone: "UTC" });
const longYear = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
export const short = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });

// weekName is a week by its Monday, with its year when it is not that of now, and "so far" for the one that goes on.
export function weekName(week: string, now: string) {
  const day = (week.slice(0, 4) === now.slice(0, 4) ? long : longYear).format(dateOf(week));
  return t(week === now ? "perf.weekNow" : "perf.week", { day });
}

// hours says how long an issue takes: in minutes, hours or, from three days on, days.
export function hours(n: number) {
  if (n < 1) return t("perf.minutes", { n: Math.round(n * 60) });
  return n < 72 ? t("perf.hours", { n: Math.round(n) }) : t("perf.days", { n: (n / 24).toLocaleString(locale, { maximumFractionDigits: 1 }) });
}

// minutes says how long a step was at a work: one that took something is never 0.
export function minutes(seconds: number) {
  const n = Math.round(seconds / 60);
  if (!n && seconds > 0) return t("perf.underMinute");
  return n < 60 ? t("perf.minutes", { n }) : t("perf.hoursMinutes", { h: Math.floor(n / 60), n: n % 60 });
}

export const shareText = (s: Share) => (!s.of ? "–" : s.of < few ? t("perf.few", { n: s.n, of: s.of }) : `${percent(s)} %`);
export const said = (m: Measure, f: Figure) => (f.value === undefined ? "–" : m === "cost" ? usd(f.value) : m === "lead" ? hours(f.value) : shareText(f));
// whole keeps a value in one line where a phone breaks what it is in.
export const whole = (value: string) => value.replaceAll(" ", "\u00a0");
export const goalText = (m: Measure) => (goals[m] === undefined ? "" : t("perf.goal", { goal: m === "lead" ? t("perf.hours", { n: goals.lead }) : `${goals[m]} %` }));
export const nameOf = (m: Measure) => t(m === "untouched" ? "perf.hero" : m === "cost" ? "perf.costEach" : `perf.${m}`);

const cents = new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 });

// changeText is what a measure changed, in its own unit and with its sign; empty when it says the same as before.
export function changeText(m: Measure, by: number) {
  const size = Math.abs(by);
  const text = m === "lead" ? hours(size) : m === "cost" ? cents.format(size) : `${size}`;
  const nothing = m === "lead" ? Math.round(size * 60) === 0 : m === "cost" ? size < 0.005 : !size;
  return nothing ? "" : (by < 0 ? "−" : "+") + text;
}
