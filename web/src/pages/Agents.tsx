import {
  Bot,
  BookOpenCheck,
  Check,
  CircleAlert,
  CircleCheck,
  CircleDashed,
  CircleX,
  FileText,
  ListChecks,
  Monitor,
  MousePointerClick,
  Server,
  ShieldCheck,
  Sparkles,
  X,
  type LucideIcon,
} from "lucide-react";
import { useEffect } from "react";
import { useData, type AgentName, type AgentWeek, type Machine, type Metrics, type Plan, type PullLine, type Settings, type Status } from "../api";
import { Chip, type Tone } from "../components/Chip";
import { planRead } from "../components/Plan";
import { Skeleton } from "../components/Skeleton";
import { StatusIcon } from "../components/Status";
import { Tile } from "../components/Tile";
import { Topbar } from "../components/Topbar";
import { ago, at, usd } from "../format";
import { locale, t, tn, type Key } from "../i18n";
import { scoped, useProject } from "../project";
import { link, navigate, query, usePath } from "../router";

type Role = AgentName | "briefs";

// What each agent is: its icon, its color and what it may touch. The agent of the task and its trial work in the
// task's worktree; the rest only read, and what they say kamar keeps or not.
const roles: { id: Role; icon: LucideIcon; tone: Tone; may: Tone }[] = [
  { id: "plan", icon: ListChecks, tone: "purple", may: "gray" },
  { id: "task", icon: Bot, tone: "yellow", may: "yellow" },
  { id: "trial", icon: MousePointerClick, tone: "blue", may: "yellow" },
  { id: "reviewer", icon: ShieldCheck, tone: "green", may: "gray" },
  { id: "learn", icon: Sparkles, tone: "gray", may: "gray" },
  { id: "notes", icon: BookOpenCheck, tone: "gray", may: "purple" },
  { id: "briefs", icon: FileText, tone: "gray", may: "gray" },
];

const looks: Record<Role, number> = { plan: 3, task: 3, trial: 3, reviewer: 4, learn: 3, notes: 3, briefs: 3 };

const list = new Intl.ListFormat(locale, { type: "conjunction" });
const dayName = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric" });

function k(key: string): Key {
  return key as Key;
}

