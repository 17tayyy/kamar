import { NotUpdated } from "~/components/work/NotUpdated";
import { Origin } from "~/components/work/Origin";
import { useWork } from "~/data/tasks";
import { openNewTask } from "~/components/work/NewTask";
import { ChevronDown, ChevronsRight, GitPullRequest, List, ListFilter, Play, Plus, Search, Square, SquareKanban, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { useData } from "~/data/api";
import { type AutostartLook, type Machine, type Outlook, type Status, type TaskLine, type TaskState } from "~/data/work";
import { Select } from "~/components/work/Select";
import { More } from "~/components/work/More";
import { IssueCard, IssueDialog, IssueRow, sourceName, type IssueLine, type IssuesData } from "~/components/work/Issue";
import { SelectionBar, useSelection } from "~/components/work/Selection";
import { act, begin, below, deleteTasks, onTasks, place, type Place } from "~/data/act";
import { scoped, useProject } from "~/work/project";
import { Empty } from "~/components/work/Empty";
import { Skeleton } from "~/components/work/Skeleton";
import { StatusIcon } from "~/components/work/Status";
import { Chip } from "~/components/work/Chip";
import { TaskItems, TaskRow } from "~/components/work/TaskRow";
import { stopTasks } from "~/components/work/StopTask";
import { Topbar } from "~/components/work/Topbar";
import { at, short, shortRepo, stopText, whyText } from "~/work/format";
import { t, tn } from "~/i18n";
import { link, useHash } from "~/router";
import { contextMenu } from "~/components/work/ContextMenu";
import { StartChips } from "~/components/work/StartPanel";
import { Button, buttonVariants } from "~/components/ui/button";
import { listRow, useListKeys } from "~/lib/listKeys";
import { cn } from "~/lib/utils";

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

// inReview says whether a done task's pull request waits for a merge. Of one kamar has
// not read, its card says so.
function inReview(x: TaskLine): boolean {
  return x.state === "done" && (x.pr_state === "open" || x.pr_state === "draft");
}

function GroupIcon({ icon }: { icon: TaskState | "review" }) {
  return icon === "review" ? (
    <GitPullRequest size={14} className="text-success-foreground" fill="color-mix(in oklch, var(--success-foreground) 18%, transparent)" />
  ) : (
    <StatusIcon state={icon} />
  );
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
  if (tab === "mine") return !x.issue && !x.scheduled && !x.guard;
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
    <div className="mt-2.5">
      <div className="grid [grid-template-columns:repeat(5,_1fr)] gap-1 [&_span]:h-1 [&_span]:rounded-[2px] [&_span]:bg-accent" aria-hidden="true">
        {phases.map((p, i) => (
          <span key={p} style={i <= now ? { background: "var(--warning)", opacity: i < now ? 0.55 : 1 } : undefined} />
        ))}
      </div>
      <div className="mt-[7px] text-muted-foreground text-xs">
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
        <span className="overflow-hidden text-ellipsis">{text}</span>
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
    else if (pr && !task.pr_state) chips.push(<Chip key="pr">{t("tasks.chip.unknownPR", { n: pr })}</Chip>);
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
  return <div className="flex flex-wrap gap-[5px] mt-2.5">{chips}</div>;
}

const marks = ["var(--foreground)", "var(--merged-foreground)", "var(--info-foreground)", "var(--success-foreground)", "var(--warning-foreground)"];

// RepoMark tells a card's project at a glance: its first letter on a square of a color of its own.
function RepoMark({ repo }: { repo: string }) {
  const name = shortRepo(repo).split("/").pop() || repo;
  let h = 0;
  for (const c of repo) h = (h * 31 + c.charCodeAt(0)) | 0;
  return (
    <span
      className="inline-grid [place-items:center] w-3.5 h-3.5 flex-none rounded-sm text-card text-[9.5px] font-semibold"
      style={{ background: marks[Math.abs(h) % marks.length] }}
      title={repo}
    >
      {name.charAt(0).toLowerCase()}
    </span>
  );
}

// moveBefore puts a task of the backlog just before another, as the user drops it there.
function moveBefore(id: string, before?: string) {
  if (id !== before) place(id, before ? { before } : "bottom");
}

function Card({ task, outlook, drag, down }: { task: TaskLine; outlook?: Outlook; drag?: boolean; down?: Place }) {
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
    <a
      className={cn(
        "block flex-none px-3 pt-[11px] pb-3 rounded-lg bg-card border hover:border hover:[transition-duration:0s,_90ms] active:[transform:scale(0.99)]",
        over && "border-warning ring-2 ring-warning/40",
      )}
      {...listRow}
      {...link("/tasks/" + task.id)}
      {...contextMenu((close) => <TaskItems task={task} down={down} close={close} />)}
      {...dnd}
    >
      <div className="flex items-center gap-[7px] mb-2 text-muted-foreground text-xs tabular-nums [&_svg]:w-3 [&_svg]:h-3">
        <RepoMark repo={task.repo} />
        <span className="font-mono text-xs">{task.id}</span>
        {task.issue && (
          <span className="inline-flex items-center gap-[5px] text-muted-foreground">
            {!github && <span className="w-[9px] h-[9px] flex-none rounded-[2.5px] bg-info-foreground" />}
            {github ? "#" + task.issue.split("#")[1] : task.issue}
          </span>
        )}
        <span className="ml-auto whitespace-nowrap">{short(task.ended || task.started || task.created)}</span>
      </div>
      <div className="[display:-webkit-box] [-webkit-line-clamp:3] [-webkit-box-orient:vertical] overflow-hidden font-medium leading-[1.42]">{task.task}</div>
      <Origin className="mt-1.5" task={task} />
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

function saved(): "list" | "board" {
  try {
    return localStorage.getItem("kamar.tasks.view") === "board" ? "board" : "list";
  } catch {
    return "list";
  }
}

export function TasksPage() {
  useListKeys();
  const project = useProject();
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
  const { tasks, error, ...paged } = useWork(words, repo);
  const { data: status } = useData<Status>(scoped("/status", project));
  const { data: issueData } = useData<IssuesData>(scoped("/issues", project));
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: look } = useData<AutostartLook>("/autostart");
  const outlooks = new Map((look?.tasks || []).map((o) => [o.task, o]));
  const order = new Map((look?.tasks || []).map((o, i) => [o.task, i]));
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
  const backlog = listed.filter((x) => x.state === "backlog");
  const sel = useSelection(view === "list" ? listed.map((x) => x.id) : []);
  const picked = listed.filter((x) => sel.has(x.id));
  const stoppable = picked.filter((x) => ["backlog", "queued", "running", "waiting", "needs_human"].includes(x.state));
  const startable = picked.filter((x) => x.state === "backlog");
  const removable = picked.filter((x) => !["queued", "running", "waiting", "stopping"].includes(x.state));
  const filtered = !!(q || repo);
  // The board of the new app leads to what ended, as /tasks#done.
  const asked = useHash().slice(1);
  const loaded = !!tasks;
  useEffect(() => {
    if (loaded && asked) document.querySelector(`[data-group="${CSS.escape(asked)}"]`)?.scrollIntoView?.({ block: "start", inline: "start" });
  }, [loaded, asked]);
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
      <section
        className="flex flex-col flex-1 min-w-58 max-w-85 max-h-full max-md:flex-none max-md:w-[84vw] max-md:max-w-80 max-md:min-w-0 max-md:[scroll-snap-align:start]"
        data-group={key}
        key={key}
        aria-label={g.title()}
      >
        <header className="flex items-center gap-2 h-7.5 flex-none pr-1 pl-1.5 py-0 mb-1.5 text-sm">
          <GroupIcon icon={g.icon} />
          <span className="font-medium whitespace-nowrap">{key === "done" ? t("tasks.col.doneShort") : g.title()}</span>
          <span className="text-muted-foreground text-xs tabular-nums">{key === "done" ? week.length : total}</span>
          <span className="ml-auto overflow-hidden text-muted-foreground text-xs text-ellipsis whitespace-nowrap">
            {key === "backlog" ? t("tasks.hint.order") : columnHint(key, machines)}
          </span>
          {key === "stopped" && tab !== "stopped" && (
            <Button variant="ghost-muted" size="icon-sm" onClick={() => setUnfolded(false)} aria-label={t("tasks.fold")}>
              <ChevronsRight size={14} />
            </Button>
          )}
        </header>
        <div
          className="flex flex-col gap-2 min-h-0 overflow-auto px-[1px] pt-[1px] pb-1"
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
            <Card key={x.id} task={x} outlook={outlooks.get(x.id)} drag={key === "backlog" && x.state === "backlog"} down={below(x.id, backlog)} />
          ))}
          {waiting.slice(0, Math.max(0, cut - items.length)).map((i) => (
            <IssueCard key={i.kind + i.ref} issue={i} onOpen={() => setOpen(i)} />
          ))}
          {total > cut && (
            <button
              className="inline-flex items-center gap-1.5 self-start h-7 px-2 py-0 border-0 rounded-md bg-transparent text-muted-foreground text-xs cursor-pointer hover:bg-accent/60 hover:text-foreground"
              onClick={() => setExpanded([...expanded, key])}
            >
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
    <div
      className="flex items-center gap-0.5 overflow-x-auto [scrollbar-width:none] [&_button]:flex [&_button]:h-7 [&_button]:shrink-0 [&_button]:cursor-pointer [&_button]:items-center [&_button]:gap-1.5 [&_button]:rounded-md [&_button]:px-2.5 [&_button]:text-sm [&_button]:text-muted-foreground [&_button:hover]:bg-accent [&_button[aria-selected=true]]:bg-accent [&_button[aria-selected=true]]:font-medium [&_button[aria-selected=true]]:text-foreground"
      role="tablist"
    >
      {tabs.map((x) => (
        <button
          key={x.key}
          role="tab"
          aria-selected={tab === x.key}
          onClick={() => {
            setTab(x.key);
          }}
        >
          {x.key === "linear" && <span className="w-[9px] h-[9px] flex-none rounded-[2.5px] bg-info-foreground" />}
          {x.label()}
          <span className="text-muted-foreground text-xs tabular-nums">{tasks ? count(x.key) + (paged.more ? "+" : "") : ""}</span>
        </button>
      ))}
    </div>
  );

  return (
    <>
      <Topbar crumbs={[t("nav.tasks")]} after={tabBar}>
        <button
          className={cn(buttonVariants({ variant: "ghost-muted" }) + (filtering || filtered ? " bg-accent text-foreground" : ""))}
          onClick={() => setFiltering(!filtering)}
          aria-expanded={filtering || filtered}
          aria-label={t("tasks.filter")}
          title={t("tasks.filter") + " (F)"}
        >
          <ListFilter size={15} />
        </button>
        <div className="items-center rounded-lg bg-muted p-0.5 [&_button]:flex [&_button]:h-7 [&_button]:min-w-7 [&_button]:cursor-pointer [&_button]:items-center [&_button]:justify-center [&_button]:gap-1.5 [&_button]:rounded-md [&_button]:px-2 [&_button]:text-muted-foreground [&_button]:text-xs [&_button]:whitespace-nowrap [&_button[aria-pressed=true]]:bg-popover [&_button[aria-pressed=true]]:text-foreground [&_button[aria-pressed=true]]:shadow-xs inline-flex gap-1">
          <button aria-pressed={view === "list"} onClick={() => choose("list")} aria-label={t("tasks.list")} title={t("tasks.list")}>
            <List size={14} />
          </button>
          <button aria-pressed={view === "board"} onClick={() => choose("board")} aria-label={t("tasks.board")} title={t("tasks.board")}>
            <SquareKanban size={14} />
          </button>
        </div>
        <Button onClick={openNewTask} aria-label={t("task.new")}>
          <Plus size={14} className="md:hidden" /> <span className="max-md:hidden">{t("task.new")}</span>
        </Button>
      </Topbar>
      {(filtering || filtered) && (
        <div className="flex flex-wrap items-center gap-2 min-h-11 px-5 py-[7px] border-b max-md:px-3 max-md:py-1.5">
          <label className="flex items-center gap-[7px] flex-1 min-w-45 max-w-90 h-7 px-2.5 py-0 rounded-md border [&_input]:flex-1 [&_input]:min-w-0 [&_input]:border-0 [&_input]:bg-transparent [&_input]:text-foreground [&_input]:text-xs max-md:max-w-none max-md:basis-full">
            <Search size={13} className="text-muted-foreground" />
            <input type="search" autoFocus placeholder={t("tasks.search")} value={q} onChange={(e) => setQ(e.target.value)} />
          </label>
          {repos.length > 1 && (
            <Select value={repo} onChange={setRepo} label={t("prop.repo")} options={[{ value: "", label: t("tasks.allRepos") }, ...repos.map((r) => ({ value: r, label: r }))]} />
          )}
          {filtered && (
            <Button
              variant="ghost-muted"
              onClick={() => {
                setQ("");
                setRepo("");
                setFiltering(false);
              }}
            >
              {t("tasks.clearFilter")}
            </Button>
          )}
        </div>
      )}
      {error && (tasks ? <NotUpdated why={error} /> : <p className="m-4 text-destructive-foreground text-sm">{t("common.error", { why: error })}</p>)}
      {!tasks && !error && <Skeleton />}
      {tasks && tab === "stopped" && <p className="border-b px-5 py-2 text-muted-foreground text-xs max-md:px-4">{t("tasks.stoppedHint")}</p>}
      {problems.map((k) => (
        <div
          key={k}
          className="rounded-lg border border-destructive/24 bg-destructive/6 px-3 py-2 text-destructive-foreground text-sm wrap-anywhere"
          style={{ margin: "10px 14px 0" }}
        >
          {t("issues.failed", { source: sourceName(k), why: issueData?.[k].problem || "" })}
        </div>
      ))}
      {tasks && all.length === 0 && allIssues.length === 0 && (
        <Empty kind="tasks" title={t("tasks.none")} desc={t("tasks.noneHint")}>
          <Button onClick={openNewTask}>
            <Plus size={14} /> {t("task.new")}
          </Button>
        </Empty>
      )}
      {tasks &&
        (all.length > 0 || allIssues.length > 0) &&
        (view === "board" ? (
          <div className="flex items-start gap-2.5 flex-1 min-h-0 px-4 pt-3.5 pb-4 overflow-auto max-md:p-3 max-md:[scroll-snap-type:x_mandatory] max-md:[scroll-padding:12px]">
            {tab === "stopped" ? column("stopped") : columns.map(column)}
            {tab !== "stopped" &&
              (unfolded ? (
                column("stopped")
              ) : (
                <button
                  className="flex flex-col items-center gap-2.5 flex-none w-9.5 min-h-57 px-0 py-3 border-0 rounded-lg bg-accent/60 text-foreground text-sm font-medium cursor-pointer hover:bg-accent [&>span]:[writing-mode:vertical-rl] [&>span]:whitespace-nowrap max-md:[scroll-snap-align:start]"
                  onClick={() => setUnfolded(true)}
                  aria-label={t("tasks.col.stopped")}
                  title={t("tasks.stoppedHint")}
                >
                  <StatusIcon state="not_done" />
                  <span>
                    {t("tasks.tab.stopped")} <span className="text-muted-foreground text-xs tabular-nums">{stoppedN}</span>
                  </span>
                </button>
              ))}
          </div>
        ) : (
          <div className="min-h-0 flex-1 overflow-y-auto">
            <div className="px-0 pt-0 pb-3">
              {shown.length === 0 && issues.length === 0 && <div className="px-5 py-10 text-muted-foreground text-center">{t("tasks.empty")}</div>}
              {groups.map((g) => {
                const in_ = inOrder(g);
                const waiting = g.key === "backlog" ? issues : [];
                if (in_.length === 0 && waiting.length === 0) return null;
                return (
                  <div data-group={g.key} key={g.key}>
                    <div className="sticky top-0 z-[2] flex items-center gap-2 py-0 bg-background [background-image:linear-gradient(var(--muted),var(--muted))] shadow-[0_0_0_4px_var(--card)] font-medium max-md:ml-1 max-md:mr-1 h-9 m-0 px-5 rounded-none border-b text-sm first:mt-0">
                      <GroupIcon icon={g.icon} />
                      {g.title()} <span className="text-muted-foreground tabular-nums font-medium">{in_.length + waiting.length}</span>
                    </div>
                    {in_.map((x) => (
                      <TaskRow key={x.id} task={x} live={g.key === "running"} sel={sel} outlook={outlooks.get(x.id)} down={below(x.id, backlog)} />
                    ))}
                    {waiting.map((i) => (
                      <IssueRow key={i.kind + i.ref} issue={i} onOpen={() => setOpen(i)} />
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
          <Button
            variant="outline"
            onClick={() => {
              const ids = startable.map((x) => x.id);
              sel.clear();
              act(() => Promise.all(ids.map((id) => begin(id))), {
                change: onTasks(ids, (x) => ({ ...x, state: "queued" })),
              });
            }}
          >
            <Play size={11} /> {tn("select.start", startable.length)}
          </Button>
        )}
        {removable.length > 0 && (
          <Button
            variant="destructive-ghost"
            onClick={() => {
              const ids = removable.map((x) => x.id);
              sel.clear();
              deleteTasks(ids, tn("select.deleting", ids.length));
            }}
          >
            <Trash2 size={11} /> {tn("select.delete", removable.length)}
          </Button>
        )}
        {stoppable.length > 0 && (
          <Button
            variant="destructive-ghost"
            onClick={() => {
              stopTasks(stoppable, () => sel.clear());
            }}
          >
            <Square size={11} /> {tn("select.stop", stoppable.length)}
          </Button>
        )}
      </SelectionBar>
    </>
  );
}
