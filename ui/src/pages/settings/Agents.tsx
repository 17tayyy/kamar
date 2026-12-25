import {
  BookOpenCheck,
  Bot,
  Check,
  ChevronRight,
  CircleAlert,
  CircleCheck,
  CircleDashed,
  CircleX,
  FileText,
  ListChecks,
  MousePointerClick,
  ShieldCheck,
  Sparkles,
  type LucideIcon,
} from "lucide-react";
import { Button } from "~/components/ui/button";
import { Chip, toneText, type Tone } from "~/components/work/Chip";
import { Failure } from "~/components/work/Form";
import { Box, Field, Row, Section } from "~/components/work/SetField";
import { Skeleton } from "~/components/work/Skeleton";
import { StatusIcon } from "~/components/work/Status";
import { seldom, useData } from "~/data/api";
import { agentsWeek } from "~/data/settingsAt";
import type { AgentName, AgentWeek, Metrics } from "~/data/metrics";
import type { PullLine, Settings, Status } from "~/data/work";
import { locale, t, tn, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, query, useAddress } from "~/router";
import { at, usd } from "~/work/format";
import { anchor } from "~/work/options";
import { scoped, useProject } from "~/work/project";

type Role = AgentName | "briefs";

// The agents, in the order a task meets them, with how many things each looks at.
const roles: { id: Role; icon: LucideIcon; looks: number }[] = [
  { id: "plan", icon: ListChecks, looks: 3 },
  { id: "task", icon: Bot, looks: 3 },
  { id: "trial", icon: MousePointerClick, looks: 3 },
  { id: "reviewer", icon: ShieldCheck, looks: 4 },
  { id: "learn", icon: Sparkles, looks: 3 },
  { id: "notes", icon: BookOpenCheck, looks: 3 },
  { id: "briefs", icon: FileText, looks: 3 },
];

const list = new Intl.ListFormat(locale, { type: "conjunction" });
const rowLink = "block outline-none hover:bg-accent/50 focus-visible:bg-accent";

// Agents is who does each part of a task, what it did this week and what it cost; each opens its own page.
export function Agents({ s }: { s: Settings }) {
  useAddress();
  const project = useProject();
  const picked = roles.find((r) => r.id === query("agent"));
  const { data: metrics, error } = useData<Metrics>(scoped("/metrics?weeks=1&agents=true", project), seldom);
  const { data: status } = useData<Status>(scoped("/status", project));
  const of = (id: Role) => metrics?.agents?.find((a) => a.agent === id);
  if (picked) return <Agent a={of(picked.id)} key={picked.id} looks={picked.looks} role={picked.id} s={s} status={status} />;
  const week = metrics?.summaries.find((s) => !s.repo);
  return (
    <Section desc={t("agents.rolesDesc")} title={t("nav.agents")}>
      {error && !metrics && <Failure>{t("common.error", { why: error })}</Failure>}
      <Box>
        {roles.map((r) => (
          <a className={rowLink} key={r.id} {...link("/settings/agents?agent=" + r.id)}>
            <Row
              end={
                <>
                  <span className="text-muted-foreground text-xs max-sm:hidden">{metrics ? weekText(r.id, of(r.id), status) : ""}</span>
                  <span className="w-16 text-end text-xs tabular-nums" title={r.id === "briefs" ? t("agents.briefs.noCost") : undefined}>
                    {r.id === "briefs" ? "–" : metrics ? usd(of(r.id)?.usd ?? 0) : ""}
                  </span>
                  <ChevronRight className="size-3.5 text-muted-foreground" />
                </>
              }
              icon={<r.icon />}
              sub={
                <>
                  {t(`agents.${r.id}.short`)}
                  {metrics && <span className="block sm:hidden">{weekText(r.id, of(r.id), status)}</span>}
                </>
              }
              title={t(`agents.${r.id}`)}
            />
          </a>
        ))}
      </Box>
      {week && (
        <a
          className="mt-3 flex items-center gap-3 rounded-xl bg-muted/60 px-4 py-3 text-sm outline-none hover:bg-accent focus-visible:bg-accent"
          title={t("agents.totalHint")}
          {...link("/settings/performance")}
        >
          <span className="min-w-0 flex-1 font-medium">{t("agents.total")}</span>
          <span className="text-muted-foreground text-xs">{tn("metrics.tasksN", week.tasks)}</span>
          <span className="text-xs tabular-nums">{usd(week.cost_usd)}</span>
          <ChevronRight className="size-3.5 text-muted-foreground" />
        </a>
      )}
      {!metrics && !error && <Skeleton rows={2} />}
    </Section>
  );
}