// Agents is who does each part of a task, and where: the computers and the Claude plan they run on, and each agent with
// what it did this week, what it cost and what it may touch.
export function Agents() {
  const project = useProject();
  usePath();
  const picked = query("agent") as Role;
  const role = roles.find((r) => r.id === picked);
  const { data: metrics, error } = useData<Metrics>(scoped("/metrics?weeks=1&agents=true", project));
  const { data: status } = useData<Status>(scoped("/status", project));
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: settings } = useData<Settings>("/settings");
  const week = metrics?.summaries.find((s) => !s.repo);
  const of = (id: Role) => metrics?.agents?.find((a) => a.agent === id);
  const pick = (id?: Role) => navigate("/agents" + (id ? "?agent=" + id : ""), true);

  useEffect(() => {
    if (!role) return;
    const esc = (e: KeyboardEvent) => e.key === "Escape" && !document.querySelector(".dialog, .overlay, .more-sheet") && pick();
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [role]);

  return (
    <div className={"ag" + (role ? " ag-open" : "")}>
      <div className="ag-main">
        <Topbar crumbs={[t("nav.agents")]} sub={t("agents.what")}>
          <span className="ag-week faint">{t("agents.thisWeek")}</span>
        </Topbar>
        <div className="scroll">
          <div className="ag-page">
            <h2 className="ag-h">{t("agents.now")}</h2>
            <div className="ag-now">
              {!machines && <Skeleton rows={2} />}
              {machines?.map((m) => (
                <MachineCard key={m.name} m={m} />
              ))}
              <ServerCard settings={settings} repos={status?.repos.length} />
              <PlanCard plan={status?.plan} />
            </div>

            <h2 className="ag-h">
              {t("agents.roles")} <span className="faint">{t("agents.rolesDesc")}</span>
            </h2>
            {error && <div className="error">{t("common.error", { why: error })}</div>}
            <div className="ag-table card" role="list">
              <div className="ag-row ag-head" aria-hidden="true">
                <span />
                <span>{t("agents.col.agent")}</span>
                <span>{t("agents.col.week")}</span>
                <span className="r">{t("agents.col.cost")}</span>
                <span>{t("agents.col.may")}</span>
              </div>
              {roles.map((r) => {
                const a = of(r.id);
                return (
                  <a
                    key={r.id}
                    role="listitem"
                    className={"ag-row" + (picked === r.id ? " on" : "")}
                    {...link("/agents" + (picked === r.id ? "" : "?agent=" + r.id))}
                    onClick={(e) => {
                      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
                      e.preventDefault();
                      pick(picked === r.id ? undefined : r.id);
                    }}
                  >
                    <Tile icon={r.icon} tone={r.tone} size={28} />
                    <span className="ag-name">
                      <b>{t(k("agents." + r.id))}</b>
                      <span className="faint">{t(k("agents." + r.id + ".short"))}</span>
                    </span>
                    <span className="ag-cell ag-c-week">{metrics ? weekText(r.id, a, status) : ""}</span>
                    <span className="ag-cell ag-c-cost r num" title={r.id === "briefs" ? t("agents.briefs.noCost") : undefined}>
                      {r.id === "briefs" ? "—" : metrics ? usd(a?.usd ?? 0) : ""}
                    </span>
                    <span className="ag-cell ag-c-may">
                      <Chip tone={r.may}>{t(k("agents." + r.id + ".may"))}</Chip>
                    </span>
                  </a>
                );
              })}
              {week && (
                <a className="ag-row ag-total" {...link("/metrics")} title={t("agents.totalHint")}>
                  <span />
                  <span className="ag-name">
                    <b>{t("agents.total")}</b>
                    <span className="faint">{t("agents.totalSub")}</span>
                  </span>
                  <span className="ag-cell ag-c-week">{tn("metrics.tasksN", week.tasks)}</span>
                  <span className="ag-cell ag-c-cost r num strong">{usd(week.cost_usd)}</span>
                  <span className="ag-c-may" />
                </a>
              )}
            </div>
            {!metrics && !error && <Skeleton rows={4} />}
          </div>
        </div>
      </div>
      {role && <Side role={role.id} a={of(role.id)} status={status} onClose={() => pick()} />}
    </div>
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

const dayTime = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });

// ended says when a computer ended its last task: the time when it was today, the day and the time when it was not.
function ended(when: string): string {
  const d = new Date(when);
  return d.toDateString() === new Date().toDateString() ? t("agents.machine.lastToday", { when: at(when) }) : t("agents.machine.lastOn", { when: dayTime.format(d) });
}

function MachineCard({ m }: { m: Machine }) {
  const free = Math.max(m.slots - m.running, 0);
  const state = m.updating ? "updating" : !m.online ? "off" : m.slots === 0 ? "none" : free > 0 ? "free" : "busy";
  const tone: Tone = state === "off" ? "gray" : state === "busy" || state === "updating" ? "orange" : "green";
  return (
    <div className="ag-card card">
      <div className="ag-card-head">
        <Monitor size={15} className="faint" />
        <b>{m.name}</b>
        <span className="ag-state">
          <Chip tone={tone}>{t(k("agents.machine." + state))}</Chip>
        </span>
      </div>
      {m.slots > 0 && (
        <div className="ag-slots" aria-label={tn("agents.machine.slots", m.slots, { running: m.running })}>
          {Array.from({ length: m.slots }, (_, i) => (
            <span key={i} className={"ag-slot" + (i < m.running ? " used" : "")} />
          ))}
        </div>
      )}
      <p className="ag-card-sub faint">
        {m.slots > 0 ? tn("agents.machine.slots", m.slots, { running: m.running }) : t("agents.machine.noTasks")}
        {m.waiting > 0 && " · " + tn("where.waiting", m.waiting)}
        {!m.online && m.seen && " · " + t("agents.machine.seen", { when: ago(m.seen) })}
        {". "}
        {m.last ? (
          <>
            {ended(m.last.ended)}{" "}
            <a className="ag-link" {...link("/tasks/" + m.last.id)}>
              {m.last.task}
            </a>
          </>
        ) : (
          t("agents.machine.noLast")
        )}
      </p>
    </div>
  );
}

