import { ChevronLeft, ChevronRight, CircleCheck, CircleDashed, X } from "lucide-react";
import { useState, type ComponentProps, type ReactNode } from "react";
import { Button } from "~/components/ui/button";
import { Chip, toneFill, toneText, type Tone } from "~/components/work/Chip";
import { tokensTitle } from "~/components/work/Cost";
import { Empty } from "~/components/work/Empty";
import { Failure, Hint } from "~/components/work/Form";
import { Select } from "~/components/work/Select";
import { Box, Section } from "~/components/work/SetField";
import { Skeleton } from "~/components/work/Skeleton";
import { stateName, StatusIcon } from "~/components/work/Status";
import { seldom, useData } from "~/data/api";
import type { Metrics, MetricsSummary, MetricsTask, NoteReadVia, ShelfUse } from "~/data/metrics";
import type { Settings } from "~/data/work";
import { t, tn, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, navigate, query, useAddress } from "~/router";
import { pct, usd, whyText } from "~/work/format";
import { causesOf, filtered, filterName, goalsOf, listOf, parts, rounds, short, span, ways, weekName, weekOf, type Filter, type Goal } from "~/work/goals";
import { notePath, uses } from "~/work/notes";
import { scoped, useProject } from "~/work/project";

const tabs = ["summary", "weeks", "tasks", "notes"] as const;
type Tab = (typeof tabs)[number];

