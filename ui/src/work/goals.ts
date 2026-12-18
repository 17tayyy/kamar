import type { CostPart, RoundReason, TaskState } from "~/data/work";
import type { Interventions, MetricsSummary, MetricsTask } from "~/data/metrics";
import { stateName } from "~/components/work/Status";
import { locale, t, type Key } from "~/i18n";
import { whyText } from "./format";

// How far kamar's work goes without a person: the goals of a week and what keeps it from them. Nothing here touches
// the page.

const reasons: RoundReason[] = ["task", "gates", "review", "minors", "person", "kamar", "base", "evidence", "unfinished"];
export const parts: CostPart[] = [...reasons, "trial", "reviewer", "learn", "notes", "plan"];
export const ways: (keyof Interventions)[] = ["answered", "after_end", "after_stop", "while_working"];

export const dayMonth = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" });

// span says a number of seconds in words: 42 s, 6 min, 1 h 20 min, 2 d 3 h.
export function span(s?: number): string {
  if (s === undefined) return "–";
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ${Math.round((s % 3600) / 60)} min`;
  return `${Math.floor(s / 86400)} d ${Math.round((s % 86400) / 3600)} h`;
}

export function rounds(n?: number): string {
  return n === undefined ? "–" : n.toLocaleString(locale, { maximumFractionDigits: 1 });
}

export function weekName(week: string, weeks: string[]): string {
  if (week === weeks[0]) return t("metrics.thisWeek");
  if (week === weeks[1]) return t("metrics.lastWeek");
  return weekOf(week);
}

export function weekOf(week: string): string {
  return t("metrics.weekOf", { day: dayMonth.format(new Date(week + "T12:00:00")) });
}

// The five goals of kamar working on its own. The last two are not measured yet.
export type GoalId = "autonomous" | "firstPass" | "alone" | "prodFailures" | "toProd";

interface GoalDef {
  id: GoalId;
  target?: number;
  rate?: (s: MetricsSummary) => number | undefined;
  count?: (s: MetricsSummary) => number;
}

const goalDefs: GoalDef[] = [
  { id: "autonomous", target: 85, rate: (s) => s.autonomous_rate, count: (s) => s.autonomous },
  { id: "firstPass", target: 70, rate: (s) => s.first_pass_rate, count: (s) => s.first_pass },
  { id: "alone", target: 80, rate: (s) => (s.ended ? s.merged_alone / s.ended : undefined), count: (s) => s.merged_alone },
  { id: "prodFailures" },
  { id: "toProd" },
];

// A goal at most this many points short is near; beyond, far.
const near = 15;

export interface Goal {
  id: GoalId;
  target?: number;
  value?: number;
  before?: number;
  n: number;
  of: number;
  // gap is how many points it is short of its target, zero when it meets it or is not measured.
  gap: number;
  state: "met" | "near" | "far" | "unmeasured";
}

export function goalsOf(now: MetricsSummary, before?: MetricsSummary): Goal[] {
  return goalDefs.map((d) => {
    const r = d.rate?.(now);
    const value = r === undefined ? undefined : Math.round(r * 100);
    const b = before && d.rate?.(before);
    const gap = value === undefined || d.target === undefined ? 0 : Math.max(0, d.target - value);
    return {
      id: d.id,
      target: d.target,
      value,
      before: b === undefined ? undefined : Math.round(b * 100),
      n: d.count?.(now) ?? 0,
      of: now.ended,
      gap,
      state: value === undefined ? "unmeasured" : gap === 0 ? "met" : gap <= near ? "near" : "far",
    };
  });
}

// Which goal each kind of extra round keeps kamar from.
const reasonGoal: Partial<Record<RoundReason, GoalId>> = {
  gates: "firstPass",
  review: "firstPass",
  minors: "firstPass",
  evidence: "firstPass",
  unfinished: "firstPass",
  person: "autonomous",
  kamar: "alone",
  base: "alone",
};

export type Filter = { kind: "reason"; reason: RoundReason } | { kind: "intervened" } | { kind: "why"; why: string; state: TaskState };

export function filtered(tasks: MetricsTask[], f?: Filter): MetricsTask[] {
  if (!f) return tasks;
  if (f.kind === "reason") return tasks.filter((x) => x.round_reasons.slice(1).includes(f.reason));
  if (f.kind === "intervened") return tasks.filter((x) => x.interventions.total > 0);
  return tasks.filter((x) => reasonOf(x.why) === f.why && x.state === f.state);
}

// reasonOf is why a task ended short as the summary's whys count it, as metrics.Reason does: its first line, before its
// first ": ", with its numbers as N.
function reasonOf(why?: string): string {
  let r = (why || "").trim().split("\n")[0].trim();
  const at = r.indexOf(": ");
  if (at >= 0) r = r.slice(0, at);
  return r ? r.replace(/\d+/g, "N") : "unknown";
}

export function filterName(f: Filter): string {
  if (f.kind === "reason") return t(("metrics.reason." + f.reason) as Key);
  if (f.kind === "intervened") return t("metrics.interventions");
  return stateName(f.state) + ": " + whyText(f.why);
}

export interface Cause {
  key: string;
  n: number;
  text: string;
  goal: GoalId;
  action: { label: string; to?: string; filter?: Filter };
}

// causesOf are what keeps the week from its goals, what keeps it furthest first: the rounds beyond the first, the times
// a person stepped in, why tasks stopped short, and the tasks of repositories kamar may not merge on its own.
export function causesOf(now: MetricsSummary, goals: Goal[], tasks: MetricsTask[], manual: MetricsSummary[]): Cause[] {
  const out: Cause[] = [];
  const shut = manual.filter((s) => s.ended > 0);
  const n = shut.reduce((a, s) => a + s.ended, 0);
  if (n > 0) {
    out.push({
      key: "automerge",
      n,
      text: t("metrics.cause.automerge", { repos: listOf(shut.map((s) => short(s.repo || ""))) }),
      goal: "alone",
      action: { label: t("metrics.cause.settings"), to: "/settings/automerge" },
    });
  }
  for (const r of reasons) {
    const goal = reasonGoal[r];
    const k = now.round_reasons[r] || 0;
    if (!goal || !k) continue;
    const reason = t(("metrics.reason." + r) as Key);
    out.push({
      key: "reason-" + r,
      n: k,
      text: t("metrics.cause.rounds", { reason: reason[0].toLocaleLowerCase(locale) + reason.slice(1) }),
      goal,
      action: { label: t("metrics.cause.which"), filter: { kind: "reason", reason: r } },
    });
  }
  const i = now.interventions;
  if (i.total > 0) {
    const how = ways.filter((w) => i[w]).map((w) => t(("metrics.way." + w) as Key).toLocaleLowerCase(locale) + " (" + i[w] + ")");
    out.push({
      key: "interventions",
      n: i.total,
      text: t("metrics.cause.interventions", { how: how.join(", ") }),
      goal: "autonomous",
      action: { label: t("metrics.cause.which"), filter: { kind: "intervened" } },
    });
  }
  for (const w of now.whys) {
    const one = w.n === 1 ? tasks.find((x) => reasonOf(x.why) === w.why && x.state === w.state) : undefined;
    out.push({
      key: "why-" + w.state + w.why,
      n: w.n,
      text: stateName(w.state) + ": " + whyText(w.why) + (one ? " · " + one.id : ""),
      goal: "autonomous",
      action: one ? { label: t("metrics.cause.open"), to: "/tasks/" + one.id } : { label: t("metrics.cause.which"), filter: { kind: "why", why: w.why, state: w.state } },
    });
  }
  const gap = (c: Cause) => goals.find((g) => g.id === c.goal)?.gap || 0;
  return out.sort((a, b) => b.n * gap(b) - a.n * gap(a) || b.n - a.n);
}

export function short(repo: string): string {
  return repo.split("/").pop() || repo;
}

export function listOf(items: string[]): string {
  if (items.length < 2) return items.join("");
  const last = items[items.length - 1];
  // In Spanish, «y» becomes «e» before an i sound.
  const and = /^h?i(?![aeiou])/i.test(last) ? t("metrics.andI") : t("metrics.and");
  return items.slice(0, -1).join(", ") + " " + and + " " + last;
}
