import { CalendarClock, ChevronDown, ChevronsRight, GitPullRequest, List, ListFilter, Play, Plus, Search, Square, SquareKanban, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import {
  api,
  changed,
  useData,
  usePaged,
  type AutostartLook,
  type Machine,
  type Metrics,
  type Outlook,
  type Guard,
  type Schedule,
  type Status,
  type TaskLine,
  type TaskState,
} from "../api";
import { Select } from "../components/Select";
import { More } from "../components/More";
import { IssueCard, IssueDialog, IssueRow, sourceName, type IssueLine, type IssuesData } from "../components/Issue";
import { SelectionBar, useSelection } from "../components/Selection";
import { later, toast } from "../components/Toast";
import { scoped, useProject } from "../project";
import { Empty } from "../components/Empty";
import { Keys } from "../components/Keys";
import { Skeleton } from "../components/Skeleton";
import { StatusIcon } from "../components/Status";
import { Chip } from "../components/Chip";
import { TaskItems, TaskRow } from "../components/TaskRow";
import { stopTasks } from "../components/StopTask";
import { Topbar } from "../components/Topbar";
import { at, pct, short, shortRepo, stopText, whyText } from "../format";
import { t, tn } from "../i18n";
import { link, navigate, query, usePath } from "../router";
import { contextMenu } from "../components/ContextMenu";
import { FactoryBar } from "../components/FactoryBar";
import { StartChips } from "../components/StartPanel";
import { NewMenu, Schedules } from "../components/Schedules";

// The groups go the way work does: waiting in the backlog, queued, running, needing the user, its pull request in
// review, done once merged, and what stopped short, last. The list shows each; the board puts the queued with the
// running and folds what stopped short on the right.
const groups: { key: string; icon: TaskState | "review"; title: () => string; has: (x: TaskLine) => boolean }[] = [
  { key: "backlog", icon: "backlog", title: () => t("tasks.col.backlog"), has: (x) => x.state === "backlog" },
  { key: "queued", icon: "queued", title: () => t("tasks.col.queued"), has: (x) => x.state === "queued" },
  { key: "running", icon: "running", title: () => t("tasks.col.running"), has: (x) => x.state === "running" || x.state === "stopping" },
  { key: "needs", icon: "needs_human", title: () => t("tasks.col.needs"), has: (x) => x.state === "needs_human" || x.state === "waiting" },
  { key: "review", icon: "review", title: () => t("tasks.col.review"), has: inReview },
  { key: "done", icon: "done", title: () => t("tasks.col.done"), has: (x) => x.state === "done" && !inReview(x) && x.pr_state !== "closed" },
  { key: "stopped", icon: "cancelled", title: () => t("tasks.col.stopped"), has: stopped },
];

const columns = ["backlog", "running", "needs", "review", "done"];
const columnOf = (key: string) => (key === "queued" ? "running" : key);

function stopped(x: TaskLine): boolean {
  return ["not_done", "failed", "cancelled"].includes(x.state) || (x.state === "done" && x.pr_state === "closed");
}

// inReview says whether a done task's pull request waits for a merge: open, a draft, or one kamar does not follow.
function inReview(x: TaskLine): boolean {
  return x.state === "done" && !!x.pr && x.pr_state !== "merged" && x.pr_state !== "closed";
}

function GroupIcon({ icon }: { icon: TaskState | "review" }) {
  return icon === "review" ? <GitPullRequest size={14} color="var(--green)" fill="color-mix(in oklch, var(--green) 18%, transparent)" /> : <StatusIcon state={icon} />;
}

type Tab = "all" | "mine" | "linear" | "stopped";
const tabs: { key: Tab; label: () => string }[] = [
  { key: "all", label: () => t("tasks.tab.all") },
  { key: "mine", label: () => t("tasks.tab.mine") },
  { key: "linear", label: () => t("tasks.tab.linear") },
  { key: "stopped", label: () => t("tasks.tab.stopped") },
];

const linearRef = (ref?: string) => !!ref && !ref.includes("#");

function inTab(tab: Tab, x: TaskLine): boolean {
  if (tab === "mine") return !x.issue;
  if (tab === "linear") return linearRef(x.issue);
  if (tab === "stopped") return stopped(x);
  return true;
}

function issueInTab(tab: Tab, i: IssueLine): boolean {
  return tab === "all" || (tab === "linear" && i.kind === "linear");
}

const phases = ["setup", "work", "gates", "try", "review"] as const;

// Phase is where a running task's round is: a bar of its five parts, and the one it is in with its round.
function Phase({ task }: { task: TaskLine }) {
  const now = Math.max(0, phases.indexOf((task.phase || "setup") as (typeof phases)[number]));
  return (
    <div className="wb-phase">
      <div className="wb-bar" aria-hidden="true">
        {phases.map((p, i) => (
          <span key={p} className={i < now ? "past" : i === now ? "now" : ""} />
        ))}
      </div>
      <div className="wb-phase-text">
        {task.plan_until ? t("tasks.planWait", { at: at(task.plan_until) }) : t(("tasks.phase." + phases[now]) as any)}
        {task.round ? " · " + t("tasks.round", { n: task.round }) : ""}
      </div>
    </div>
  );
}

const prNumber = (url?: string) => /\/pull\/(\d+)/.exec(url || "")?.[1];

// Labels are a card's chips: why it stopped or waits, its pull request and how it came out.
function Labels({ task, outlook }: { task: TaskLine; outlook?: Outlook }) {
  const chips: React.ReactNode[] = [];
  if (task.state === "backlog") chips.push(<StartChips key="start" task={task} outlook={outlook} />);
  const pr = prNumber(task.pr);
  const why = (tone: "red" | "orange" | "gray", text: string) =>
    text &&
    chips.push(
      <Chip key="why" tone={tone} title={text}>
        <span className="wb-clip">{text}</span>
      </Chip>,
    );
  switch (task.state) {
    case "queued":
      chips.push(<Chip key="q">{t("state.queued")}</Chip>);
      break;
    case "stopping":
      chips.push(
        <Chip key="q" tone="orange">
          {t("state.stopping")}
        </Chip>,
      );
      break;
    case "waiting":
      chips.push(
        <Chip key="q" tone="accent">
          {task.secret ? t("tasks.chip.secret") : t("tasks.chip.asks")}
        </Chip>,
      );
      break;
    case "needs_human":
      why("red", stopText(task) || whyText(task.why) || t("state.needs_human"));
      break;
    case "failed":
    case "not_done":
    case "cancelled":
      why(task.state === "failed" ? "red" : task.state === "not_done" ? "orange" : "gray", stopText(task) || whyText(task.why) || t(("state." + task.state) as any));
      break;
  }
  if (task.state === "done") {
    if (task.pr_state === "closed")
      chips.push(
        <Chip key="pr" tone="red">
          {t("tasks.chip.closed", { n: pr || "" })}
        </Chip>,
      );
    else if (task.pr_state === "merged")
      chips.push(
        <Chip key="pr" tone="purple">
          #{pr}
        </Chip>,
      );
    else if (pr)
      chips.push(
        <Chip key="pr" tone={task.pr_state === "draft" ? "gray" : "green"}>
          {task.pr_state === "draft" ? t("tasks.chip.draft", { n: pr }) : "#" + pr}
        </Chip>,
      );
    else if (task.publishing)
      chips.push(
        <Chip key="pr" tone="yellow">
          {t("tasks.chip.publishing")}
        </Chip>,
      );
    else chips.push(<Chip key="pr">{t("tasks.chip.noPR")}</Chip>);
    if (inReview(task)) {
      if (task.gates_passed === false)
        chips.push(
          <Chip key="g" tone="red">
            {t("tasks.chip.gatesFailed")}
          </Chip>,
        );
      if (task.review)
        chips.push(
          <Chip key="r" tone={task.review.approved ? "green" : "orange"}>
            {task.review.approved ? t("tasks.chip.approved") : t("tasks.chip.findings")}
          </Chip>,
        );
    } else if (task.pr_state !== "closed" && task.round) {
      chips.push(
        task.round === 1 ? (
          <Chip key="n" tone="green">
            {t("tasks.chip.firstRound")}
          </Chip>
        ) : (
          <Chip key="n">{tn("tasks.chip.rounds", task.round)}</Chip>
        ),
      );
    }
  }
  if (chips.length === 0) return null;
  return <div className="wb-chips">{chips}</div>;
}

const marks = ["var(--text)", "var(--purple)", "var(--blue)", "var(--green)", "var(--orange)"];

// RepoMark tells a card's project at a glance: its first letter on a square of a color of its own.
function RepoMark({ repo }: { repo: string }) {
  const name = shortRepo(repo).split("/").pop() || repo;
  let h = 0;
  for (const c of repo) h = (h * 31 + c.charCodeAt(0)) | 0;
  return (
    <span className="wb-mark" style={{ background: marks[Math.abs(h) % marks.length] }} title={repo}>
      {name.charAt(0).toLowerCase()}
    </span>
  );
}

// moveBefore puts a task of the backlog just before another, as the user drops it there.
function moveBefore(id: string, before?: string) {
  if (id === before) return;
  api(`/tasks/${id}/start-mode`, before ? { before } : { move: "bottom" })
    .then(() => changed())
    .catch((e) => toast((e as Error).message, { kind: "error" }));
}

function Card({ task, outlook, drag }: { task: TaskLine; outlook?: Outlook; drag?: boolean }) {
  const github = task.issue?.includes("#");
  const [over, setOver] = useState(false);
  const dnd = drag
    ? {
        draggable: true,
        onDragStart: (e: React.DragEvent) => {
          e.dataTransfer.setData("text/kamar-task", task.id);
          e.dataTransfer.effectAllowed = "move";
        },
        onDragOver: (e: React.DragEvent) => {
          if (!e.dataTransfer.types.includes("text/kamar-task")) return;
          e.preventDefault();
          setOver(true);
        },
        onDragLeave: () => setOver(false),
        onDrop: (e: React.DragEvent) => {
          e.preventDefault();
          e.stopPropagation();
          setOver(false);
          const id = e.dataTransfer.getData("text/kamar-task");
          if (id) moveBefore(id, task.id);
        },
      }
    : {};
  return (
    <a className={"wb-card" + (over ? " wb-drop" : "")} {...link("/tasks/" + task.id)} {...contextMenu((close) => <TaskItems task={task} close={close} />)} {...dnd}>
      <div className="wb-top">
        <RepoMark repo={task.repo} />
        <span className="wb-id">{task.id}</span>
        {task.issue && (
          <span className="wb-ref">
            {!github && <span className="wb-linear" />}
            {github ? "#" + task.issue.split("#")[1] : task.issue}
          </span>
        )}
        <span className="wb-age">{short(task.ended || task.started || task.created)}</span>
      </div>
      <div className="wb-title">{task.task}</div>
      {task.state === "running" && <Phase task={task} />}
      <Labels task={task} outlook={outlook} />
    </a>
  );
}

// columnHint is what a board's column says on its right: how full the computer that runs the tasks is, who decides,
// what waits, or that it counts this week.
function columnHint(key: string, machines?: Machine[]): string {
  switch (key) {
    case "running": {
      const busy = (machines || []).filter((m) => m.running > 0);
      if (busy.length !== 1) return "";
      return busy[0].updating
        ? t("tasks.hint.machineUpdating", { name: busy[0].name, n: busy[0].running })
        : t("tasks.hint.machine", { name: busy[0].name, n: busy[0].running, of: busy[0].slots });
    }
    case "needs":
      return t("tasks.hint.needs");
    case "review":
      return t("tasks.hint.review");
    case "done":
      return t("tasks.hint.week");
  }
  return "";
}

// thisWeek says whether a task ended since Monday.
function thisWeek(x: TaskLine): boolean {
  const monday = new Date();
  monday.setHours(0, 0, 0, 0);
  monday.setDate(monday.getDate() - ((monday.getDay() + 6) % 7));
  return !!x.ended && new Date(x.ended) >= monday;
}

const shownAtFirst = 8;

const afterTask = (x: TaskLine) => x.id;

function saved(): "list" | "board" {
  try {
    return localStorage.getItem("kamar.tasks.view") === "board" ? "board" : "list";
  } catch {
    return "list";
  }
}

export function Tasks({ onNewTask }: { onNewTask: () => void }) {
  const project = useProject();
  usePath();
  // The tab of the scheduled tasks, and the one its panel edits, go in the address.
  const scheduling = query("tab") === "schedules";
  const editing = query("schedule") || undefined;
  const guarding = query("guard") || undefined;
  const { data: schedules } = useData<Schedule[]>("/schedules");
  const { data: guards } = useData<Guard[]>("/guards");
  const edit = (id?: string) => navigate("/tasks?tab=schedules" + (id ? "&schedule=" + encodeURIComponent(id) : ""), true);
  const guard = (id?: string) => navigate("/tasks?tab=schedules" + (id ? "&guard=" + encodeURIComponent(id) : ""), true);
  const [q, setQ] = useState("");
  const [words, setWords] = useState("");
  const [repo, setRepo] = useState("");
  const [filtering, setFiltering] = useState(false);
  const [tab, setTab] = useState<Tab>("all");
  const [unfolded, setUnfolded] = useState(false);
  const [expanded, setExpanded] = useState<string[]>([]);
  useEffect(() => {
    const timer = window.setTimeout(() => setWords(q.trim()), 250);
    return () => window.clearTimeout(timer);
  }, [q]);
  const filters = new URLSearchParams({ q: words, repo }).toString();
  const paged = usePaged<TaskLine>(scoped("/tasks?" + filters, project), afterTask, 60);
  const { data: backlog } = useData<TaskLine[]>(scoped("/tasks?state=backlog&limit=200&" + filters, project));
  const tasks = paged.items && [...(backlog || []).filter((b) => !paged.items!.some((x) => x.id === b.id)), ...paged.items];
  const error = paged.error;
  const { data: status } = useData<Status>(scoped("/status", project));
  const { data: issueData } = useData<IssuesData>(scoped("/issues", project));
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: metrics } = useData<Metrics>(scoped("/metrics?weeks=1", project));
  const { data: look, reload: relook } = useData<AutostartLook>("/autostart");
  const outlooks = new Map((look?.tasks || []).map((o) => [o.task, o]));
  const order = new Map((look?.tasks || []).map((o, i) => [o.task, i]));
  const week = metrics?.summaries.find((s) => !s.repo && s.week === metrics.weeks[0]);
  const [open, setOpen] = useState<IssueLine>();
  const [view, setView] = useState(saved);
  const repos = Array.from(new Set([...(status?.repos.map((r) => r.repo) || []), ...(tasks?.map((x) => x.repo) || [])]));
  const all = tasks || [];
  // The issues without a task wait in the backlog, after its tasks; one with a task shows as that task.
  const allIssues = (issueData?.issues || []).filter(
    (i) =>
      !i.task &&
      (!repo || i.repo === repo) &&
      (!words ||
        words
          .toLowerCase()
          .split(/\s+/)
          .every((w) => (i.title + " " + i.ref).toLowerCase().includes(w))),
  );
  const count = (k: Tab) => all.filter((x) => inTab(k, x)).length + allIssues.filter((i) => issueInTab(k, i)).length;
  const shown = all.filter((x) => inTab(tab, x));
  const issues = allIssues.filter((i) => issueInTab(tab, i));
  const problems = issueData ? (["linear", "github"] as const).filter((k) => issueData[k].state === "error") : [];
  // The backlog goes in its order, the one that starts first on top; the rest, newest first.
  const inOrder = (g: (typeof groups)[number]) =>
    g.key === "backlog" ? shown.filter(g.has).sort((a, b) => (order.get(a.id) ?? a.position ?? 0) - (order.get(b.id) ?? b.position ?? 0)) : shown.filter(g.has);
  const listed = groups.flatMap(inOrder);
  const sel = useSelection(view === "list" ? listed.map((x) => x.id) : []);
  const picked = listed.filter((x) => sel.has(x.id));
  const stoppable = picked.filter((x) => x.state === "backlog" || x.state === "queued" || x.state === "running");
  const startable = picked.filter((x) => x.state === "backlog");
  const removable = picked.filter((x) => !["queued", "running", "waiting", "stopping"].includes(x.state));
  const filtered = !!(q || repo);
  function choose(v: "list" | "board") {
    setView(v);
    try {
      localStorage.setItem("kamar.tasks.view", v);
    } catch {
      /* remembered only where storage works */
    }
  }
  const inColumn = (key: string) => groups.filter((g) => columnOf(g.key) === key).flatMap(inOrder);
  const more = (key: string) => <More more={paged.more} loading={paged.loading} onMore={paged.loadMore} key={key + "-more"} />;

  function column(key: string) {
    // Done counts and shows first what ended this week; the ones before wait behind its "n more".
    const week = key === "done" ? inColumn(key).filter(thisWeek) : [];
    const items = key === "done" ? [...week, ...inColumn(key).filter((x) => !thisWeek(x))] : inColumn(key);
    const waiting = key === "backlog" ? issues : [];
    const total = items.length + waiting.length;
    const whole = expanded.includes(key) || key === "stopped";
    const cut = whole ? Infinity : key === "done" ? Math.min(shownAtFirst, week.length) : shownAtFirst;
    const g = groups.find((x) => x.key === key)!;
    return (
      <section className="wb-col" key={key} aria-label={g.title()}>
        <header className="wb-col-head">
          <GroupIcon icon={g.icon} />
          <span className="wb-col-title">{key === "done" ? t("tasks.col.doneShort") : g.title()}</span>
          <span className="wb-n">{key === "done" ? week.length : total}</span>
          <span className="wb-hint">{key === "backlog" ? t("tasks.hint.order") : columnHint(key, machines)}</span>
          {key === "stopped" && tab !== "stopped" && (
            <button className="icon-btn" onClick={() => setUnfolded(false)} aria-label={t("tasks.fold")}>
              <ChevronsRight size={14} />
            </button>
          )}
        </header>
        <div
          className="wb-col-body"
          {...(key === "backlog"
            ? {
                onDragOver: (e: React.DragEvent) => e.dataTransfer.types.includes("text/kamar-task") && e.preventDefault(),
                onDrop: (e: React.DragEvent) => {
                  e.preventDefault();
                  const id = e.dataTransfer.getData("text/kamar-task");
                  if (id) moveBefore(id);
                },
              }
            : {})}
        >
          {items.slice(0, cut).map((x) => (
            <Card key={x.id} task={x} outlook={outlooks.get(x.id)} drag={key === "backlog" && x.state === "backlog"} />
          ))}
          {waiting.slice(0, Math.max(0, cut - items.length)).map((i) => (
            <IssueCard key={i.ref} issue={i} onOpen={() => setOpen(i)} />
          ))}
          {total > cut && (
            <button className="wb-more" onClick={() => setExpanded([...expanded, key])}>
              <ChevronDown size={13} /> {tn("tasks.moreN", total - cut)}
            </button>
          )}
          {(whole || total <= cut) && (key === "done" || key === "stopped") && more(key)}
        </div>
      </section>
    );
  }

  const stoppedN = shown.filter(stopped).length;

  const tabBar = (
    <div className="wb-tabs" role="tablist">
      {tabs.map((x) => (
        <button
          key={x.key}
          role="tab"
          aria-selected={!scheduling && tab === x.key}
          className={!scheduling && tab === x.key ? "on" : ""}
          onClick={() => {
            setTab(x.key);
            if (scheduling) navigate("/tasks", true);
          }}
        >
          {x.key === "linear" && <span className="wb-linear" />}
          {x.label()}
          <span className="wb-n">{tasks ? count(x.key) + (paged.more ? "+" : "") : ""}</span>
        </button>
      ))}
      <button role="tab" aria-selected={scheduling} className={scheduling ? "on" : ""} onClick={() => edit()}>
        <CalendarClock size={13} />
        {t("tasks.tab.schedules")}
        <span className="wb-n">{schedules && guards ? schedules.length + guards.length : ""}</span>
      </button>
    </div>
  );

  if (scheduling)
    return (
      <>
        <Topbar crumbs={[t("nav.tasks")]} after={tabBar}>
          <NewMenu onSchedule={() => edit("new")} onGuard={() => guard("new")} icon={<Plus size={14} className="mobile-only" />} />
        </Topbar>
        <FactoryBar look={look} plan={status?.plan} onChange={relook} />
        <Schedules editing={editing} onEdit={edit} guarding={guarding} onGuard={guard} />
      </>
    );

  return (
    <>
      <Topbar crumbs={[t("nav.tasks")]} after={tabBar}>
        <div className="seg inline">
          <button className={view === "list" ? "on" : ""} onClick={() => choose("list")} aria-label={t("tasks.list")} title={t("tasks.list")}>
            <List size={14} />
          </button>
          <button className={view === "board" ? "on" : ""} onClick={() => choose("board")} aria-label={t("tasks.board")} title={t("tasks.board")}>
            <SquareKanban size={14} />
          </button>
        </div>
        <button className="btn primary" onClick={onNewTask} aria-label={t("task.new")}>
          <Plus size={14} className="mobile-only" /> <span className="desktop-only">{t("task.new")}</span>{" "}
          <span className="desktop-only">
            <Keys k={["C"]} />
          </span>
        </button>
      </Topbar>
      <FactoryBar look={look} plan={status?.plan} onChange={relook} />
      <div className="wb-tools">
        <button className={"btn quiet wb-filter" + (filtering || filtered ? " on" : "")} onClick={() => setFiltering(!filtering)} aria-expanded={filtering || filtered}>
          <ListFilter size={13} /> {t("tasks.filter")}
          {filtered && <span className="wb-n">{(q ? 1 : 0) + (repo ? 1 : 0)}</span>}
        </button>
        {(filtering || filtered) && (
          <>
            <label className="list-search">
              <Search size={13} className="faint" />
              <input type="search" autoFocus placeholder={t("tasks.search")} value={q} onChange={(e) => setQ(e.target.value)} />
            </label>
            {repos.length > 1 && (
              <Select value={repo} onChange={setRepo} label={t("prop.repo")} options={[{ value: "", label: t("tasks.allRepos") }, ...repos.map((r) => ({ value: r, label: r }))]} />
            )}
          </>
        )}
        {week && week.ended > 0 && (
          <div className="wb-week">
            <span className="wb-week-label">{t("metrics.thisWeek")}</span>
            <span className="wb-stat">
              <span className="ui-dot" style={{ background: "var(--green)" }} />
              <b>{pct(week.autonomous_rate)}</b> {t("tasks.week.alone")}
            </span>
            <span className="wb-stat">
              <span className="ui-dot" style={{ background: "var(--yellow)" }} />
              <b>{pct(week.first_pass_rate)}</b> {t("tasks.week.firstRound")}
            </span>
            <a className="link wb-trust" {...link("/metrics")}>
              {t("tasks.week.trust")}
            </a>
          </div>
        )}
      </div>
      {error && (
        <div className="error" style={{ margin: 14 }}>
          {t("common.error", { why: error })}
        </div>
      )}
      {!tasks && !error && <Skeleton />}
      {problems.map((k) => (
        <div key={k} className="error" style={{ margin: "10px 14px 0" }}>
          {t("issues.failed", { source: sourceName(k), why: issueData?.[k].problem || "" })}
        </div>
      ))}
      {tasks && all.length === 0 && allIssues.length === 0 && (
        <Empty kind="tasks" title={t("tasks.none")} desc={t("tasks.noneHint")}>
          <button className="btn primary" onClick={onNewTask}>
            <Plus size={14} /> {t("task.new")} <Keys k={["C"]} />
          </button>
        </Empty>
      )}
      {tasks &&
        (all.length > 0 || allIssues.length > 0) &&
        (view === "board" ? (
          <div className="wb-board">
            {tab === "stopped" ? column("stopped") : columns.map(column)}
            {tab !== "stopped" &&
              (unfolded ? (
                column("stopped")
              ) : (
                <button className="wb-folded" onClick={() => setUnfolded(true)} aria-label={t("tasks.col.stopped")}>
                  <StatusIcon state="not_done" />
                  <span>
                    {t("tasks.tab.stopped")} <span className="wb-n">{stoppedN}</span>
                  </span>
                </button>
              ))}
          </div>
        ) : (
          <div className="scroll">
            <div className="list">
              {shown.length === 0 && issues.length === 0 && <div className="wb-none">{t("tasks.empty")}</div>}
              {groups.map((g) => {
                const in_ = inOrder(g);
                const waiting = g.key === "backlog" ? issues : [];
                if (in_.length === 0 && waiting.length === 0) return null;
                return (
                  <div key={g.key}>
                    <div className="group">
                      <GroupIcon icon={g.icon} />
                      {g.title()} <span className="n">{in_.length + waiting.length}</span>
                    </div>
                    {in_.map((x) => (
                      <TaskRow key={x.id} task={x} live={g.key === "running"} sel={sel} outlook={outlooks.get(x.id)} />
                    ))}
                    {waiting.map((i) => (
                      <IssueRow key={i.ref} issue={i} onOpen={() => setOpen(i)} />
                    ))}
                  </div>
                );
              })}
              <More more={paged.more} loading={paged.loading} onMore={paged.loadMore} />
            </div>
          </div>
        ))}
      {open && issueData && <IssueDialog issue={open} repos={issueData.repos} onClose={() => setOpen(undefined)} />}
      <SelectionBar sel={sel}>
        {startable.length > 0 && (
          <button
            className="btn"
            onClick={() => {
              const ids = startable.map((x) => x.id);
              sel.clear();
              Promise.all(ids.map((id) => api(`/tasks/${id}/start`, {})))
                .then(() => toast(tn("select.started", ids.length)))
                .catch((e) => toast((e as Error).message, { kind: "error" }));
            }}
          >
            <Play size={11} /> {tn("select.start", startable.length)}
          </button>
        )}
        {removable.length > 0 && (
          <button
            className="btn quiet danger"
            onClick={() => {
              const ids = removable.map((x) => x.id);
              sel.clear();
              later(tn("select.deleting", ids.length), () => Promise.all(ids.map((id) => api(`/tasks/${id}/delete`, {}))));
            }}
          >
            <Trash2 size={11} /> {tn("select.delete", removable.length)}
          </button>
        )}
        {stoppable.length > 0 && (
          <button
            className="btn quiet danger"
            onClick={() => {
              stopTasks(stoppable, () => sel.clear());
            }}
          >
            <Square size={11} /> {tn("select.stop", stoppable.length)}
          </button>
        )}
      </SelectionBar>
    </>
  );
}