// weekText is what an agent did this week, in a few words.
function weekText(id: Role, a: AgentWeek | undefined, status?: Status): string {
  if (id === "briefs") {
    const p = status?.pending_merge;
    if (!p) return "";
    return p.without_fresh_brief ? t("agents.briefs.week", { open: p.open, stale: p.without_fresh_brief }) : tn("agents.briefs.weekFresh", p.open);
  }
  if (!a || a.runs === 0) return t("agents.idle");
  const c = (n: string) => a.counts[n] || 0;
  switch (id) {
    case "plan":
      return tn("agents.plan.week", a.tasks, { ready: c("ready") });
    case "task":
      return tn("metrics.tasksN", a.tasks) + " · " + tn("metrics.roundsN", c("rounds"));
    case "trial":
      return a.repos.length ? t("agents.trial.week", { repos: list.format(a.repos.map((r) => r.split("/").pop() || r)) }) : tn("agents.trial.tried", c("tried"));
    case "reviewer":
      return tn("metrics.roundsN", c("reviewed")) + " · " + tn("agents.reviewer.back", c("sent_back"));
    case "learn":
      return tn("agents.learn.week", c("proposed"));
    case "notes":
      return tn("agents.notes.week", c("kept"), { dropped: c("dropped") });
  }
  return "";
}

// Agent is one agent's page: what it does and its week, what it looks at, what it may touch and runs with, and its
// latest results.
function Agent({ role, a, status, looks, s }: { role: Role; a?: AgentWeek; status?: Status; looks: number; s: Settings }) {
  const said = explain(role, a);
  const run = s.agents?.[role];
  return (
    <>
      <a className="mb-3 inline-block text-muted-foreground text-xs hover:text-foreground" {...link(agentsWeek)}>
        ← {t("nav.agents")}
      </a>
      <Section desc={t(`agents.${role}.does`)} title={t(`agents.${role}`)}>
        <div className="grid grid-cols-3 divide-x rounded-xl border bg-card">
          {figures(role, a, status).map((f) => (
            <div className="min-w-0 px-4 py-3.5 max-sm:px-3" key={f.label}>
              <div className="font-semibold text-xl tabular-nums">{f.n}</div>
              <div className="text-muted-foreground text-xs leading-normal">{f.label}</div>
            </div>
          ))}
        </div>
        <p className="mt-2.5 text-muted-foreground text-xs leading-normal">{t("agents.thisWeekShort") + (said ? " · " + said : "")}</p>
      </Section>
      <Section title={t("agents.looks")}>
        <Box>
          {Array.from({ length: looks }, (_, i) => (
            <p className="flex items-start gap-3 px-4 py-3 text-sm leading-normal" key={i}>
              <Check className="mt-0.5 size-4 shrink-0 text-success-foreground" />
              {t(`agents.${role}.look${i + 1}` as Key)}
            </p>
          ))}
        </Box>
      </Section>
      <Section desc={t(`agents.${role}.mayLong`)} title={t("agents.mayTouch")}>
        {run && (
          <Box>
            <Field desc={t("agents.runsWithDesc")} label={t("agents.runsWith")}>
              <div className="flex flex-wrap items-center gap-1.5">
                <Chip>{run.model || "–"}</Chip>
                <Chip>{run.effort || "–"}</Chip>
                <Button render={<a {...link("/settings/factory#" + anchor(`agents.${role}.model`))} />} variant="ghost-muted">
                  {t("agents.change")}
                </Button>
              </div>
            </Field>
          </Box>
        )}
      </Section>
      <Section title={t(role === "reviewer" ? "agents.verdicts" : "agents.latest")}>
        {role === "briefs" ? <Briefs pulls={status?.pending_merge?.newest} /> : <Latest a={a} role={role} />}
      </Section>
    </>
  );
}

