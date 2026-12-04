import { ChevronLeft, ChevronRight, CircleCheck, CircleDashed, X } from "lucide-react";
import { useState } from "react";
import { uses } from "./wong/shared";
import {
  useData,
  type CostPart,
  type Interventions,
  type Metrics as Data,
  type MetricsSummary,
  type MetricsTask,
  type NoteReadVia,
  type RoundReason,
  type Settings,
  type ShelfUse,
  type TaskState,
} from "../api";
import type { Tone } from "../components/Chip";
import { tokensTitle } from "../components/Cost";
import { Empty } from "../components/Empty";
import { Select } from "../components/Select";
import { Skeleton } from "../components/Skeleton";
import { StatusIcon, stateName } from "../components/Status";
import { Topbar } from "../components/Topbar";
import { pct, usd, whyText } from "../format";
import { locale, t, tn, type Key } from "../i18n";
import { scoped, useProject } from "../project";
import { link, navigate, query, usePath } from "../router";

const reasons: RoundReason[] = ["task", "gates", "review", "minors", "person", "kamar", "base", "evidence", "unfinished"];
const parts: CostPart[] = [...reasons, "trial", "reviewer", "learn", "notes", "plan"];
const ways: (keyof Interventions)[] = ["answered", "after_end", "after_stop", "while_working"];

const dayMonth = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" });