function ServerCard({ settings, repos }: { settings?: Settings; repos?: number }) {
  const u = settings?.update;
  const state = !u ? "" : u.problem ? "problem" : u.waiting || u.trying ? "updating" : "upToDate";
  const tone: Tone = state === "problem" ? "red" : state === "updating" ? "orange" : "green";
  return (
    <div className="ag-card card">
      <div className="ag-card-head">
        <Server size={15} className="faint" />
        <b>{t("agents.server")}</b>
        {state && (
          <span className="ag-state">
            <Chip tone={tone}>{t(k("agents.server." + state))}</Chip>
          </span>
        )}
      </div>
      <div className="ag-big">
        <span className="num">{repos ?? "–"}</span> <span className="faint">{tn("agents.server.repos", repos ?? 0)}</span>
      </div>
      <p className="ag-card-sub faint">
        {u ? (u.on ? t("agents.server.on", { version: u.version, repo: u.repo, branch: u.branch }) : t("agents.server.off", { version: u.version })) : ""}
        {u?.problem && " " + u.problem}
      </p>
    </div>
  );
}

function PlanCard({ plan }: { plan?: Plan }) {
  const stop = plan?.week_pause_percent || 0;
  const stop5 = plan?.five_hour_pause_percent || 0;
  const near = (used: number, at: number) => at > 0 && used >= at - 10;
  const state = !plan
    ? ""
    : (stop && plan.week_used_percent >= stop) || (stop5 && plan.five_hour_used_percent >= stop5)
      ? "stopped"
      : near(plan.week_used_percent, stop) || near(plan.five_hour_used_percent, stop5)
        ? "near"
        : "room";
  const tone: Tone = state === "stopped" ? "red" : state === "near" ? "orange" : "green";
  return (
    <div className="ag-card card">
      <div className="ag-card-head">
        <b>{t("agents.claude.title")}</b>
        {state && (
          <span className="ag-state">
            <Chip tone={tone}>{t(k("agents.claude." + state))}</Chip>
          </span>
        )}
      </div>
      {plan ? (
        <>
          <Bar label={t("plan.week")} used={plan.week_used_percent} stop={stop} startedOver={plan.week_started_over} />
          <Bar label={t("plan.fiveHour")} used={plan.five_hour_used_percent} stop={stop5} startedOver={plan.five_hour_started_over} />
          {plan.five_hour_started_over && <p className="ag-card-sub faint">{t("plan.startedOverTitle", { label: t("plan.fiveHour") })}</p>}
          {plan.week_started_over && <p className="ag-card-sub faint">{t("plan.startedOverTitle", { label: t("plan.week") })}</p>}
          {plan.stale && <p className="ag-card-sub faint">{t("plan.stale", { when: ago(plan.as_of) })}</p>}
          <p className="ag-card-sub faint">
            {stop > 0 ? t("agents.claude.stops", { n: stop }) : t("agents.claude.never")}
            {plan.week_resets && " " + t("agents.claude.resets", { when: dayName.format(new Date(plan.week_resets)) })}
          </p>
          {plan.held_until && (
            <p className="ag-card-sub faint">
              {t("plan.held", { when: at(plan.held_until) })} · {planRead(plan)}
            </p>
          )}
        </>
      ) : (
        <p className="ag-card-sub faint">{t("agents.claude.unknown")}</p>
      )}
    </div>
  );
}

// Bar is a window of the plan, filled as far as it is used; one that started over since kamar read it shows a dash, and
// the card says why.
function Bar({ label, used, stop, startedOver }: { label: string; used: number; stop: number; startedOver?: boolean }) {
  const tone = stop && used >= stop ? "red" : stop && used >= stop - 10 ? "orange" : "";
  return (
    <div className="ag-bar">
      <span className="faint">{label}</span>
      <span className={"ag-track " + tone}>
        <span className="ag-fill" style={{ width: Math.min(100, used) + "%" }} />
        {stop > 0 && <span className="ag-stop" style={{ left: stop + "%" }} title={t("agents.claude.stops", { n: stop })} />}
      </span>
      <b className="num" title={startedOver ? t("plan.startedOver") : undefined}>
        {startedOver ? "—" : used + " %"}
      </b>
    </div>
  );
}