// figures are the three numbers of an agent's week.
function figures(id: Role, a: AgentWeek | undefined, status?: Status): { n: number; label: string }[] {
  const c = (n: string) => a?.counts[n] || 0;
  switch (id) {
    case "plan":
      return [
        { n: a?.tasks || 0, label: t("agents.fig.issues") },
        { n: c("ready"), label: t("agents.fig.ready") },
        { n: c("waited"), label: t("agents.fig.waited") },
      ];
    case "task":
      return [
        { n: a?.tasks || 0, label: t("agents.fig.tasks") },
        { n: c("rounds"), label: t("agents.fig.rounds") },
        { n: c("extra"), label: t("agents.fig.extra") },
      ];
    case "trial":
      return [
        { n: c("tried"), label: t("agents.fig.tried") },
        { n: c("not_run"), label: t("agents.fig.notRun") },
        { n: a?.tasks || 0, label: t("agents.fig.tasks") },
      ];
    case "reviewer":
      return [
        { n: c("reviewed"), label: t("agents.fig.reviewed") },
        { n: c("sent_back"), label: t("agents.fig.back") },
        { n: c("no_verdict"), label: t("agents.fig.noVerdict") },
      ];
    case "learn":
      return [
        { n: a?.tasks || 0, label: t("agents.fig.tasks") },
        { n: c("proposed"), label: t("agents.fig.proposed") },
        { n: a?.runs || 0, label: t("agents.fig.runs") },
      ];
    case "notes":
      return [
        { n: c("kept"), label: t("agents.fig.kept") },
        { n: c("dropped"), label: t("agents.fig.dropped") },
        { n: a?.tasks || 0, label: t("agents.fig.tasks") },
      ];
    case "briefs": {
      const p = status?.pending_merge;
      return [
        { n: p?.open || 0, label: t("agents.fig.open") },
        { n: (p?.open || 0) - (p?.without_fresh_brief || 0), label: t("agents.fig.fresh") },
        { n: p?.overlapping || 0, label: t("agents.fig.overlapping") },
      ];
    }
  }
}

function explain(id: Role, a: AgentWeek | undefined): string {
  const c = (n: string) => a?.counts[n] || 0;
  if (id === "briefs") return t("agents.briefs.noCost");
  if (!a || a.runs === 0) return "";
  const cost = t("agents.cost", { usd: usd(a.usd), runs: a.runs });
  switch (id) {
    case "task":
      return cost + " " + t("agents.task.explain", { done: c("done"), short: c("short") });
    case "reviewer":
      return cost + " " + t("agents.reviewer.explain", { approved: c("approved"), minors: c("minors") });
    case "notes":
      return cost + (c("stale") ? " " + tn("agents.notes.stale", c("stale")) : "");
  }
  return cost;
}

const good = ["ready", "tried", "approved", "minors", "learned", "kept", "fresh"];
const wait = ["waited", "not_run", "sent_back", "proposed"];
const bad = ["invalid", "no_verdict", "failed"];

// verdict is the icon, the color and the words of one result of an agent.
function verdict(id: Role, v: string): { icon: LucideIcon; tone: Tone; label: string } {
  const key = ("agents.v." + id + "." + v) as Key;
  const label = t(key) === key ? v : t(key);
  if (good.includes(v)) return { icon: CircleCheck, tone: "green", label };
  if (wait.includes(v)) return { icon: CircleAlert, tone: "orange", label };
  if (bad.includes(v)) return { icon: CircleX, tone: "red", label };
  return { icon: CircleDashed, tone: "gray", label };
}

function Mark({ v }: { v: { icon: LucideIcon; tone: Tone } }) {
  return (
    <span className={cn("flex shrink-0", toneText[v.tone])}>
      <v.icon className="size-4" />
    </span>
  );
}

function Latest({ role, a }: { role: Role; a?: AgentWeek }) {
  // A note the brain has not taken yet is kamar's to decide.
  const latest = (a?.latest || []).filter((o) => role !== "notes" || o.verdict !== "waiting");
  if (!latest.length) return <p className="text-muted-foreground text-sm">{t("agents.noLatest")}</p>;
  return (
    <Box>
      {latest.map((o, i) => {
        const v = verdict(role, o.verdict);
        const head = role === "task" ? tn("metrics.roundsN", o.n || 0) : v.label;
        return (
          <a className={rowLink} key={o.id + i} {...link("/tasks/" + o.id)}>
            <Row
              end={<span className="text-muted-foreground text-xs">{at(o.at)}</span>}
              icon={
                role === "task" ? (
                  <span className="flex shrink-0">
                    <StatusIcon state={o.verdict as never} />
                  </span>
                ) : (
                  <Mark v={v} />
                )
              }
              sub={[head, role === "reviewer" && o.round ? t("changes.round", { n: o.round }) : "", o.text].filter(Boolean).join(" · ")}
              title={<span className="truncate">{o.task}</span>}
            />
          </a>
        );
      })}
    </Box>
  );
}

function Briefs({ pulls }: { pulls?: PullLine[] }) {
  if (!pulls?.length) return <p className="text-muted-foreground text-sm">{t("agents.noLatest")}</p>;
  return (
    <Box>
      {pulls.map((p) => {
        const v = verdict("briefs", p.brief_status || "");
        return (
          <a className={rowLink} key={p.pull} {...link("/pulls/" + p.pull.replace("#", "/"))}>
            <Row
              end={<span className="text-muted-foreground text-xs">#{p.pull.split("#")[1]}</span>}
              icon={<Mark v={v} />}
              sub={p.brief?.summary || v.label}
              title={<span className="truncate">{p.title}</span>}
            />
          </a>
        );
      })}
    </Box>
  );
}