// Performance is how far kamar's work goes without a person: the goals of the week and what keeps it from them, by
// repository and in cost; week by week; the week's tasks; and whether the notes of the brain serve.
export function Performance({ s: settings }: { s: Settings }) {
  useAddress();
  const project = useProject();
  const [repo, setRepo] = useState("");
  const [weeks, setWeeks] = useState("6");
  const [picked, setPicked] = useState("");
  const [filter, setFilter] = useState<Filter>();
  const asked = query("tab") as Tab;
  const tab = tabs.includes(asked) ? asked : "summary";
  const { data, error } = useData<Metrics>(scoped(`/metrics?tasks=true&weeks=${weeks}&repo=${encodeURIComponent(repo)}`, project), seldom);
  const { data: all } = useData<Metrics>(scoped(`/metrics?weeks=${weeks}`, project), seldom);
  const { data: brain, error: brainError } = useData<Metrics>(
    tab === "notes" ? scoped(`/metrics?brain=true&weeks=${weeks}&repo=${encodeURIComponent(repo)}`, project) : null,
    seldom,
  );
  const repos = [...new Set((all?.summaries || []).map((s) => s.repo).filter(Boolean) as string[])].sort();
  const go = (to: Tab) => navigate("/settings/performance" + (to === "summary" ? "" : "?tab=" + to), true);
  const week = picked && data?.weeks.includes(picked) ? picked : data?.weeks[0] || "";
  const at = data ? data.weeks.indexOf(week) : -1;
  const total = (w: string) => data?.summaries.find((s) => s.week === w && !s.repo);
  const now = total(week);
  const before = data ? total(data.weeks[at + 1]) : undefined;
  const byRepo = (data?.summaries || []).filter((s) => s.week === week && s.repo && s.tasks > 0);
  const tasks = (data?.tasks || []).filter((x) => x.week === week);
  const empty = !!data && data.summaries.every((s) => s.tasks === 0);
  const merges = (name?: string) => {
    const r = settings.repos.find((r) => name && (r.shown === name || r.name === name || r.github === name));
    return r ? r.automerge === "safe" : undefined;
  };
  return (
    <>
      <div className="mb-6 flex flex-wrap items-center gap-2 border-b max-md:gap-y-0">
        <div aria-label={t("settings.pagePerformance")} className="flex gap-4 overflow-x-auto overflow-y-hidden [scrollbar-width:none]" role="tablist">
          {tabs.map((x) => (
            <button
              aria-selected={tab === x}
              className="-mb-px cursor-pointer whitespace-nowrap border-transparent border-b-2 py-2 text-muted-foreground text-sm outline-none hover:text-foreground focus-visible:text-foreground focus-visible:underline aria-selected:border-foreground aria-selected:font-medium aria-selected:text-foreground max-md:py-3"
              key={x}
              onClick={() => go(x)}
              role="tab"
              type="button"
            >
              {t(`metrics.tab.${x}`)}
            </button>
          ))}
        </div>
        <div className="ms-auto flex flex-wrap items-center gap-2 pb-2">
          {repos.length > 1 && (
            <Select
              align="right"
              label={t("prop.repo")}
              onChange={setRepo}
              options={[{ value: "", label: t("pulls.allRepos") }, ...repos.map((r) => ({ value: r, label: short(r) }))]}
              value={repo}
            />
          )}
          {data && week && tab !== "notes" && tab !== "weeks" && (
            <div className="flex items-center gap-0.5">
              <Button aria-label={t("metrics.olderWeek")} disabled={at >= data.weeks.length - 1} onClick={() => setPicked(data.weeks[at + 1])} size="icon-sm" variant="ghost-muted">
                <ChevronLeft />
              </Button>
              <span className="text-xs tabular-nums" title={weekName(week, data.weeks)}>
                {weekOf(week)}
              </span>
              <Button aria-label={t("metrics.newerWeek")} disabled={at <= 0} onClick={() => setPicked(data.weeks[at - 1])} size="icon-sm" variant="ghost-muted">
                <ChevronRight />
              </Button>
            </div>
          )}
        </div>
      </div>
      {error && !data && <Failure>{t("common.error", { why: error })}</Failure>}
      {!data && !error && <Skeleton />}
      {empty && tab !== "notes" && <Empty desc={t("metrics.emptyDesc")} kind="tasks" title={t("metrics.empty")} />}
      {tab === "notes" &&
        (brain ? <Notes shelves={brain.brain || []} weeks={brain.weeks.length} /> : brainError ? <Failure>{t("common.error", { why: brainError })}</Failure> : <Skeleton />)}
      {data && now && !empty && tab === "summary" && (
        <Summary
          before={before}
          byRepo={byRepo}
          go={(f) => {
            setFilter(f);
            go("tasks");
          }}
          merges={merges}
          now={now}
          tasks={tasks}
        />
      )}
      {data && !empty && tab === "weeks" && (
        <Section
          action={
            <Select
              align="right"
              label={t("metrics.weeks")}
              onChange={setWeeks}
              options={["4", "6", "12", "26"].map((n) => ({ value: n, label: tn("metrics.weeksN", Number(n)) }))}
              value={weeks}
            />
          }
          title={t("metrics.byWeek")}
        >
          <Table>
            <thead>
              <tr>
                <Th>{t("metrics.week")}</Th>
                <Th right>{t("metrics.tasks")}</Th>
                <Th right>{t("metrics.autonomousShort")}</Th>
                <Th right>{t("metrics.firstPassShort")}</Th>
                <Th right>{t("metrics.roundsShort")}</Th>
                <Th right>{t("metrics.intervened")}</Th>
                <Th right>{stateName("needs_human")}</Th>
                <Th right>{stateName("failed")}</Th>
                <Th right>{t("metrics.toMergeShort")}</Th>
                <Th right>{t("metrics.cost")}</Th>
              </tr>
            </thead>
            <tbody>
              {data.weeks.map((w) => {
                const s = total(w);
                return (
                  s && (
                    <tr key={w}>
                      <Td>
                        <button
                          className="cursor-pointer whitespace-nowrap outline-none hover:underline focus-visible:underline"
                          onClick={() => {
                            setPicked(w);
                            go("summary");
                          }}
                          type="button"
                        >
                          {weekName(w, data.weeks)}
                        </button>
                      </Td>
                      <Td right>
                        {s.ended}/{s.tasks}
                      </Td>
                      <Td className="font-medium" right>
                        {pct(s.autonomous_rate)}
                      </Td>
                      <Td right>{pct(s.first_pass_rate)}</Td>
                      <Td right>{rounds(s.median_rounds)}</Td>
                      <Td right>{s.intervened}</Td>
                      <Td right>{s.needs_human}</Td>
                      <Td right>{s.failed}</Td>
                      <Td right>{span(s.median_to_merge_seconds)}</Td>
                      <Td right>{usd(s.cost_usd)}</Td>
                    </tr>
                  )
                );
              })}
            </tbody>
          </Table>
        </Section>
      )}
      {data && !empty && tab === "tasks" && <Tasks filter={filter} tasks={filtered(tasks, filter)} unfilter={() => setFilter(undefined)} />}
    </>
  );
}