// span says a number of seconds in words: 42 s, 6 min, 1 h 20 min, 2 d 3 h.
function span(s?: number): string {
  if (s === undefined) return "–";
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ${Math.round((s % 3600) / 60)} min`;
  return `${Math.floor(s / 86400)} d ${Math.round((s % 86400) / 3600)} h`;
}

function rounds(n?: number): string {
  return n === undefined ? "–" : n.toLocaleString(locale, { maximumFractionDigits: 1 });
}

function weekName(week: string, weeks: string[]): string {
  if (week === weeks[0]) return t("metrics.thisWeek");
  if (week === weeks[1]) return t("metrics.lastWeek");
  return weekOf(week);
}

function weekOf(week: string): string {
  return t("metrics.weekOf", { day: dayMonth.format(new Date(week + "T12:00:00")) });
}

// The five goals of kamar working on its own. The last two are not measured yet.
type GoalId = "autonomous" | "firstPass" | "alone" | "prodFailures" | "toProd";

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

interface Goal {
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

function goalsOf(now: MetricsSummary, before?: MetricsSummary): Goal[] {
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

type Filter = { kind: "reason"; reason: RoundReason } | { kind: "intervened" } | { kind: "why"; why: string; state: TaskState };

function filtered(tasks: MetricsTask[], f?: Filter): MetricsTask[] {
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

function filterName(f: Filter): string {
  if (f.kind === "reason") return t(("metrics.reason." + f.reason) as Key);
  if (f.kind === "intervened") return t("metrics.interventions");
  return stateName(f.state) + ": " + whyText(f.why);
}

interface Cause {
  key: string;
  n: number;
  text: string;
  goal: GoalId;
  action: { label: string; to?: string; filter?: Filter };
}

// causesOf are what keeps the week from its goals, what keeps it furthest first: the rounds beyond the first, the times
// a person stepped in, why tasks stopped short, and the tasks of repositories kamar may not merge on its own.
function causesOf(now: MetricsSummary, goals: Goal[], tasks: MetricsTask[], manual: MetricsSummary[]): Cause[] {
  const out: Cause[] = [];
  const shut = manual.filter((s) => s.ended > 0);
  const n = shut.reduce((a, s) => a + s.ended, 0);
  if (n > 0) {
    out.push({
      key: "automerge",
      n,
      text: t("metrics.cause.automerge", { repos: listOf(shut.map((s) => short(s.repo || ""))) }),
      goal: "alone",
      action: { label: t("metrics.cause.settings"), to: "/settings/repos" },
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

function short(repo: string): string {
  return repo.split("/").pop() || repo;
}

function listOf(items: string[]): string {
  if (items.length < 2) return items.join("");
  const last = items[items.length - 1];
  // In Spanish, «y» becomes «e» before an i sound.
  const and = /^h?i(?![aeiou])/i.test(last) ? t("metrics.andI") : t("metrics.and");
  return items.slice(0, -1).join(", ") + " " + and + " " + last;
}

type Tab = "summary" | "weeks" | "tasks" | "notes";

// Metrics is how far kamar's work goes without a person: the five goals of the week and what keeps it from them, by
// repository and in cost; week by week; and the week's tasks.
export function Metrics() {
  usePath();
  const project = useProject();
  const [repo, setRepo] = useState("");
  const [weeks, setWeeks] = useState("6");
  const [picked, setPicked] = useState("");
  const [filter, setFilter] = useState<Filter>();
  const { data, error } = useData<Data>(scoped(`/metrics?tasks=true&weeks=${weeks}&repo=${encodeURIComponent(repo)}`, project));
  const { data: all } = useData<Data>(scoped(`/metrics?weeks=${weeks}`, project));
  const { data: settings } = useData<Settings>("/settings");
  const q = query("tab");
  const tab: Tab = q === "weeks" || q === "tasks" || q === "notes" ? q : "summary";
  const { data: brain, error: brainError } = useData<Data>(tab === "notes" ? scoped(`/metrics?brain=true&weeks=${weeks}&repo=${encodeURIComponent(repo)}`, project) : null);
  const repos = [...new Set((all?.summaries || []).map((s) => s.repo).filter(Boolean) as string[])].sort();
  const go = (to: Tab) => navigate("/settings/performance" + (to === "summary" ? "" : "?tab=" + to), true);
  const week = picked && data?.weeks.includes(picked) ? picked : data?.weeks[0] || "";
  const at = data ? data.weeks.indexOf(week) : -1;
  const total = (w: string) => data?.summaries.find((s) => s.week === w && !s.repo);
  const now = total(week);
  const before = data ? total(data.weeks[at + 1]) : undefined;
  const byRepo = (data?.summaries || []).filter((s) => s.week === week && s.repo);
  const tasks = (data?.tasks || []).filter((x) => x.week === week);
  const shown = filtered(tasks, filter);
  const empty = data && data.summaries.every((s) => s.tasks === 0);
  const merges = (name?: string) => {
    const r = settings?.repos.find((r) => name && (r.shown === name || r.name === name || r.github === name));
    return r ? r.automerge === "safe" : undefined;
  };

  const tabs = (
    <div className="seg" role="tablist">
      {(["summary", "weeks", "tasks", "notes"] as const).map((x) => (
        <button key={x} role="tab" aria-selected={tab === x} className={tab === x ? "on" : ""} onClick={() => go(x)}>
          {t(("metrics.tab." + x) as Key)}
          {x === "tasks" && data && <span className="n">{tasks.length}</span>}
        </button>
      ))}
    </div>
  );

  return (
    <>
      <Topbar crumbs={[{ to: "/settings", label: t("nav.settings") }, t("settings.pagePerformance")]} back="/settings" after={tabs}>
        {repos.length > 1 && (
          <Select
            value={repo}
            onChange={setRepo}
            label={t("prop.repo")}
            align="right"
            options={[{ value: "", label: t("pulls.allRepos") }, ...repos.map((r) => ({ value: r, label: r }))]}
          />
        )}
        {data && week && (
          <div className="cf-step">
            <button className="icon-btn" disabled={at >= data.weeks.length - 1} onClick={() => setPicked(data.weeks[at + 1])} aria-label={t("metrics.olderWeek")}>
              <ChevronLeft size={15} />
            </button>
            <span title={weekName(week, data.weeks)}>{weekOf(week)}</span>
            <button className="icon-btn" disabled={at <= 0} onClick={() => setPicked(data.weeks[at - 1])} aria-label={t("metrics.newerWeek")}>
              <ChevronRight size={15} />
            </button>
          </div>
        )}
      </Topbar>
      <div className="scroll">
        {error && (
          <div className="error" style={{ margin: 14 }}>
            {t("common.error", { why: error })}
          </div>
        )}
        {!data && !error && <Skeleton />}
        {empty && tab !== "notes" && <Empty kind="tasks" title={t("metrics.empty")} desc={t("metrics.emptyDesc")} />}
        {tab === "notes" && brainError && (
          <div className="error" style={{ margin: 14 }}>
            {t("common.error", { why: brainError })}
          </div>
        )}
        {tab === "notes" && data && !brain && !brainError && <Skeleton />}
        {tab === "notes" && brain && <BrainSection shelves={brain.brain || []} weeks={brain.weeks.length} />}
        {data && now && !empty && tab === "summary" && (
          <Summary
            now={now}
            before={before}
            byRepo={byRepo}
            tasks={tasks}
            merges={merges}
            known={!!settings}
            go={(f) => {
              setFilter(f);
              go("tasks");
            }}
          />
        )}
        {data && now && !empty && tab === "weeks" && (
          <div className="metrics">
            <div className="section">
              <div className="section-head">
                {t("metrics.byWeek")}
                <span className="right">
                  <Select
                    value={weeks}
                    onChange={setWeeks}
                    label={t("metrics.weeks")}
                    align="right"
                    options={["4", "6", "12", "26"].map((n) => ({ value: n, label: tn("metrics.weeksN", Number(n)) }))}
                  />
                </span>
              </div>
              <div className="m-table card">
                <table>
                  <thead>
                    <tr>
                      <th>{t("metrics.week")}</th>
                      <th className="r">{t("metrics.tasks")}</th>
                      <th className="r">{t("metrics.autonomousShort")}</th>
                      <th className="r">{t("metrics.firstPassShort")}</th>
                      <th className="r">{t("metrics.roundsShort")}</th>
                      <th className="r">{t("metrics.intervened")}</th>
                      <th className="r">{stateName("needs_human")}</th>
                      <th className="r">{stateName("failed")}</th>
                      <th className="r">{t("metrics.toMergeShort")}</th>
                      <th className="r">{t("metrics.cost")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.weeks.map((w) => {
                      const s = total(w);
                      return (
                        s && (
                          <tr key={w} className={"m-row" + (w === week ? " on" : "")} onClick={() => setPicked(w)}>
                            <td>{weekName(w, data.weeks)}</td>
                            <td className="r">
                              {s.ended}/{s.tasks}
                            </td>
                            <td className="r strong">{pct(s.autonomous_rate)}</td>
                            <td className="r">{pct(s.first_pass_rate)}</td>
                            <td className="r">{rounds(s.median_rounds)}</td>
                            <td className="r">{s.intervened}</td>
                            <td className="r">{s.needs_human}</td>
                            <td className="r">{s.failed}</td>
                            <td className="r">{span(s.median_to_merge_seconds)}</td>
                            <td className="r">{usd(s.cost_usd)}</td>
                          </tr>
                        )
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        )}
        {data && now && !empty && tab === "tasks" && (
          <div className="metrics">
            <div className="section">
              <div className="section-head">
                {t("nav.tasks")} <span className="n">{shown.length}</span>
                {filter && (
                  <button className="cf-filter" onClick={() => setFilter(undefined)} title={t("metrics.unfilter")}>
                    {filterName(filter)} <X size={12} />
                  </button>
                )}
              </div>
              {shown.length > 0 && (
                <div className="boxed">
                  {shown.map((x) => (
                    <TaskRow key={x.id} x={x} />
                  ))}
                </div>
              )}
            </div>
          </div>
        )}
      </div>
    </>
  );
}

function Summary({
  now,
  before,
  byRepo,
  tasks,
  merges,
  known,
  go,
}: {
  now: MetricsSummary;
  before?: MetricsSummary;
  byRepo: MetricsSummary[];
  tasks: MetricsTask[];
  merges: (repo?: string) => boolean | undefined;
  known: boolean;
  go: (f: Filter) => void;
}) {
  const goals = goalsOf(now, before);
  const met = goals.filter((g) => g.state === "met").length;
  const causes = causesOf(now, goals, tasks, known ? byRepo.filter((s) => merges(s.repo) === false) : []);
  const [more, setMore] = useState(false);
  const listed = more ? causes : causes.slice(0, 5);
  const alone = byRepo.filter((s) => merges(s.repo)).map((s) => short(s.repo || ""));
  return (
    <div className="cf">
      <div className="cf-head">
        <h2>{t("metrics.goalsTitle")}</h2>
        <span className="faint">
          {t("metrics.goalsMet", { n: met, of: goals.length })} · {tn("metrics.endedN", now.ended)}
        </span>
      </div>
      <div className="cf-goals">
        {goals.map((g) => (
          <GoalCard key={g.id} g={g} />
        ))}
      </div>

      <div className="cf-mid">
        <div>
          <div className="cf-head">
            <h2>{t("metrics.causesTitle")}</h2>
            <span className="faint">{t("metrics.causesSub")}</span>
          </div>
          {causes.length === 0 ? (
            <div className="card cf-none faint">{t("metrics.noCauses")}</div>
          ) : (
            <div className="card cf-causes">
              {listed.map((c) => (
                <div className="cf-cause" key={c.key}>
                  <span className="cf-cause-n">{c.n}</span>
                  <span className="cf-cause-text">
                    <span>{c.text}</span>
                    <span className="cf-cause-goal">
                      <span className="ui-dot" />
                      {t(("metrics.goal." + c.goal) as Key)}
                    </span>
                  </span>
                  {c.action.to ? (
                    <a className="btn" {...link(c.action.to)}>
                      {c.action.label}
                    </a>
                  ) : (
                    <button className="btn" onClick={() => c.action.filter && go(c.action.filter)}>
                      {c.action.label}
                    </button>
                  )}
                </div>
              ))}
              {causes.length > 5 && (
                <button className="cf-more" onClick={() => setMore(!more)}>
                  {more ? t("metrics.causesLess") : t("metrics.causesMore", { n: causes.length - 5 })}
                </button>
              )}
            </div>
          )}
        </div>

        {byRepo.length > 0 && (
          <div>
            <div className="cf-head">
              <h2>{t("metrics.byRepo")}</h2>
            </div>
            <div className="m-table card cf-repos">
              <table>
                <thead>
                  <tr>
                    <th>{t("prop.repo")}</th>
                    <th className="r">{t("metrics.tasks")}</th>
                    <th className="r">{t("metrics.autonomousCol")}</th>
                    <th className="r">{t("metrics.firstPassShort")}</th>
                    <th className="r">{t("metrics.aloneShort")}</th>
                    <th className="r">{t("metrics.cost")}</th>
                  </tr>
                </thead>
                <tbody>
                  {byRepo.map((s) => (
                    <tr key={s.repo}>
                      <td title={s.repo}>
                        <span className="cf-repo">
                          <RepoMark name={s.repo || ""} />
                          {short(s.repo || "")}
                        </span>
                      </td>
                      <td className="r">{s.ended}</td>
                      <td className="r">{pct(s.autonomous_rate)}</td>
                      <td className="r">{pct(s.first_pass_rate)}</td>
                      <td className="r">
                        {merges(s.repo) === false ? <span className="faint">{t("metrics.aloneOff")}</span> : t("metrics.nOf", { n: s.merged_alone, of: s.ended })}
                      </td>
                      <td className="r">{usd(s.cost_usd)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {known && <div className="cf-note faint">{alone.length ? t("metrics.aloneNote", { repos: listOf(alone) }) : t("metrics.aloneNoteNone")}</div>}
          </div>
        )}
      </div>

      <CostSection s={now} before={before} />
    </div>
  );
}

function GoalCard({ g }: { g: Goal }) {
  const label = t(("metrics.goal." + g.id) as Key);
  const tone: Tone = g.state === "met" ? "green" : g.state === "unmeasured" ? "gray" : "orange";
  const Icon = g.state === "met" ? CircleCheck : CircleDashed;
  const status =
    g.state === "met" ? t("metrics.goalMet") : g.state === "near" ? t("metrics.goalShort", { n: g.gap }) : g.state === "far" ? t("metrics.goalFar") : t("metrics.goalUnmeasured");
  return (
    <div className={"card cf-goal " + g.state}>
      <div className="cf-goal-top">
        <span className="cf-goal-label">{label}</span>
        <span className={"cf-goal-state " + tone}>
          <Icon size={14} strokeWidth={1.9} />
          {status}
        </span>
      </div>
      <div className="cf-goal-value">
        {g.value === undefined ? <span className="cf-dash" /> : <span className="v">{g.value} %</span>}
        <span className="faint">{t(("metrics.aim." + g.id) as Key)}</span>
      </div>
      <div className="cf-meter" role="meter" aria-valuenow={g.value} aria-valuemin={0} aria-valuemax={100} aria-label={label}>
        {g.value !== undefined && <span className="cf-fill" style={{ width: Math.min(100, g.value) + "%" }} />}
        {g.target !== undefined && <span className="cf-aim" style={{ left: g.target + "%" }} />}
      </div>
      <div className="cf-goal-sub faint">
        {g.state === "unmeasured"
          ? t(("metrics.why." + g.id) as Key)
          : t("metrics.nOfTasks", { n: g.n, of: g.of }) + (g.before !== undefined ? " · " + t("metrics.lastWeekPct", { n: g.before }) : "")}
      </div>
    </div>
  );
}

const marks: Tone[] = ["blue", "purple", "green", "orange", "yellow", "red"];

function RepoMark({ name }: { name: string }) {
  let h = 0;
  for (const c of name) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return <span className={"ui-tile cf-mark " + marks[h % marks.length]}>{short(name)[0]?.toUpperCase()}</span>;
}

// CostSection is what the week's tasks cost, as Claude Code estimates it: in all and the median by task, by part, and
// the costliest of them.
function CostSection({ s, before }: { s: MetricsSummary; before?: MetricsSummary }) {
  const by = parts
    .map((p) => ({ p, usd: s.cost_parts[p] || 0 }))
    .filter((x) => x.usd > 0)
    .sort((a, b) => b.usd - a.usd);
  const top = by[0]?.usd || 0;
  const share = (n: number) => {
    const r = s.cost_usd > 0 ? (n / s.cost_usd) * 100 : 0;
    return r > 0 && r < 1 ? "<1 %" : Math.round(r) + " %";
  };
  return (
    <div className="cf-cost-wrap">
      <div className="cf-head">
        <h2>{t("metrics.costTitle")}</h2>
        <span className="faint" title={t("cost.note")}>
          {t("metrics.costShortNote")}
        </span>
      </div>
      {s.cost_usd === 0 ? (
        <div className="card cf-none faint">{t("metrics.noCost")}</div>
      ) : (
        <div className="cf-cost">
          <div className="cf-cost-totals">
            <div title={tokensTitle(s.tokens)}>
              <div className="cf-big">{usd(s.cost_usd)}</div>
              <div className="faint">{before ? t("metrics.costBefore", { usd: usd(before.cost_usd) }) : tn("metrics.tasksN", s.tasks)}</div>
            </div>
            <div>
              <div className="cf-median">{usd(s.median_cost_usd)}</div>
              <div className="faint">{t("metrics.costMedianLow")}</div>
            </div>
            {!!s.usage_reads && <div className="faint">{tn("metrics.usageReads", s.usage_reads, { usd: usd(s.usage_reads_usd || 0) })}</div>}
          </div>
          <div className="cf-parts">
            {by.map((x) => (
              <div className="cf-part" key={x.p}>
                <span className="cf-part-name">{t(("cost.part." + x.p) as Key)}</span>
                <span className="cf-bar">
                  <span style={{ width: Math.max(0.5, (x.usd / top) * 100) + "%" }} />
                </span>
                <span className="num">{usd(x.usd)}</span>
                <span className="num faint">{share(x.usd)}</span>
              </div>
            ))}
          </div>
          <div className="cf-costliest">
            <div className="cf-sub-head">{t("metrics.costliest")}</div>
            {s.costliest.slice(0, 5).map((c) => (
              <a className="cf-costly" key={c.id} {...link("/tasks/" + c.id)}>
                <StatusIcon state={c.state} />
                <span className="m-why">{c.task}</span>
                <span className="num">{usd(c.usd)}</span>
              </a>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

function TaskRow({ x }: { x: MetricsTask }) {
  const said = ways.filter((w) => x.interventions[w]).map((w) => `${t(("metrics.way." + w) as Key)} ${x.interventions[w]}`);
  return (
    <a className="row m-task" {...link("/tasks/" + x.id)}>
      <StatusIcon state={x.state} />
      <span className="id mono">{x.id}</span>
      <span className="m-task-text">
        {x.task}
        <span className="faint m-task-sub">
          {x.repo} · {tn("metrics.roundsN", x.rounds)}
          {x.rounds > 1 &&
            ": " +
              x.round_reasons
                .slice(1)
                .map((r) => t(("metrics.reason." + r) as Key))
                .join(", ")}
          {x.why && x.state !== "done" && " · " + whyText(x.why)}
        </span>
      </span>
      <span className="m-task-tags">
        {x.autonomous && <span className="tag green tint">{t("metrics.tag.autonomous")}</span>}
        {x.first_pass && <span className="tag tint blue">{t("metrics.tag.firstPass")}</span>}
        {said.length > 0 && (
          <span className="tag tint orange" title={said.join(" · ")}>
            {tn("metrics.tag.intervened", x.interventions.total)}
          </span>
        )}
      </span>
      {x.cost.usd > 0 && (
        <span className="faint num m-task-cost" title={tokensTitle(x.cost.tokens)}>
          {usd(x.cost.usd)}
        </span>
      )}
    </a>
  );
}

const vias: NoteReadVia[] = ["prompt", "file", "search", "index", "other"];

// How many notes of a list a shelf shows before «more».
const listed = 8;

// BrainSection is whether the notes of the brain serve, by shelf: those most tasks received, those none received in
// the last weeks, the findings that repeat a note their task had received, the notes that serve best, those that
// confused a task lately and those given often that nobody uses, and how the notes the user's sessions read had
// reached them. It archives nothing: it is for deciding.
function BrainSection({ shelves, weeks }: { shelves: ShelfUse[]; weeks: number }) {
  if (shelves.length === 0) return <Empty kind="tasks" title={t("metrics.notes.empty")} desc={t("metrics.notes.emptyDesc")} />;
  return (
    <div className="cf">
      <div className="cf-head">
        <h2>{t("metrics.notes.title")}</h2>
        <span className="faint">{tn("metrics.notes.sub", weeks)}</span>
      </div>
      {shelves.map((s) => (
        <ShelfCard key={s.shelf} s={s} />
      ))}
    </div>
  );
}

function ShelfCard({ s }: { s: ShelfUse }) {
  const [more, setMore] = useState(false);
  const top = s.received[0]?.tasks || 0;
  const unused = more ? s.unused : s.unused.slice(0, listed);
  const share = (n: number) => (s.reads.total ? Math.round((n / s.reads.total) * 100) + " %" : "–");
  const serving = s.serving || [],
    confusing = s.confusing || [],
    ignored = s.ignored || [];
  return (
    <div className="card nu-shelf">
      <div className="nu-shelf-head">
        <span className="cf-repo">
          <RepoMark name={s.shelf} />
          {s.shelf === "me" ? t("metrics.notes.me") : s.shelf}
        </span>
        <span className="faint">
          {tn("metrics.notes.count", s.notes)} · {t("metrics.notes.receivedBy", { notes: s.received_notes, tasks: s.tasks })}
        </span>
      </div>
      <div className="nu-grid">
        <div>
          <div className="cf-sub-head">{t("metrics.notes.most")}</div>
          {s.received.length === 0 ? (
            <div className="faint">{t("metrics.notes.noneReceived")}</div>
          ) : (
            <div className="cf-parts">
              {s.received.map((n) => (
                <div className="cf-part" key={n.path} title={t("metrics.notes.how", { block: n.block, files: n.files })}>
                  <span className="cf-part-name">{n.name}</span>
                  <span className="cf-bar">
                    <span style={{ width: Math.max(2, (n.tasks / top) * 100) + "%" }} />
                  </span>
                  <span className="num">{tn("metrics.tasksN", n.tasks)}</span>
                </div>
              ))}
            </div>
          )}
        </div>
        <div>
          <div className="cf-sub-head">
            {tn("metrics.notes.unused", s.unused_weeks)} <span className="n">{s.unused.length}</span>
          </div>
          {s.unused.length === 0 ? (
            <div className="faint">{t("metrics.notes.allUsed")}</div>
          ) : (
            <div className="nu-names">
              {unused.map((n) => (
                <span className="tag tint" key={n.path} title={n.path}>
                  {n.name}
                </span>
              ))}
              {s.unused.length > listed && (
                <button className="cf-more" onClick={() => setMore(!more)}>
                  {more ? t("metrics.causesLess") : t("metrics.causesMore", { n: s.unused.length - listed })}
                </button>
              )}
            </div>
          )}
        </div>
        <div>
          <div className="cf-sub-head">
            {t("metrics.notes.repeated")} <span className="n">{s.repeated.length}</span>
          </div>
          {s.repeated.length === 0 ? (
            <div className="faint">{t("metrics.notes.noRepeats")}</div>
          ) : (
            <div className="nu-repeats">
              {s.repeated.map((r) => (
                <a className="cf-costly" key={r.task + r.round + r.path + r.problem} {...link("/tasks/" + r.task)}>
                  <span className="tag tint orange">{r.name}</span>
                  <span className="m-why">{r.problem}</span>
                  <span className="faint mono">{r.task}</span>
                </a>
              ))}
              <div className="faint nu-hint">{t("metrics.notes.repeatedHint")}</div>
            </div>
          )}
        </div>
        <div>
          <div className="cf-sub-head">
            {t("metrics.notes.serving")} <span className="n">{serving.length}</span>
          </div>
          {serving.length === 0 ? (
            <div className="faint">{t("metrics.notes.noServing")}</div>
          ) : (
            <div className="cf-parts">
              {serving.map((n) => (
                <div className="cf-part" key={n.path} title={uses(n)}>
                  <span className="cf-part-name">{n.name}</span>
                  <span className="cf-bar">
                    <span style={{ width: Math.max(2, n.score * 100) + "%" }} />
                  </span>
                  <span className="num">{Math.round(n.score * 100)}</span>
                </div>
              ))}
            </div>
          )}
        </div>
        <div>
          <div className="cf-sub-head">
            {t("metrics.notes.confusing")} <span className="n">{confusing.length}</span>
          </div>
          {confusing.length === 0 ? (
            <div className="faint">{t("metrics.notes.noConfusing")}</div>
          ) : (
            <div className="nu-repeats">
              {confusing.map((n) => (
                <a className="cf-costly" key={n.path} {...link(n.confused_task ? "/tasks/" + n.confused_task : "/memory?note=" + encodeURIComponent(n.path))}>
                  <span className="tag tint orange">{n.name}</span>
                  <span className="m-why">{n.confused_why || t("metrics.notes.noWhy")}</span>
                  {n.confused_task && <span className="faint mono">{n.confused_task}</span>}
                </a>
              ))}
              <div className="faint nu-hint">{t("metrics.notes.confusingHint")}</div>
            </div>
          )}
        </div>
        <div>
          <div className="cf-sub-head">
            {tn("metrics.notes.ignored", s.ignored_after || 3)} <span className="n">{ignored.length}</span>
          </div>
          {ignored.length === 0 ? (
            <div className="faint">{t("metrics.notes.noIgnored")}</div>
          ) : (
            <div className="nu-names">
              {ignored.map((n) => (
                <span className="tag tint" key={n.path} title={tn("metrics.notes.shownN", Math.round(n.shown))}>
                  {n.name}
                </span>
              ))}
            </div>
          )}
        </div>
        <div>
          <div className="cf-sub-head">
            {t("metrics.notes.reads")} <span className="n">{s.reads.total}</span>
          </div>
          {s.reads.total === 0 ? (
            <div className="faint">{t("metrics.notes.noReads")}</div>
          ) : (
            <>
              <div className="cf-parts">
                {vias.map((v) => (
                  <div className="cf-part" key={v}>
                    <span className="cf-part-name">{t(("metrics.notes.via." + v) as Key)}</span>
                    <span className="cf-bar">
                      <span style={{ width: Math.max(0.5, ((s.reads.via[v] || 0) / s.reads.total) * 100) + "%" }} />
                    </span>
                    <span className="num">{s.reads.via[v] || 0}</span>
                    <span className="num faint">{share(s.reads.via[v] || 0)}</span>
                  </div>
                ))}
              </div>
              <div className="faint nu-hint">{t("metrics.notes.prompted", { n: s.reads.prompted, of: s.reads.total })}</div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
