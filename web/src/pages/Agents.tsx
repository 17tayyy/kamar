import {
  Bot,
  BookOpenCheck,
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
import { useEffect } from "react";
import { useData, type AgentName, type AgentWeek, type Metrics, type PullLine, type Settings, type Status } from "../api";
import { Section } from "../components/SetField";
import { Skeleton } from "../components/Skeleton";
import { StatusIcon } from "../components/Status";
import { Topbar } from "../components/Topbar";
import { at, usd } from "../format";
import { locale, t, tn, type Key } from "../i18n";
import { anchor } from "../options";
import { scoped, useProject } from "../project";
import { link, navigate, query, usePath } from "../router";

type Role = AgentName | "briefs";

const roles: { id: Role; icon: LucideIcon }[] = [
  { id: "plan", icon: ListChecks },
  { id: "task", icon: Bot },
  { id: "trial", icon: MousePointerClick },
  { id: "reviewer", icon: ShieldCheck },
  { id: "learn", icon: Sparkles },
  { id: "notes", icon: BookOpenCheck },
  { id: "briefs", icon: FileText },
];

const looks: Record<Role, number> = { plan: 3, task: 3, trial: 3, reviewer: 4, learn: 3, notes: 3, briefs: 3 };

const list = new Intl.ListFormat(locale, { type: "conjunction" });

function k(key: string): Key {
  return key as Key;
}

// Agents is a page of the settings: who does each part of a task, what it did this week and what it cost; each agent
// opens its own page.
export function Agents() {
  const project = useProject();
  usePath();
  const picked = roles.find((r) => r.id === query("agent"));
  const { data: metrics, error } = useData<Metrics>(scoped("/metrics?weeks=1&agents=true", project));
  const { data: status } = useData<Status>(scoped("/status", project));
  const of = (id: Role) => metrics?.agents?.find((a) => a.agent === id);

  useEffect(() => {
    if (!picked) return;
    const esc = (e: KeyboardEvent) => e.key === "Escape" && !document.querySelector(".dialog, .overlay, .more-sheet") && navigate("/settings/agents", true);
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [picked]);

  if (picked) return <Agent role={picked.id} a={of(picked.id)} status={status} />;

  const week = metrics?.summaries.find((s) => !s.repo);
  return (
    <>
      <Topbar crumbs={[{ to: "/settings", label: t("nav.settings") }, t("nav.agents")]} back="/settings" />
      <div className="scroll">
        <div className="settings page">
          <Section title={t("nav.agents")} desc={t("agents.rolesDesc")}>
            {error && <div className="error">{t("common.error", { why: error })}</div>}
            <div className="boxed" role="list">
              {roles.map((r) => (
                <a key={r.id} role="listitem" className="row tall agx-row" {...link("/settings/agents?agent=" + r.id)}>
                  <r.icon size={15} className="lead faint" />
                  <span className="lines">
                    <span className="title">{t(k("agents." + r.id))}</span>
                    <span className="sub">{t(k("agents." + r.id + ".short"))}</span>
                  </span>
                  <span className="end">
                    <span className="agx-week">{metrics ? weekText(r.id, of(r.id), status) : ""}</span>
                    <span className="agx-cost num" title={r.id === "briefs" ? t("agents.briefs.noCost") : undefined}>
                      {r.id === "briefs" ? "—" : metrics ? usd(of(r.id)?.usd ?? 0) : ""}
                    </span>
                    <ChevronRight size={14} className="agx-chev" />
                  </span>
                </a>
              ))}
              {!metrics && !error && <Skeleton rows={2} />}
            </div>
            {week && (
              <a className="agx-total" {...link("/settings/performance")} title={t("agents.totalHint")}>
                <span className="agx-total-name">{t("agents.total")}</span>
                <span className="faint">{tn("metrics.tasksN", week.tasks)}</span>
                <span className="agx-cost num">{usd(week.cost_usd)}</span>
                <ChevronRight size={14} className="agx-chev" />
              </a>
            )}
          </Section>
        </div>
      </div>
    </>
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
function Agent({ role, a, status }: { role: Role; a?: AgentWeek; status?: Status }) {
  const { data: settings } = useData<Settings>("/settings");
  const name = t(k("agents." + role));
  const said = explain(role, a);
  const run = settings?.agents?.[role];
  return (
    <>
      <Topbar crumbs={[{ to: "/settings", label: t("nav.settings") }, { to: "/settings/agents", label: t("nav.agents") }, name]} back="/settings/agents" />
      <div className="scroll" key={role}>
        <div className="settings page">
          <Section title={name} desc={t(k("agents." + role + ".does"))}>
            <div className="boxed agx-figs">
              {figures(role, a, status).map((f) => (
                <div key={f.label} className="agx-fig">
                  <b className="num">{f.n}</b>
                  <span>{f.label}</span>
                </div>
              ))}
            </div>
            <p className="agx-note">{t("agents.thisWeekShort") + (said ? " · " + said : "")}</p>
          </Section>

          <Section title={t("agents.looks")}>
            <div className="boxed">
              {Array.from({ length: looks[role] }, (_, i) => (
                <div key={i} className="row tall">
                  <Check size={14} className="lead agx-check" />
                  <span className="agx-look">{t(k(`agents.${role}.look${i + 1}`))}</span>
                </div>
              ))}
            </div>
          </Section>

          <Section title={t("agents.mayTouch")} desc={t(k("agents." + role + ".mayLong"))}>
            {run && (
              <div className="boxed set-fields">
                <div className="set-field">
                  <div className="set-label">
                    <div>{t("agents.runsWith")}</div>
                    <div className="faint">{t("agents.runsWithDesc")}</div>
                  </div>
                  <div className="set-control agx-run">
                    <span className="tag mono">{run.model || "—"}</span>
                    <span className="tag">{run.effort || "—"}</span>
                    <a className="btn quiet" {...link("/settings/factory#" + anchor(`agents.${role}.model`))}>
                      {t("agents.change")}
                    </a>
                  </div>
                </div>
              </div>
            )}
          </Section>

          <Section title={t(role === "reviewer" ? "agents.verdicts" : "agents.latest")}>
            {role === "briefs" ? <Briefs pulls={status?.pending_merge.newest} /> : <Latest role={role} a={a} />}
          </Section>
        </div>
      </div>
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
        { n: c("waiting"), label: t("agents.fig.waiting") },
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

// verdict is the icon and the words of one result of an agent.
function verdict(id: Role, v: string): { icon: LucideIcon | null; tone: string; label: string } {
  const good = ["ready", "tried", "approved", "minors", "learned", "kept"];
  const wait = ["waited", "not_run", "sent_back", "waiting", "proposed"];
  const bad = ["invalid", "no_verdict"];
  const key = "agents.v." + id + "." + v;
  const label = t(k(key)) === key ? v : t(k(key));
  if (good.includes(v)) return { icon: CircleCheck, tone: "green", label };
  if (wait.includes(v)) return { icon: CircleAlert, tone: "orange", label };
  if (bad.includes(v)) return { icon: CircleX, tone: "red", label };
  return { icon: CircleDashed, tone: "gray", label };
}

function Latest({ role, a }: { role: Role; a?: AgentWeek }) {
  if (!a?.latest.length) return <p className="agx-empty">{t("agents.noLatest")}</p>;
  return (
    <div className="boxed">
      {a.latest.map((o, i) => {
        const v = verdict(role, o.verdict);
        const head = role === "task" ? tn("metrics.roundsN", o.n || 0) : v.label;
        const sub = [head, role === "reviewer" && o.round ? t("changes.round", { n: o.round }) : "", o.text].filter(Boolean).join(" · ");
        return (
          <a key={o.id + i} className="row tall" {...link("/tasks/" + o.id)}>
            <span className="lead agx-lead">{role === "task" ? <StatusIcon state={o.verdict as never} /> : v.icon && <v.icon size={15} className={"agx-v " + v.tone} />}</span>
            <span className="lines">
              <span className="title">{o.task}</span>
              {sub && <span className="sub">{sub}</span>}
            </span>
            <span className="date">{at(o.at)}</span>
          </a>
        );
      })}
    </div>
  );
}

function Briefs({ pulls }: { pulls?: PullLine[] }) {
  if (!pulls?.length) return <p className="agx-empty">{t("agents.noLatest")}</p>;
  return (
    <div className="boxed">
      {pulls.map((p) => {
        const fresh = p.brief_status === "fresh";
        const Icon = fresh ? CircleCheck : p.brief_status === "failed" ? CircleX : CircleDashed;
        return (
          <a key={p.pull} className="row tall" {...link("/pulls/" + p.pull.replace("#", "/"))}>
            <span className="lead agx-lead">
              <Icon size={15} className={"agx-v " + (fresh ? "green" : p.brief_status === "failed" ? "red" : "gray")} />
            </span>
            <span className="lines">
              <span className="title">{p.title}</span>
              <span className="sub">{p.brief?.summary || t(k("agents.v.briefs." + p.brief_status))}</span>
            </span>
            <span className="date">#{p.pull.split("#")[1]}</span>
          </a>
        );
      })}
    </div>
  );
}
