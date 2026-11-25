import { useState } from "react";
import { useData, type CostPart, type Interventions, type Metrics as Data, type MetricsSummary, type MetricsTask, type RoundReason } from "../api";
import { tokensText, tokensTitle } from "../components/Cost";
import { Empty } from "../components/Empty";
import { Select } from "../components/Select";
import { Skeleton } from "../components/Skeleton";
import { StatusIcon, stateName } from "../components/Status";
import { Topbar } from "../components/Topbar";
import { usd, whyText } from "../format";
import { locale, t, tn, type Key } from "../i18n";
import { scoped, useProject } from "../project";
import { link } from "../router";

const reasons: RoundReason[] = ["task", "gates", "review", "minors", "person", "kamar", "base", "evidence", "unfinished"];
const parts: CostPart[] = ["plan", ...reasons, "trial", "reviewer", "learn", "notes"];
const ways: (keyof Interventions)[] = ["answered", "after_end", "after_stop", "while_working"];

const dayMonth = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" });

function pct(r?: number): string {
  return r === undefined ? "–" : `${Math.round(r * 100)} %`;
}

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
  return t("metrics.weekOf", { day: dayMonth.format(new Date(week + "T12:00:00")) });
}

// Metrics is how far kamar's work goes without a person, week by week: the part of its tasks that reached an approved
// change with nobody stepping in, first, and then what explains it.
export function Metrics() {
  const project = useProject();
  const [repo, setRepo] = useState("");
  const [weeks, setWeeks] = useState("6");
  const [picked, setPicked] = useState("");
  const { data, error } = useData<Data>(scoped(`/metrics?tasks=true&weeks=${weeks}&repo=${encodeURIComponent(repo)}`, project));
  const { data: all } = useData<Data>(scoped(`/metrics?weeks=${weeks}`, project));
  const repos = [...new Set((all?.summaries || []).map((s) => s.repo).filter(Boolean) as string[])].sort();
  const week = picked && data?.weeks.includes(picked) ? picked : data?.weeks[0] || "";
  const total = (w: string) => data?.summaries.find((s) => s.week === w && !s.repo);
  const now = total(week);
  const before = data ? total(data.weeks[data.weeks.indexOf(week) + 1]) : undefined;
  const byRepo = (data?.summaries || []).filter((s) => s.week === week && s.repo);
  const tasks = (data?.tasks || []).filter((x) => x.week === week);
  const empty = data && data.summaries.every((s) => s.tasks === 0);

  return (
    <>
      <Topbar crumbs={[t("nav.metrics")]}>
        {repos.length > 1 && (
          <Select value={repo} onChange={setRepo} label={t("prop.repo")} align="right" options={[{ value: "", label: t("pulls.allRepos") }, ...repos.map((r) => ({ value: r, label: r }))]} />
        )}
        <Select
          value={weeks}
          onChange={setWeeks}
          label={t("metrics.weeks")}
          align="right"
          options={["4", "6", "12", "26"].map((n) => ({ value: n, label: tn("metrics.weeksN", Number(n)) }))}
        />
      </Topbar>
      <div className="scroll">
        {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
        {!data && !error && <Skeleton />}
        {empty && <Empty kind="tasks" title={t("metrics.empty")} desc={t("metrics.emptyDesc")} />}
        {data && now && !empty && (
          <div className="metrics">
            <div className="m-week">
              <span className="m-week-name">{weekName(week, data.weeks)}</span>
              <span className="faint">{tn("metrics.tasksN", now.tasks)} · {tn("metrics.endedN", now.ended)}</span>
            </div>
            <div className="m-cards">
              <Figure
                main
                label={t("metrics.autonomous")}
                value={pct(now.autonomous_rate)}
                sub={t("metrics.autonomousSub", { n: now.autonomous, of: now.ended })}
                delta={delta(now.autonomous_rate, before?.autonomous_rate)}
              />
              <Figure
                label={t("metrics.firstPass")}
                value={pct(now.first_pass_rate)}
                sub={t("metrics.firstPassSub", { n: now.first_pass, of: now.ended })}
                delta={delta(now.first_pass_rate, before?.first_pass_rate)}
              />
              <Figure label={t("metrics.medianRounds")} value={rounds(now.median_rounds)} sub={t("metrics.medianRoundsSub")} />
              <Figure
                label={t("metrics.toMerge")}
                value={span(now.median_to_merge_seconds)}
                sub={tn("metrics.mergedN", now.merged) + (now.merged_alone ? " · " + tn("metrics.mergedAlone", now.merged_alone) : "")}
              />
              <Figure
                label={t("metrics.notesKept")}
                value={String(now.notes_kept ?? 0)}
                sub={tn("metrics.notesStale", now.notes_stale ?? 0)}
              />
              <Figure
                label={t("metrics.planned")}
                value={String(now.planned_ready ?? 0)}
                sub={t("metrics.plannedSub", { alone: now.planned_alone ?? 0, waited: now.planned_waited ?? 0 })}
              />
            </div>

            <div className="section">
              <div className="section-head">{t("metrics.byWeek")}</div>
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
                            <td className="r">{s.ended}/{s.tasks}</td>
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

            {byRepo.length > 1 && (
              <div className="section">
                <div className="section-head">
                  {t("metrics.byRepo")} <span className="n">{weekName(week, data.weeks)}</span>
                </div>
                <div className="m-table card">
                  <table>
                    <thead>
                      <tr>
                        <th>{t("prop.repo")}</th>
                        <th className="r">{t("metrics.tasks")}</th>
                        <th className="r">{t("metrics.autonomousShort")}</th>
                        <th className="r">{t("metrics.firstPassShort")}</th>
                        <th className="r">{t("metrics.roundsShort")}</th>
                        <th className="r">{t("metrics.intervened")}</th>
                        <th className="r">{t("metrics.toMergeShort")}</th>
                        <th className="r">{t("metrics.cost")}</th>
                        <th className="r">{t("metrics.costMedian")}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {byRepo.map((s) => (
                        <tr key={s.repo}>
                          <td>{s.repo}</td>
                          <td className="r">{s.ended}/{s.tasks}</td>
                          <td className="r strong">{pct(s.autonomous_rate)}</td>
                          <td className="r">{pct(s.first_pass_rate)}</td>
                          <td className="r">{rounds(s.median_rounds)}</td>
                          <td className="r">{s.intervened}</td>
                          <td className="r">{span(s.median_to_merge_seconds)}</td>
                          <td className="r">{usd(s.cost_usd)}</td>
                          <td className="r">{usd(s.median_cost_usd)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            )}

            <div className="m-split">
              <Breakdown title={t("metrics.interventions")} n={now.interventions.total} empty={t("metrics.noInterventions")}>
                {ways.map((w) => (
                  <Line key={w} label={t(("metrics.way." + w) as Key)} n={now.interventions[w] || 0} />
                ))}
                {!!now.interventions.by_kamar && <Line label={t("metrics.way.by_kamar")} n={now.interventions.by_kamar} faint />}
              </Breakdown>
              <Breakdown title={t("metrics.roundsWhy")} n={Object.values(now.round_reasons).reduce((a, b) => a + (b || 0), 0)}>
                {reasons.map((r) => (
                  <Line key={r} label={t(("metrics.reason." + r) as Key)} n={now.round_reasons[r] || 0} />
                ))}
              </Breakdown>
              <Breakdown title={t("metrics.ended")} n={now.ended + now.waiting}>
                {(["done", "needs_human", "failed", "waiting", "not_done", "cancelled"] as const).map((s) => (
                  <Line key={s} label={stateName(s)} n={now[s]} />
                ))}
                <div className="m-times faint">
                  {t("metrics.times", { queued: span(now.median_queued_seconds), worked: span(now.median_worked_seconds) })}
                </div>
              </Breakdown>
            </div>

            <CostSection s={now} />

            {now.whys.length > 0 && (
              <div className="section">
                <div className="section-head">{t("metrics.whys")}</div>
                <div className="boxed">
                  {now.whys.map((w) => (
                    <div className="row" key={w.state + w.why}>
                      <StatusIcon state={w.state} />
                      <span className="m-why">{whyText(w.why)}</span>
                      <span className="faint num">{w.n}</span>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {tasks.length > 0 && (
              <div className="section">
                <div className="section-head">
                  {t("nav.tasks")} <span className="n">{tasks.length}</span>
                </div>
                <div className="boxed">
                  {tasks.map((x) => (
                    <TaskRow key={x.id} x={x} />
                  ))}
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </>
  );
}

// delta is how many points a rate moved since the week before, or nothing when either is unknown.
function delta(now?: number, before?: number): number | undefined {
  return now === undefined || before === undefined ? undefined : Math.round((now - before) * 100);
}

function Figure({ label, value, sub, delta, main, title }: { label: string; value: string; sub: string; delta?: number; main?: boolean; title?: string }) {
  return (
    <div className={"m-card card" + (main ? " main" : "")} title={title}>
      <div className="m-label">{label}</div>
      <div className="m-value">{value}</div>
      <div className="m-sub faint">{sub}</div>
      {delta !== undefined && (
        <div className={"m-delta" + (delta > 0 ? " up" : delta < 0 ? " down" : "")}>
          {delta === 0 ? t("metrics.same") : t("metrics.delta", { n: (delta > 0 ? "+" : "") + delta })}
        </div>
      )}
    </div>
  );
}

function Breakdown({ title, n, count, empty, children }: { title: string; n: number; count?: string; empty?: string; children: React.ReactNode }) {
  return (
    <div className="m-break card">
      <div className="m-break-head">
        {title} <span className="faint num">{count ?? n}</span>
      </div>
      {n === 0 && empty ? <div className="faint m-none">{empty}</div> : children}
    </div>
  );
}

function Line({ label, n, faint, value }: { label: string; n: number; faint?: boolean; value?: string }) {
  return (
    <div className={"m-line" + (n === 0 || faint ? " faint" : "")}>
      <span>{label}</span>
      <span className="num">{value ?? n}</span>
    </div>
  );
}

// CostSection is what the week's tasks cost, as Claude Code estimates it: in all, by task, done against ended short,
// by part, and the costliest of them.
function CostSection({ s }: { s: MetricsSummary }) {
  return (
    <div className="section">
      <div className="section-head">{t("metrics.costTitle")}</div>
      <div className="m-cards m-costs">
        <Figure
          label={t("metrics.costTotal")}
          value={usd(s.cost_usd)}
          sub={s.tokens ? t("metrics.costTotalSub", { tasks: tn("metrics.tasksN", s.tasks), tokens: tokensText(s.tokens) }) : tn("metrics.tasksN", s.tasks)}
          title={tokensTitle(s.tokens)}
        />
        <Figure label={t("metrics.costMedian")} value={usd(s.median_cost_usd)} sub={t("metrics.costMedianSub")} />
        <Figure label={t("metrics.costDone")} value={usd(s.cost_done_usd)} sub={t("metrics.costOutcomeSub", { median: usd(s.median_cost_done_usd) })} />
        <Figure label={t("metrics.costShort")} value={usd(s.cost_short_usd)} sub={t("metrics.costOutcomeSub", { median: usd(s.median_cost_short_usd) })} />
      </div>
      <div className="m-split m-cost-split">
        <Breakdown title={t("metrics.costParts")} n={s.cost_usd > 0 ? 1 : 0} count={usd(s.cost_usd)} empty={t("metrics.noCost")}>
          {parts
            .filter((p) => s.cost_parts[p])
            .map((p) => (
              <Line key={p} label={t(("cost.part." + p) as Key)} n={1} value={usd(s.cost_parts[p])} />
            ))}
        </Breakdown>
        <Breakdown title={t("metrics.costliest")} n={s.costliest.length} empty={t("metrics.noCost")}>
          {s.costliest.map((c) => (
            <a className="m-line m-costly" key={c.id} {...link("/tasks/" + c.id)}>
              <StatusIcon state={c.state} />
              <span className="m-why">{c.task}</span>
              <span className="num">{usd(c.usd)}</span>
            </a>
          ))}
        </Breakdown>
      </div>
      <div className="m-cost-note faint">{t("cost.note")}</div>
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
          {x.rounds > 1 && ": " + x.round_reasons.slice(1).map((r) => t(("metrics.reason." + r) as Key)).join(", ")}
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