function Table(props: ComponentProps<"table">) {
  return (
    <div className="overflow-x-auto rounded-xl border bg-card">
      <table className="w-full border-collapse text-sm [&_tbody_tr]:border-t" {...props} />
    </div>
  );
}

function Th({ right, children }: { right?: boolean; children: ReactNode }) {
  return <th className={cn("whitespace-nowrap px-3 py-2 font-normal text-muted-foreground text-xs", right ? "text-end" : "text-start")}>{children}</th>;
}

function Td({ right, className, ...props }: ComponentProps<"td"> & { right?: boolean }) {
  return <td className={cn("px-3 py-2", right && "whitespace-nowrap text-end tabular-nums", className)} {...props} />;
}

function Summary({
  now,
  before,
  byRepo,
  tasks,
  merges,
  go,
}: {
  now: MetricsSummary;
  before?: MetricsSummary;
  byRepo: MetricsSummary[];
  tasks: MetricsTask[];
  merges: (repo?: string) => boolean | undefined;
  go: (f: Filter) => void;
}) {
  const goals = goalsOf(now, before);
  const met = goals.filter((g) => g.state === "met").length;
  const causes = causesOf(
    now,
    goals,
    tasks,
    byRepo.filter((s) => merges(s.repo) === false),
  );
  const [more, setMore] = useState(false);
  const alone = byRepo.filter((s) => merges(s.repo)).map((s) => short(s.repo || ""));
  return (
    <>
      <Section desc={`${t("metrics.goalsMet", { n: met, of: goals.length })} · ${tn("metrics.endedN", now.ended)}`} title={t("metrics.goalsTitle")}>
        <div className="grid grid-cols-2 gap-3 max-sm:grid-cols-1">
          {goals.map((g) => (
            <GoalCard g={g} key={g.id} />
          ))}
        </div>
      </Section>
      <Section desc={t("metrics.causesSub")} title={t("metrics.causesTitle")}>
        <Box>
          {causes.length === 0 && <p className="px-4 py-3 text-muted-foreground text-sm">{t("metrics.noCauses")}</p>}
          {(more ? causes : causes.slice(0, 5)).map((c) => (
            <div className="flex items-center gap-3 px-4 py-3" key={c.key}>
              <span className="w-7 shrink-0 text-end font-medium text-sm tabular-nums">{c.n}</span>
              <div className="min-w-0 flex-1">
                <div className="wrap-anywhere text-sm">{c.text}</div>
                <div className="text-muted-foreground text-xs">{t(`metrics.goal.${c.goal}`)}</div>
              </div>
              {c.action.to ? (
                <Button render={<a {...link(c.action.to)} />} variant="outline">
                  {c.action.label}
                </Button>
              ) : (
                <Button onClick={() => c.action.filter && go(c.action.filter)} variant="outline">
                  {c.action.label}
                </Button>
              )}
            </div>
          ))}
          {causes.length > 5 && (
            <div className="p-1.5 text-center">
              <Button onClick={() => setMore(!more)} variant="ghost-muted">
                {more ? t("metrics.causesLess") : t("metrics.causesMore", { n: causes.length - 5 })}
              </Button>
            </div>
          )}
        </Box>
      </Section>
      {byRepo.length > 0 && (
        <Section title={t("metrics.byRepo")}>
          <Table>
            <thead>
              <tr>
                <Th>{t("prop.repo")}</Th>
                <Th right>{t("metrics.tasks")}</Th>
                <Th right>{t("metrics.autonomousCol")}</Th>
                <Th right>{t("metrics.firstPassShort")}</Th>
                <Th right>{t("metrics.aloneShort")}</Th>
                <Th right>{t("metrics.cost")}</Th>
              </tr>
            </thead>
            <tbody>
              {byRepo.map((s) => (
                <tr key={s.repo}>
                  <Td title={s.repo}>
                    <RepoName name={s.repo || ""} />
                  </Td>
                  <Td right>{s.ended}</Td>
                  <Td right>{pct(s.autonomous_rate)}</Td>
                  <Td right>{pct(s.first_pass_rate)}</Td>
                  <Td right>
                    {merges(s.repo) === false ? <span className="text-muted-foreground">{t("metrics.aloneOff")}</span> : t("metrics.nOf", { n: s.merged_alone, of: s.ended })}
                  </Td>
                  <Td right>{usd(s.cost_usd)}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
          <div className="mt-2.5">
            <Hint>{alone.length ? t("metrics.aloneNote", { repos: listOf(alone) }) : t("metrics.aloneNoteNone")}</Hint>
          </div>
        </Section>
      )}
      <Cost before={before} s={now} />
    </>
  );
}

function GoalCard({ g }: { g: Goal }) {
  const label = t(`metrics.goal.${g.id}`);
  const tone: Tone = g.state === "met" ? "green" : g.state === "unmeasured" ? "gray" : "orange";
  const Icon = g.state === "met" ? CircleCheck : CircleDashed;
  const status =
    g.state === "met" ? t("metrics.goalMet") : g.state === "near" ? t("metrics.goalShort", { n: g.gap }) : g.state === "far" ? t("metrics.goalFar") : t("metrics.goalUnmeasured");
  return (
    <div className="rounded-xl border bg-card px-4 py-3.5">
      <div className="flex items-start justify-between gap-3">
        <span className="font-medium text-sm">{label}</span>
        <span className={cn("flex shrink-0 items-center gap-1 text-xs", toneText[tone])}>
          <Icon className="size-3.5" /> {status}
        </span>
      </div>
      <div className="mt-2 flex items-baseline gap-2">
        <span className="font-semibold text-xl tabular-nums">{g.value === undefined ? "–" : g.value + " %"}</span>
        <span className="text-muted-foreground text-xs">{t(`metrics.aim.${g.id}`)}</span>
      </div>
      <div aria-label={label} aria-valuemax={100} aria-valuemin={0} aria-valuenow={g.value} className="relative mt-2 h-1.5 rounded-full bg-muted" role="meter">
        {g.value !== undefined && (
          <span className={cn("absolute inset-y-0 left-0 rounded-full", g.state === "met" ? "bg-success" : "bg-warning")} style={{ width: Math.min(100, g.value) + "%" }} />
        )}
        {g.target !== undefined && <span className="absolute -inset-y-0.5 w-0.5 rounded-full bg-foreground" style={{ left: g.target + "%" }} />}
      </div>
      <p className="mt-2 text-muted-foreground text-xs leading-normal">
        {g.state === "unmeasured"
          ? t(("metrics.why." + g.id) as Key)
          : t("metrics.nOfTasks", { n: g.n, of: g.of }) + (g.before !== undefined ? " · " + t("metrics.lastWeekPct", { n: g.before }) : "")}
      </p>
    </div>
  );
}

const marks: Tone[] = ["blue", "purple", "green", "orange", "gray", "red"];

// RepoName is a repository, or a shelf of the brain, under a mark of its own color.
function RepoName({ name }: { name: string }) {
  let h = 0;
  for (const c of name) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  const tone = marks[h % marks.length];
  return (
    <span className="inline-flex min-w-0 items-center gap-2">
      <span aria-hidden="true" className={cn("flex size-5 shrink-0 items-center justify-center rounded-md font-medium text-2xs", toneFill[tone], toneText[tone])}>
        {short(name)[0]?.toUpperCase()}
      </span>
      <span className="truncate">{short(name)}</span>
    </span>
  );
}

// Bars compares amounts: each with its name, a bar of its share of the most, and how much it is.
function Bars({ rows, label }: { rows: { key: string; name: string; share: number; n: string; more?: string; title?: string; to?: string }[]; label: string }) {
  return (
    <ul aria-label={label} className="space-y-1.5 text-xs">
      {rows.map((r) => (
        <li className="grid grid-cols-[minmax(0,10rem)_1fr_auto] items-center gap-3" key={r.key} title={r.title}>
          {r.to ? (
            <a className="truncate outline-none hover:underline focus-visible:underline" {...link(r.to)}>
              {r.name}
            </a>
          ) : (
            <span className="truncate">{r.name}</span>
          )}
          <span aria-hidden="true" className="h-1.5 rounded-full bg-muted">
            <span className="block h-full rounded-full bg-info" style={{ width: Math.max(1, r.share * 100) + "%" }} />
          </span>
          <span className="text-end tabular-nums">
            {r.n} {r.more && <span className="inline-block w-10 text-muted-foreground">{r.more}</span>}
          </span>
        </li>
      ))}
    </ul>
  );
}

// Cost is what the week's tasks cost, as Claude Code estimates it: in all, the median by task, by part, and the
// costliest of them.
function Cost({ s, before }: { s: MetricsSummary; before?: MetricsSummary }) {
  const by = parts
    .map((p) => ({ p, usd: s.cost_parts[p] || 0 }))
    .filter((x) => x.usd > 0)
    .sort((a, b) => b.usd - a.usd);
  const share = (n: number) => {
    const r = (n / s.cost_usd) * 100;
    return r > 0 && r < 1 ? "<1 %" : Math.round(r) + " %";
  };
  if (s.cost_usd === 0)
    return (
      <Section title={t("metrics.costTitle")}>
        <p className="rounded-xl border bg-card px-4 py-3 text-muted-foreground text-sm">{t("metrics.noCost")}</p>
      </Section>
    );
  return (
    <Section desc={t("metrics.costShortNote")} title={t("metrics.costTitle")}>
      <div className="divide-y rounded-xl border bg-card">
        <div className="flex flex-wrap gap-x-10 gap-y-3 px-4 py-3.5 text-muted-foreground text-xs">
          <div title={tokensTitle(s.tokens)}>
            <div className="font-semibold text-foreground text-xl tabular-nums">{usd(s.cost_usd)}</div>
            {before ? t("metrics.costBefore", { usd: usd(before.cost_usd) }) : tn("metrics.tasksN", s.tasks)}
          </div>
          <div>
            <div className="font-semibold text-foreground text-xl tabular-nums">{usd(s.median_cost_usd)}</div>
            {t("metrics.costMedianLow")}
          </div>
          {!!s.usage_reads && <p className="self-end">{tn("metrics.usageReads", s.usage_reads, { usd: usd(s.usage_reads_usd || 0) })}</p>}
        </div>
        <div className="px-4 py-3.5">
          <Bars label={t("metrics.costTitle")} rows={by.map((x) => ({ key: x.p, name: t(`cost.part.${x.p}`), share: x.usd / by[0].usd, n: usd(x.usd), more: share(x.usd) }))} />
        </div>
        {!!s.costliest?.length && (
          <div className="px-2 py-2.5">
            <h3 className="px-2 pb-1 text-muted-foreground text-xs">{t("metrics.costliest")}</h3>
            {s.costliest.slice(0, 5).map((c) => (
              <a
                className="flex items-center gap-2.5 rounded-md px-2 py-1.5 text-sm outline-none hover:bg-accent focus-visible:bg-accent max-md:py-2.5"
                key={c.id}
                {...link("/tasks/" + c.id)}
              >
                <StatusIcon state={c.state} />
                <span className="min-w-0 flex-1 truncate">{c.task}</span>
                <span className="text-xs tabular-nums">{usd(c.usd)}</span>
              </a>
            ))}
          </div>
        )}
      </div>
    </Section>
  );
}

function Tasks({ tasks, filter, unfilter }: { tasks: MetricsTask[]; filter?: Filter; unfilter: () => void }) {
  return (
    <Section
      action={
        filter && (
          <Button onClick={unfilter} size="sm" title={t("metrics.unfilter")} variant="outline">
            <span className="max-w-60 truncate">{filterName(filter)}</span> <X />
          </Button>
        )
      }
      title={tn("metrics.tasksN", tasks.length)}
    >
      {tasks.length > 0 && (
        <Box>
          {tasks.map((x) => {
            const said = ways.filter((w) => x.interventions[w]).map((w) => `${t(`metrics.way.${w}` as Key)} ${x.interventions[w]}`);
            const sub = [
              x.repo,
              tn("metrics.roundsN", x.rounds) +
                (x.rounds > 1
                  ? ": " +
                    x.round_reasons
                      .slice(1)
                      .map((r) => t(`metrics.reason.${r}`))
                      .join(", ")
                  : ""),
              x.why && x.state !== "done" && whyText(x.why),
            ];
            return (
              <a className="flex items-start gap-3 px-4 py-3 outline-none hover:bg-accent/50 focus-visible:bg-accent" key={x.id} {...link("/tasks/" + x.id)}>
                <span className="mt-0.5">
                  <StatusIcon state={x.state} />
                </span>
                <span className="min-w-0 flex-1">
                  <span className="line-clamp-2 text-sm">{x.task}</span>
                  <span className="wrap-anywhere block text-muted-foreground text-xs">{sub.filter(Boolean).join(" · ")}</span>
                  <span className="mt-1.5 flex flex-wrap gap-1.5 empty:hidden">
                    {x.autonomous && <Chip tone="green">{t("metrics.tag.autonomous")}</Chip>}
                    {x.first_pass && <Chip tone="blue">{t("metrics.tag.firstPass")}</Chip>}
                    {said.length > 0 && (
                      <Chip title={said.join(" · ")} tone="orange">
                        {tn("metrics.tag.intervened", x.interventions.total)}
                      </Chip>
                    )}
                  </span>
                </span>
                {x.cost.usd > 0 && (
                  <span className="text-muted-foreground text-xs tabular-nums" title={tokensTitle(x.cost.tokens)}>
                    {usd(x.cost.usd)}
                  </span>
                )}
              </a>
            );
          })}
        </Box>
      )}
    </Section>
  );
}

const vias: NoteReadVia[] = ["prompt", "file", "search", "index", "other"];

// How many of a shelf's unused notes show before «more».
const listed = 8;

// Notes is whether the notes of the brain serve, by shelf. It archives nothing and asks nothing: it only tells.
function Notes({ shelves, weeks }: { shelves: ShelfUse[]; weeks: number }) {
  if (!shelves.length) return <Empty desc={t("metrics.notes.emptyDesc")} kind="tasks" title={t("metrics.notes.empty")} />;
  return (
    <Section desc={tn("metrics.notes.sub", weeks)} title={t("metrics.notes.title")}>
      <div className="space-y-4">
        {shelves.map((s) => (
          <Shelf key={s.shelf} s={s} />
        ))}
      </div>
    </Section>
  );
}

function Part({ title, none, children }: { title: string; none?: string; children?: ReactNode }) {
  return (
    <section className="px-4 py-3.5">
      <h3 className="mb-2 font-medium text-xs">{title}</h3>
      {none ? <p className="text-muted-foreground text-xs">{none}</p> : children}
    </section>
  );
}

function Names({ notes }: { notes: { path: string; name: string }[] }) {
  return (
    <ul className="flex flex-wrap gap-1.5">
      {notes.map((n) => (
        <li className="min-w-0" key={n.path}>
          <a
            className="block truncate rounded-md bg-muted px-1.5 py-0.5 text-xs outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring max-md:py-1.5"
            {...link(notePath(n.path))}
          >
            {n.name}
          </a>
        </li>
      ))}
    </ul>
  );
}

function Told({ rows }: { rows: { key: string; name: string; text: string; id?: string; to: string }[] }) {
  return (
    <ul className="space-y-1">
      {rows.map((r) => (
        <li key={r.key}>
          <a className="-mx-2 block rounded-md px-2 py-1 text-xs outline-none hover:bg-accent focus-visible:bg-accent" {...link(r.to)}>
            <span className="font-medium">{r.name}</span> <span className="text-muted-foreground">{r.text}</span>{" "}
            {r.id && <span className="font-mono text-2xs text-muted-foreground">{r.id}</span>}
          </a>
        </li>
      ))}
    </ul>
  );
}

function Shelf({ s }: { s: ShelfUse }) {
  const [more, setMore] = useState(false);
  const { serving = [], confusing = [], ignored = [], received = [], unused = [], repeated = [] } = s;
  return (
    <div className="divide-y rounded-xl border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 px-4 py-3 text-sm">
        <RepoName name={s.shelf === "me" ? t("metrics.notes.me") : s.shelf} />
        <span className="text-muted-foreground text-xs">
          {tn("metrics.notes.count", s.notes)} · {t("metrics.notes.receivedBy", { notes: s.received_notes, tasks: s.tasks })}
        </span>
      </div>
      <Part none={received.length ? undefined : t("metrics.notes.noneReceived")} title={t("metrics.notes.most")}>
        <Bars
          label={t("metrics.notes.most")}
          rows={received.map((n) => ({
            key: n.path,
            name: n.name,
            share: n.tasks / received[0].tasks,
            n: tn("metrics.tasksN", n.tasks),
            title: t("metrics.notes.how", { block: n.block, files: n.files }),
            to: notePath(n.path),
          }))}
        />
      </Part>
      <Part none={serving.length ? undefined : t("metrics.notes.noServing")} title={t("metrics.notes.serving")}>
        <Bars
          label={t("metrics.notes.serving")}
          rows={serving.map((n) => ({ key: n.path, name: n.name, share: n.score, n: String(Math.round(n.score * 100)), title: uses(n), to: notePath(n.path) }))}
        />
      </Part>
      <Part none={unused.length ? undefined : t("metrics.notes.allUsed")} title={tn("metrics.notes.unused", s.unused_weeks)}>
        <Names notes={more ? unused : unused.slice(0, listed)} />
        {unused.length > listed && (
          <Button className="mt-1.5" onClick={() => setMore(!more)} size="sm" variant="ghost-muted">
            {more ? t("metrics.causesLess") : t("metrics.causesMore", { n: unused.length - listed })}
          </Button>
        )}
      </Part>
      <Part none={ignored.length ? undefined : t("metrics.notes.noIgnored")} title={tn("metrics.notes.ignored", s.ignored_after || 3)}>
        <Names notes={ignored} />
      </Part>
      <Part none={repeated.length ? undefined : t("metrics.notes.noRepeats")} title={t("metrics.notes.repeated")}>
        <Told rows={repeated.map((r) => ({ key: r.task + r.round + r.path + r.problem, name: r.name, text: r.problem, id: r.task, to: "/tasks/" + r.task }))} />
      </Part>
      <Part none={confusing.length ? undefined : t("metrics.notes.noConfusing")} title={t("metrics.notes.confusing")}>
        <Told
          rows={confusing.map((n) => ({
            key: n.path,
            name: n.name,
            text: n.confused_why || t("metrics.notes.noWhy"),
            id: n.confused_task,
            to: n.confused_task ? "/tasks/" + n.confused_task : notePath(n.path),
          }))}
        />
      </Part>
      <Part none={s.reads.total ? undefined : t("metrics.notes.noReads")} title={t("metrics.notes.reads")}>
        <Bars
          label={t("metrics.notes.reads")}
          rows={vias.map((v) => {
            const n = s.reads.via[v] || 0;
            return { key: v, name: t(`metrics.notes.via.${v}`), share: n / s.reads.total, n: String(n), more: pct(n / s.reads.total) };
          })}
        />
        <div className="mt-2">
          <Hint>{t("metrics.notes.prompted", { n: s.reads.prompted, of: s.reads.total })}</Hint>
        </div>
      </Part>
    </div>
  );
}