// figures are the three numbers the side panel shows of an agent's week, and a line that explains them.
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

function Side({ role, a, status, onClose }: { role: Role; a?: AgentWeek; status?: Status; onClose: () => void }) {
  const r = roles.find((x) => x.id === role)!;
  const said = explain(role, a);
  return (
    <aside className="ag-side" aria-label={t(k("agents." + role))}>
      <div className="ag-side-head">
        <Tile icon={r.icon} tone={r.tone} size={24} />
        <b>{t(k("agents." + role))}</b>
        <Chip tone={r.may}>{t(k("agents." + role + ".may"))}</Chip>
        <button className="icon-btn" onClick={onClose} title={t("agents.close")} aria-label={t("agents.close")}>
          <X size={16} />
        </button>
      </div>
      <div className="ag-side-body">
        <p className="ag-does">{t(k("agents." + role + ".does"))}</p>

        <h3 className="ag-side-h">{t("agents.looks")}</h3>
        <ul className="ag-looks">
          {Array.from({ length: looks[role] }, (_, i) => (
            <li key={i}>
              <Check size={14} />
              {t(k(`agents.${role}.look${i + 1}`))}
            </li>
          ))}
        </ul>

        <h3 className="ag-side-h">{t("agents.mayTouch")}</h3>
        <p className="ag-side-p faint">{t(k("agents." + role + ".mayLong"))}</p>

        <h3 className="ag-side-h">{t("agents.thisWeekShort")}</h3>
        <div className="ag-figs">
          {figures(role, a, status).map((f) => (
            <div key={f.label}>
              <b className="num">{f.n}</b>
              <span className="faint">{f.label}</span>
            </div>
          ))}
        </div>
        {said && <p className="ag-side-p faint">{said}</p>}

        <h3 className="ag-side-h">{t(role === "reviewer" ? "agents.verdicts" : "agents.latest")}</h3>
        {role === "briefs" ? <Briefs pulls={status?.pending_merge.newest} /> : <Latest role={role} a={a} />}
      </div>
    </aside>
  );
}

function Latest({ role, a }: { role: Role; a?: AgentWeek }) {
  if (!a?.latest.length) return <p className="ag-side-p faint">{t("agents.noLatest")}</p>;
  return (
    <div className="ag-results">
      {a.latest.map((o, i) => {
        const v = verdict(role, o.verdict);
        const head = role === "task" ? tn("metrics.roundsN", o.n || 0) : v.label;
        const sub = [head, role === "reviewer" && o.round ? t("changes.round", { n: o.round }) : "", o.text].filter(Boolean).join(" · ");
        return (
          <a key={o.id + i} className="ag-result" {...link("/tasks/" + o.id)}>
            {role === "task" ? <StatusIcon state={o.verdict as never} /> : v.icon && <v.icon size={15} className={"ag-v " + v.tone} />}
            <span className="ag-result-text">
              <span className="ag-result-title">{o.task}</span>
              {sub && <span className="faint">{sub}</span>}
            </span>
            <span className="faint num">{at(o.at)}</span>
          </a>
        );
      })}
    </div>
  );
}

function Briefs({ pulls }: { pulls?: PullLine[] }) {
  if (!pulls?.length) return <p className="ag-side-p faint">{t("agents.noLatest")}</p>;
  return (
    <div className="ag-results">
      {pulls.map((p) => {
        const fresh = p.brief_status === "fresh";
        const Icon = fresh ? CircleCheck : p.brief_status === "failed" ? CircleX : CircleDashed;
        return (
          <a key={p.pull} className="ag-result" {...link("/pulls/" + p.pull.replace("#", "/"))}>
            <Icon size={15} className={"ag-v " + (fresh ? "green" : p.brief_status === "failed" ? "red" : "gray")} />
            <span className="ag-result-text">
              <span className="ag-result-title">{p.title}</span>
              <span className="faint">{p.brief?.summary || t(k("agents.v.briefs." + p.brief_status))}</span>
            </span>
            <span className="faint num">#{p.pull.split("#")[1]}</span>
          </a>
        );
      })}
    </div>
  );
}
