import { FileQuestion } from "lucide-react";
import { NotUpdated } from "~/components/work/NotUpdated";
import { Skeleton } from "~/components/work/Skeleton";
import { Message } from "~/pages/Message";
import { roundText } from "~/work/round";
import type { TaskLine } from "~/data/work";
import {
  Bot,
  ChevronRight,
  Circle,
  CircleAlert,
  CircleCheck,
  CircleMinus,
  CircleX,
  Copy,
  ExternalLink,
  FileText,
  Flag,
  GitBranch,
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  Link2,
  ListChecks,
  Loader,
  MessageCircleQuestionMark,
  MonitorCheck,
  MonitorUp,
  MoreHorizontal,
  Pencil,
  Play,
  Plus,
  RotateCcw,
  ScanEye,
  ShieldCheck,
  Square,
  Trash2,
  Upload,
  User,
  Wrench,
  Zap,
  type LucideIcon,
} from "lucide-react";
import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from "react";
import { api, useData } from "~/data/api";
import type { Finding, HarnessRun, Machine, Place, PullView, Risk, Round, TaskView } from "~/data/work";
import { TaskChanges } from "~/components/work/Changes";
import { Chip, type Tone } from "~/components/work/Chip";
import { DoneWhen } from "~/components/work/DoneWhen";
import { Evidence } from "~/components/work/Evidence";
import { Findings, stillOpen, verdictText } from "~/components/work/Findings";
import { GoOn, Reply } from "~/components/work/GoOn";
import { LearnedNotes } from "~/components/work/Learned";
import { anyMachine, MachinePicker, PlaceIcon, placeName, useHome } from "~/components/work/MachinePicker";
import { movable, moveTask } from "~/components/work/MoveTask";
import { Markdown } from "~/components/work/Markdown";
import { copyLink, Menu, type Action } from "~/components/work/Menu";
import { Proofs } from "~/components/work/Proofs";
import { checkState, PullActions, type Activity } from "~/components/work/PullActivity";
import { Runs } from "~/components/work/Runs";
import { stateName } from "~/components/work/Status";
import { useTick } from "~/components/work/TaskRow";
import { Tile } from "~/components/work/Tile";
import { toast } from "~/components/Toast";
import { act, deleteTasks, duplicateTask, onTasks, startTask } from "~/data/act";
import { stopTask } from "~/components/work/StopTask";
import { openStart, StartChips } from "~/components/work/StartPanel";
import { Origin } from "~/components/work/Origin";
import { Topbar } from "~/components/work/Topbar";
import { Undo } from "~/components/work/Undo";
import { WorkDone } from "~/components/work/WorkDone";
import { at, clock, lasted, shortRepo, stopText, usd, whyText } from "~/work/format";
import { proofCount, proven } from "~/work/fold";
import { t, tn } from "~/i18n";
import { link, navigate, query, useAddress } from "~/router";
import { tabOf, taskPath, type TaskTab } from "~/work/tasktab";
import { Button, buttonVariants } from "~/components/ui/button";
import { cn } from "~/lib/utils";
import { pullIn } from "~/work/pull";

// The session loads apart, so as not to weigh on the rest of the app.
const TaskSession = lazy(() => import("~/components/work/TaskSession"));

function counts(changes?: string): [number, number] | undefined {
  if (!changes) return undefined;
  const add = /(\d+) insertion/.exec(changes);
  const del = /(\d+) deletion/.exec(changes);
  return [add ? +add[1] : 0, del ? +del[1] : 0];
}

// Pull is where a task's pull request is: its repository, with its address, its number, and its page in kamar.
interface Pull {
  repo: string;
  home: string;
  number: string;
  path: string;
}

function pullOf(url?: string): Pull | undefined {
  const p = pullIn(url);
  return p && { ...p, path: `/pulls/${p.repo}/${p.number}` };
}

const ended = (task: TaskView) => ["done", "not_done", "needs_human", "failed", "cancelled"].includes(task.state);

export function TaskPage({ id }: { id: string }) {
  const { data: task, error, status } = useData<TaskView>("/tasks/" + id);
  const pull = pullOf(task?.pr);
  const { data: pr } = useData<PullView>(pull ? pull.path : null);
  const { data: activity, error: activityError } = useData<Activity>(pull ? pull.path + "/activity" : null);
  const [editing, setEditing] = useState<string>();
  useAddress();
  const tab = tabOf(query("tab"), query("part"));
  const running = task?.state === "running" || task?.state === "stopping";
  useTick(!!running);

  async function saveText() {
    const text = editing!;
    setEditing(undefined);
    const took = await act(() => api(`/tasks/${task!.id}/edit`, { text }), {
      change: onTasks([task!.id], (x) => ({ ...x, asked: text, task: text.trim().split("\n")[0] }) as TaskLine),
    });
    if (!took) setEditing(text);
  }

  const crumbs = [{ to: "/tasks", label: t("nav.tasks") }, ...(task ? [shortRepo(task.repo)] : []), task?.issue || task?.id || id];
  // Only kamar saying there is no such task takes the page away: when it does not answer, what is there stays.
  if (status === 404)
    return (
      <Message icon={FileQuestion} text={t("task.goneText")} title={t("task.gone")}>
        <Button render={<a {...link("/tasks")} />} variant="outline">
          {t("task.toTasks")}
        </Button>
      </Message>
    );
  if (!task)
    return (
      <>
        <Topbar crumbs={crumbs} back="/tasks" />
        {error ? <p className="m-4 text-destructive-foreground text-sm">{t("common.error", { why: error })}</p> : <Skeleton />}
      </>
    );
  const removable = task.state !== "queued" && task.state !== "running" && task.state !== "waiting" && task.state !== "stopping";
  const actions: (Action | false)[] = [
    task.state === "backlog" && { icon: <Pencil />, label: t("task.edit"), run: () => setEditing(task.asked) },
    ended(task) && { icon: <RotateCcw />, label: t("task.retry"), run: () => duplicateTask(task, true) },
    { icon: <Copy />, label: t("task.duplicate"), run: () => duplicateTask(task, false) },
    { icon: <Link2 />, label: t("common.copyLink"), run: () => copyLink("/tasks/" + task.id, () => toast(t("common.linkCopied"))) },
    removable && {
      icon: <Trash2 />,
      label: t("task.delete"),
      danger: true,
      run: () => {
        deleteTasks([task.id], t("task.deleting", { id: task.id }));
        navigate("/tasks", true);
      },
    },
  ];
  const menu = <Menu actions={actions.filter((a) => !!a)} icon={<MoreHorizontal />} label={t("task.actions")} />;
  const bar = (
    <>
      <Topbar crumbs={crumbs} back="/tasks">
        {menu}
      </Topbar>
      {error && <NotUpdated why={error} />}
    </>
  );
  const rounds = task.rounds || [];
  const proved = [...rounds].reverse().find((r) => r.proofs?.length);
  const worked = [...rounds].reverse().find((r) => r.work?.length);
  const tried = proved ? undefined : [...rounds].reverse().find((r) => r.evidence?.length);
  const reviewed = [...rounds].reverse().find((r) => r.review);
  const open = openFindings(task);
  const facts = <Facts task={task} proved={proved} open={open} pull={pull} activity={activity} activityError={!!activityError} />;
  // A task that has not run yet has only what it asks and how to start it: one page, without tabs.
  const fresh = !task.started && (task.state === "backlog" || task.state === "queued");
  // The tabs go right under the title and its line; what to decide leads the summary, or the page of a task that has
  // not run yet, so that the changes and the session have the rest of the screen.
  const next = <Next task={task} pull={pull} activity={activity} pr={pr} facts={facts} />;
  const top = (
    <div className="[&_h1]:mx-0 [&_h1]:mt-0 [&_h1]:mb-1.5 [&_h1]:text-xl [&_h1]:font-medium [&_h1]:leading-[1.3]">
      <Head task={task} />
      <h1>{task.task}</h1>
      <Meta task={task} pull={pull} />
      {fresh ? next : <Tabs task={task} tab={tab} proved={proved} tried={tried} open={open?.findings.length || 0} />}
    </div>
  );
  const asks =
    editing !== undefined ? (
      <div className="[&_textarea]:w-full [&_textarea]:resize-y [&_textarea]:text-xs [&_textarea]:leading-relaxed">
        <textarea
          className="h-8 w-full min-w-0 rounded-lg border border-input bg-popover px-2.5 outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32 font-mono text-[0.92em]"
          rows={14}
          value={editing}
          onChange={(e) => setEditing(e.target.value)}
          autoFocus
        />
        <div className="flex justify-end gap-2 mx-0 mt-2 mb-3.5">
          <Button variant="ghost-muted" onClick={() => setEditing(undefined)}>
            {t("common.cancel")}
          </Button>
          <Button disabled={!editing.trim() || editing === task.asked} onClick={saveText}>
            {t("settings.save")}
          </Button>
        </div>
      </div>
    ) : (
      <Asks task={task} withoutDoneWhen={!!proved} withoutToDo={!!worked} />
    );
  if (fresh)
    return (
      <>
        {bar}
        <div className="min-h-0 flex-1 overflow-y-auto">
          <div className="w-full max-w-280 mx-auto my-0 px-10 pt-7 pb-18 max-md:px-4 max-md:pt-4.5 max-md:pb-10">
            {top}
            <div className="max-w-195 pt-6.5">{asks}</div>
          </div>
        </div>
      </>
    );
  // The changes and the session fill the page below its top, and scroll on their own.
  if (tab === "changes" || tab === "session")
    return (
      <>
        {bar}
        <Fill>
          <div className="flex-none overflow-hidden">
            <div className="w-full max-w-280 mx-auto my-0 px-10 pt-7 pb-0 max-md:px-4 max-md:pt-4.5 flex-none">{top}</div>
          </div>
          {tab === "changes" ? (
            <TaskChanges id={task.id} home={pull?.home} state={task.state} canGoOn={task.can_go_on} />
          ) : (
            <div className="flex flex-1 min-h-0 mt-0 max-md:h-full">
              <Suspense fallback={null}>
                <TaskSession task={task} />
              </Suspense>
            </div>
          )}
        </Fill>
      </>
    );
  let body: ReactNode;
  switch (tab) {
    case "proofs":
      body = (
        <>
          {asks}
          {proved && <DoneWhen task={task.id} round={proved} />}
          {worked && <WorkDone round={worked} />}
          {tried && (
            <section className="mt-5">
              <div className="flex items-center gap-2 mx-0 mb-3 text-sm font-medium first:mt-0 mt-0">{t("done.evidence")}</div>
              <Evidence task={task.id} round={tried.number} tried={tried.tried} files={tried.evidence} dropped={tried.evidence_dropped} flattened={tried.evidence_flattened} />
            </section>
          )}
          {!proved && !tried && <p className="text-muted-foreground mx-0 mt-4 mb-0">{t("task.part.noProofs")}</p>}
        </>
      );
      break;
    case "reviewer":
      body = (
        <>
          {reviewed ? (
            [...rounds]
              .reverse()
              .filter((r) => r.review)
              .map((r, i) => <Verdict key={r.number} task={task} round={r} risks={i === 0 ? pr?.brief?.risks : undefined} first={i === 0} />)
          ) : (
            <p className="text-muted-foreground mx-0 mt-4 mb-0">{t("task.part.noReview")}</p>
          )}
          <GateList task={task} />
        </>
      );
      break;
    case "rounds":
      body = <Feed task={task} />;
      break;
    default:
      body = (
        <>
          {next}
          <Summary task={task} pr={pr} proved={proved} tried={tried} reviewed={reviewed} open={open} asks={asks} />
        </>
      );
  }
  return (
    <>
      {bar}
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="w-full max-w-280 mx-auto my-0 px-10 pt-7 pb-18 max-md:px-4 max-md:pt-4.5 max-md:pb-10">
          {top}
          <div className={cn("max-w-195 pt-6.5" + (tab === "summary" ? " max-w-none" : ""))} role="tabpanel">
            {body}
          </div>
        </div>
      </div>
    </>
  );
}

// Fill holds the changes or the session under the page's top. On a wide screen the top stays and they fill the rest;
// on a phone the top would leave them less than half the screen, so it scrolls away with them: they take the whole
// height under it, and once the user scrolls down inside them the top goes out of view. Only what the user scrolls
// moves it, not the session sticking to its last message on its own.
function Fill({ children }: { children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const phone = window.matchMedia("(max-width: 820px)");
    const seen = new WeakMap<EventTarget, number>();
    let touched = 0;
    const touch = () => (touched = Date.now());
    const scrolled = (e: Event) => {
      const inner = e.target as HTMLElement;
      if (inner === el || !phone.matches || !(inner instanceof HTMLElement)) return;
      const before = seen.get(inner);
      seen.set(inner, inner.scrollTop);
      if (before === undefined || inner.scrollTop <= before || Date.now() - touched > 1000) return;
      const end = el.scrollHeight - el.clientHeight;
      if (el.scrollTop < end) el.scrollTop = end;
    };
    el.addEventListener("touchmove", touch, { passive: true });
    el.addEventListener("wheel", touch, { passive: true });
    el.addEventListener("scroll", scrolled, true);
    return () => {
      el.removeEventListener("touchmove", touch);
      el.removeEventListener("wheel", touch);
      el.removeEventListener("scroll", scrolled, true);
    };
  }, []);
  return (
    <div ref={box} className="flex flex-1 flex-col min-h-0 max-md:block max-md:overflow-y-auto">
      {children}
    </div>
  );
}

// Open are the findings of the review that stands, the last round's or, when that round changed nothing, the one's before
// it, that the user can still send back to the agent: to fix, or as not real. Those a second reading did not confirm are
// not open: nobody has to fix them, and the reviewer's tab shows them with why.
interface Open {
  round: Round;
  findings: Finding[];
}

function openFindings(task: TaskView): Open | undefined {
  const rounds = task.rounds || [];
  const r = task.judged_round ? rounds.find((x) => x.number === task.judged_round) : rounds[rounds.length - 1];
  const findings = stillOpen(r?.review?.findings);
  if (!r || !findings.length || !(task.can_go_on || task.state === "running")) return undefined;
  return { round: r, findings };
}

// Meta is the line under a task's title: its repository, its branch, the computer that runs it, its pull request, and
// its rounds, how long it took and what it cost.
function Meta({ task, pull }: { task: TaskView; pull?: Pull }) {
  const rounds = task.rounds?.length || 0;
  const span = task.started && task.ended ? lasted(task.started, task.ended) : task.started && task.state === "running" ? clock(task.started) : "";
  const time = span === "0 s" ? "" : span;
  const spent = [rounds ? tn("task.roundsN", rounds) : "", time, task.cost ? usd(task.cost.usd) : ""].filter(Boolean).join(" · ");
  return (
    <div className="flex flex-wrap items-center gap-y-1 gap-x-4 mb-4.5 text-muted-foreground text-xs">
      <span className="inline-flex items-center gap-[5px] min-w-0 font-medium text-foreground">{task.repo}</span>
      {task.branch && (
        <span
          className="inline-flex items-center gap-[5px] min-w-0 font-mono text-xs overflow-hidden max-w-85 text-ellipsis whitespace-nowrap max-md:max-w-full"
          title={task.base ? task.branch + " → " + task.base : task.branch}
        >
          <GitBranch size={12} className="text-muted-foreground" /> {task.branch}
          {task.base && <span className="text-muted-foreground"> → {task.base}</span>}
        </span>
      )}
      <span className="inline-flex items-center gap-[5px] min-w-0">
        <Where task={task} />
      </span>
      <Origin task={task} />
      {pull && (
        <span className="inline-flex items-center gap-[5px] min-w-0">
          <a className="text-foreground underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground inline-flex items-center gap-1" {...link(pull.path)}>
            <GitPullRequest size={12} /> #{pull.number}
          </a>
          <a className="text-muted-foreground inline-flex items-center gap-1" href={task.pr} target="_blank" rel="noreferrer" title="GitHub">
            <ExternalLink size={11} />
          </a>
        </span>
      )}
      {spent && <span className="inline-flex items-center gap-[5px] min-w-0 tabular-nums">{spent}</span>}
    </div>
  );
}

// Facts are the line of the decision band under what to do: how many points of when it is done have their proof, how
// many gates passed, the findings not resolved and the pull request's CI, those there are.
function Facts({ task, proved, open, pull, activity, activityError }: { task: TaskView; proved?: Round; open?: Open; pull?: Pull; activity?: Activity; activityError: boolean }) {
  const out: { key: string; text: string; tone?: string }[] = [];
  if (proved) {
    const [n, of] = proofCount(proved);
    out.push({ key: "proofs", text: t("task.fact.proofs", { n, of }), tone: n === of ? "text-success-foreground" : "text-destructive-foreground" });
  }
  const gates = [...(task.rounds || [])].reverse().find((r) => r.gates?.length)?.gates;
  if (gates) {
    const passed = gates.filter((g) => g.passed || g.flaky).length;
    out.push({
      key: "gates",
      text: t("task.fact.gates", { n: passed, of: gates.length }),
      tone: passed === gates.length ? "text-success-foreground" : "text-destructive-foreground",
    });
  }
  if (open) out.push({ key: "findings", text: tn("task.fact.findingsN", open.findings.length), tone: "text-warning-foreground" });
  if (pull && activity && !activity.checks_forbidden && activity.checks.length) {
    const states = activity.checks.map(checkState);
    const fail = states.filter((s) => s === "fail").length;
    const going = states.filter((s) => s === "running").length;
    const ok = states.filter((s) => s === "ok" || s === "skip").length;
    out.push(
      fail
        ? { key: "ci", text: t("task.fact.ciFail", { n: fail, of: states.length }), tone: "text-destructive-foreground" }
        : going
          ? { key: "ci", text: t("task.fact.ciRunning", { n: going }) }
          : { key: "ci", text: t("task.fact.ci", { n: ok, of: states.length }), tone: "text-success-foreground" },
    );
  } else if (pull && (activityError || activity?.checks_forbidden)) out.push({ key: "ci", text: t("task.fact.ciUnread") });
  for (const where of new Set((task.secret_leaks || []).map((l) => t("task.fact.leak", { name: l.name, host: l.host }))))
    out.push({ key: where, text: where, tone: "text-destructive-foreground" });
  if (task.secrets_read?.length) out.push({ key: "secrets", text: t("task.fact.secretsRead", { names: task.secrets_read.join(", ") }) });
  if (task.secrets_hosted?.length) out.push({ key: "hosted", text: t("task.fact.secretsHosted", { names: task.secrets_hosted.join(", ") }) });
  if (!out.length) return null;
  return (
    <div className="flex flex-wrap gap-y-1 gap-x-4 mr-0 ml-6 mt-2 mb-0 text-muted-foreground text-xs tabular-nums">
      {out.map((f) => (
        <span key={f.key} className={f.tone}>
          {f.text}
        </span>
      ))}
    </div>
  );
}

// Tabs are the parts of a task's page, each with what it holds in a word, and the open one in the address.
function Tabs({ task, tab, proved, tried, open }: { task: TaskView; tab: TaskTab; proved?: Round; tried?: Round; open: number }) {
  const diff = counts(task.changes);
  const rounds = task.rounds?.length || 0;
  const running = task.state === "running" || task.state === "stopping";
  const proofs = proved?.proofs?.length || tried?.evidence?.length || 0;
  const items: { id: TaskTab; label: string; n?: ReactNode }[] = [
    { id: "summary", label: t("task.tab.summary") },
    { id: "proofs", label: t("task.tab.proofs"), n: proofs || undefined },
    { id: "reviewer", label: t("task.tab.reviewer"), n: open ? tn("task.tab.openN", open) : undefined },
    { id: "rounds", label: t("task.tab.rounds"), n: rounds || undefined },
    {
      id: "changes",
      label: t("task.tab.changes"),
      n:
        diff && diff[0] + diff[1] > 0 ? (
          <span className="tabular-nums">
            <span className="text-success-foreground">+{diff[0]}</span> <span className="text-destructive-foreground">−{diff[1]}</span>
          </span>
        ) : undefined,
    },
    { id: "session", label: t("task.tab.session"), n: running ? <Loader size={11} className="animate-spin" aria-label={t("task.next.running")} /> : undefined },
  ];
  return (
    <div
      className="flex gap-1 overflow-x-auto overflow-y-hidden [scrollbar-width:none] [overscroll-behavior-x:contain] border-b max-md:mx-[-16px] max-md:mt-4.5 max-md:mb-0 max-md:px-3 max-md:py-0 mt-0"
      role="tablist"
      aria-label={t("task.tab.label")}
    >
      {items.map((x) => (
        <a
          key={x.id}
          ref={tab === x.id ? inView : undefined}
          role="tab"
          aria-selected={tab === x.id}
          className={cn(
            "inline-flex flex-none items-center gap-1.5 mb-[calc(-1_*_1px)] px-2.5 pt-[9px] pb-2.5 border-b border-b-transparent text-muted-foreground font-medium whitespace-nowrap hover:text-foreground hover:[transition-duration:0s]" +
              (tab === x.id ? " [border-bottom-color:var(--foreground)] text-foreground" : ""),
          )}
          {...tabLink(task.id, x.id)}
        >
          {x.label}
          {x.n !== undefined && <span className="text-muted-foreground text-xs font-normal [&_svg]:block [&_svg]:text-warning-foreground tabular-nums">{x.n}</span>}
        </a>
      ))}
    </div>
  );
}

// inView scrolls the row of tabs sideways to bring the open one into view, when the row is wider than the page, as on
// a phone; the page itself does not move.
function inView(el: HTMLAnchorElement | null) {
  const bar = el?.parentElement;
  if (!el || !bar) return;
  const a = el.getBoundingClientRect();
  const b = bar.getBoundingClientRect();
  if (a.right > b.right) bar.scrollLeft += a.right - b.right + 16;
  else if (a.left < b.left) bar.scrollLeft -= b.left - a.left + 16;
}

// tabLink opens a tab of the task's page in place, without a new entry in the history, and still in a new browser tab
// with a modifier key.
function tabLink(id: string, tab: TaskTab) {
  const to = taskPath(id, tab);
  return {
    href: to,
    onClick: (e: React.MouseEvent) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      navigate(to, true);
    },
  };
}

// showReport scrolls the summary down to the report written there.
function showReport() {
  document.getElementById("report")?.scrollIntoView({ behavior: "smooth", block: "start" });
}

// Summary is a task at a glance: what it did, what its agent said in the last round, the points of when it is done with
// their proofs, what it learned, what its runs cost and how to go on with it in Claude Code; beside them, what waits for
// the user.
function Summary({
  task,
  pr,
  proved,
  tried,
  reviewed,
  open,
  asks,
}: {
  task: TaskView;
  pr?: PullView;
  proved?: Round;
  tried?: Round;
  reviewed?: Round;
  open?: Open;
  asks: ReactNode;
}) {
  const rounds = task.rounds || [];
  const did = pr?.brief?.summary || reviewed?.review?.summary;
  const lastRound = rounds[rounds.length - 1];
  const said = lastRound?.agent_said && withoutQuestion(lastRound.verified ? withoutVerified(lastRound.agent_said) : lastRound.agent_said);
  const learned = (task.notes || []).filter((n) => n.outcome !== "waiting");
  const empty = !did && !said && !proved && !tried && !task.report_only;
  return (
    <div className="grid [grid-template-columns:minmax(0,_1fr)_340px] items-start gap-10 max-[1080px]:[grid-template-columns:minmax(0,_1fr)_300px] max-[1080px]:gap-7 max-md:[grid-template-columns:minmax(0,_1fr)] max-md:gap-7">
      <div className="flex min-w-0 flex-col gap-6">
        {task.report_only && <Written task={task} />}
        {did && (
          <section>
            <h2 className="flex items-baseline gap-2 mx-0 mt-0 mb-2.5 text-foreground text-sm font-medium">{t("task.sum.did")}</h2>
            <div className="text-sm leading-[1.65] text-muted-foreground">
              <Markdown text={did} />
            </div>
          </section>
        )}
        {said && (
          <section>
            <h2 className="flex items-baseline gap-2 mx-0 mt-0 mb-2.5 text-foreground text-sm font-medium">
              {t("task.sum.lastRound")}
              {rounds.length > 1 && <span className="text-muted-foreground text-xs font-normal">{t("review.round", { n: lastRound.number })}</span>}
            </h2>
            <div className="text-sm leading-[1.65] text-muted-foreground">
              <Markdown text={said} />
            </div>
          </section>
        )}
        {proved && <Points task={task} round={proved} />}
        {!proved && tried && (
          <section>
            <h2 className="flex items-baseline gap-2 mx-0 mt-0 mb-2.5 text-foreground text-sm font-medium">{t("done.evidence")}</h2>
            <div className="rounded-lg bg-popover border [overflow:clip]">
              <a
                className="grid [grid-template-columns:15px_minmax(0,_1fr)_auto_13px] items-center gap-2.5 px-3.5 py-2.5 text-foreground hover:bg-accent/60 hover:[transition-duration:0s] max-md:[grid-template-columns:15px_minmax(0,_1fr)_auto] max-md:[&>svg]:last:hidden"
                {...tabLink(task.id, "proofs")}
              >
                <FileText size={15} className="text-muted-foreground" />
                <span className="wrap-anywhere">{tn("evidence.count", tried.evidence!.length)}</span>
                <span className="text-xs whitespace-nowrap text-muted-foreground tabular-nums">{t("review.round", { n: tried.number })}</span>
                <ChevronRight size={13} className="text-muted-foreground" />
              </a>
            </div>
          </section>
        )}
        {/* A task with nothing done yet shows what it asks, so that the page says what it is about. */}
        {empty && (
          <>
            <p className="text-muted-foreground m-0">{t("task.sum.none")}</p>
            {asks}
          </>
        )}
        {learned.length > 0 && (
          <section>
            <h2 className="flex items-baseline gap-2 mx-0 mt-0 mb-2.5 text-foreground text-sm font-medium">{t("learned.title")}</h2>
            <div className="rounded-lg bg-popover border">
              <LearnedNotes notes={learned} />
            </div>
          </section>
        )}
        {task.cost && (
          <section>
            <h2 className="flex items-baseline gap-2 mx-0 mt-0 mb-2.5 text-foreground text-sm font-medium">{t("runs.title")}</h2>
            <div className="rounded-lg bg-popover border px-3.5 py-[13px]">
              <Runs cost={task.cost} />
            </div>
          </section>
        )}
        {task.resume && <Resume task={task} />}
      </div>
      <aside className={cn("px-4 py-3.5 rounded-xl bg-muted max-md:[order:-1]" + (!open ? " max-md:hidden" : ""))}>
        <h2 className="flex items-baseline gap-2 mx-0 mt-0 mb-2.5 text-foreground text-sm font-medium">{t("task.sum.pending")}</h2>
        {open && (
          <div>
            <div className="flex items-baseline gap-2 text-muted-foreground text-xs font-medium">{tn("task.fact.findingsN", open.findings.length)}</div>
            <div className="mt-2">
              <Findings findings={open.round.review!.findings!} task={task.id} round={open.round.number} actionable running={task.state === "running"} onlyOpen />
            </div>
          </div>
        )}
        {!open && <p className="text-muted-foreground m-0">{t("task.sum.nothing")}</p>}
      </aside>
    </div>
  );
}

// Points is the short list of when the task is done: each point with whether it has its proof and how many files prove
// it, which leads to the tab of proofs.
function Points({ task, round }: { task: TaskView; round: Round }) {
  const kept = new Map((round.evidence || []).map((f) => [f.name, f]));
  const [n, of] = proofCount(round);
  return (
    <section>
      <h2 className="flex items-baseline gap-2 mx-0 mt-0 mb-2.5 text-foreground text-sm font-medium">
        {t("done.title")}
        <span className={cn("text-warning-foreground text-xs font-medium" + (n === of ? " text-success-foreground" : ""))}>{t("done.proven", { n, of })}</span>
      </h2>
      <div className="rounded-lg bg-popover border [overflow:clip]">
        {(round.proofs || []).map((p, i) => {
          const ok = proven(p, kept);
          return (
            <a
              key={i}
              className="grid [grid-template-columns:15px_minmax(0,_1fr)_auto_13px] items-center gap-2.5 px-3.5 py-2.5 text-foreground hover:bg-accent/60 hover:[transition-duration:0s] max-md:[grid-template-columns:15px_minmax(0,_1fr)_auto] max-md:[&>svg]:last:hidden"
              {...tabLink(task.id, "proofs")}
            >
              {ok ? (
                <CircleCheck size={15} className="text-success-foreground fill-success/18" />
              ) : p.not_done || p.files?.length ? (
                <CircleAlert size={15} className="text-warning-foreground fill-warning/18" />
              ) : (
                <Circle size={15} className="text-muted-foreground" />
              )}
              <span className="wrap-anywhere">{p.point}</span>
              <span className="text-xs whitespace-nowrap text-muted-foreground tabular-nums">
                {p.files?.length ? tn("task.sum.filesN", p.files.length) : t("task.sum.noFiles")}
              </span>
              <ChevronRight size={13} className="text-muted-foreground" />
            </a>
          );
        })}
      </div>
    </section>
  );
}

// Written is the report a task that ends with one left: what it says, the files its agent changed all the same, which
// kamar did not publish, and the issues of Linear it proposes, which wait in the Inbox.
function Written({ task }: { task: TaskView }) {
  if (!task.report && !task.unpublished?.length && !task.issues?.length) return null;
  return (
    <section className="mt-5" id="report">
      <div className="flex items-center gap-2 mx-0 mb-3 text-sm font-medium first:mt-0 mt-0">{t("report.title")}</div>
      {task.unpublished && task.unpublished.length > 0 && (
        <div className="wrap-break-word mx-0 mt-1.5 mb-2.5 px-2.5 py-2 rounded-md bg-accent/60 text-muted-foreground text-xs">
          <b>{t("report.unpublished")}</b> <span className="font-mono text-[0.92em]">{task.unpublished.join(", ")}</span>
        </div>
      )}
      {task.report ? (
        <div className="text-sm leading-[1.65] text-muted-foreground">
          <Markdown text={task.report} />
        </div>
      ) : (
        <p className="text-muted-foreground mx-0 mt-4 mb-0">{t("report.none")}</p>
      )}
      {task.issues && task.issues.length > 0 && (
        <>
          <div className="flex items-center gap-2 mx-0 mb-3 text-sm font-medium first:mt-0 mt-0">{tn("report.issuesN", task.issues.length)}</div>
          <ul className="mx-0 mt-1 mb-2 pl-4.5 text-sm leading-relaxed">
            {task.issues.map((d, i) => (
              <li key={i}>
                <span className="font-medium text-foreground">{d.title}</span>
                {(d.team || d.labels?.length) && <span className="text-muted-foreground"> · {[d.team, ...(d.labels || [])].filter(Boolean).join(" · ")}</span>}
              </li>
            ))}
          </ul>
          <a className="text-foreground underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground" {...link("/")}>
            {t("report.issuesWait")}
          </a>
        </>
      )}
    </section>
  );
}

// Resume is how to go on with the task's session in Claude Code, and where.
function Resume({ task }: { task: TaskView }) {
  return (
    <section>
      <h2 className="flex items-baseline gap-2 mx-0 mt-0 mb-2.5 text-foreground text-sm font-medium">{t("task.resume")}</h2>
      <div className="rounded-lg bg-popover border px-3.5 py-[13px]">
        <div className="flex items-center gap-2 [&_code]:min-w-0 [&_code]:flex-1 [&_code]:truncate [&_code]:text-xs">
          <code className="font-mono text-[0.92em]">{task.resume}</code>
          <Button
            variant="ghost-muted"
            size="icon-sm"
            title={t("task.resumeCopy")}
            aria-label={t("task.resumeCopy")}
            onClick={() =>
              navigator.clipboard?.writeText(task.resume!).then(
                () => toast(t("task.resumeCopied")),
                () => {},
              )
            }
          >
            <Copy size={13} />
          </Button>
        </div>
        <div className="text-muted-foreground mt-1 text-xs">{task.resume_on === "server" ? t("task.resumeOnServer") : t("task.resumeOn", { machine: task.resume_on || "" })}</div>
      </div>
    </section>
  );
}

// gatesOK says that a round's gates pass, and how many it skipped because the change did not touch their paths.
function gatesOK(gates: NonNullable<Round["gates"]>): string {
  const ran = gates.filter((g) => !g.skipped).length;
  const skipped = ran < gates.length ? t("act.gatesSkipped", { n: gates.length - ran }) : "";
  if (!ran) return skipped;
  const ok = t("act.gatesOK", { n: ran, of: ran });
  return skipped ? ok + " · " + skipped : ok;
}

// GateList is each gate of the last round that ran them, whether it passed and what a failing one printed; or the
// gates the task has, before they ran.
function GateList({ task }: { task: TaskView }) {
  const ran = [...(task.rounds || [])].reverse().find((r) => r.gates?.length);
  if (!ran && !task.gates?.length) return null;
  return (
    <section className="mt-5">
      <div className="flex items-center gap-2 mx-0 mb-3 text-sm font-medium first:mt-0 mt-0">
        {t("task.gates")}
        {ran && (task.rounds?.length || 0) > 1 && <span className="text-muted-foreground tabular-nums font-medium">{t("review.round", { n: ran.number })}</span>}
      </div>
      <div className="rounded-lg bg-popover border px-3.5 py-1.5">
        {ran
          ? ran.gates!.map((g) => {
              const head = (
                <>
                  {g.skipped ? (
                    <CircleMinus size={15} className="text-muted-foreground" />
                  ) : g.passed ? (
                    <CircleCheck size={15} className={cn(g.flaky ? "text-warning-foreground fill-warning/18" : "text-success-foreground fill-success/18")} />
                  ) : (
                    <CircleX size={15} className="text-destructive-foreground" />
                  )}
                  <span className="font-mono text-[0.92em] flex-1 min-w-0 wrap-anywhere">{g.name}</span>
                  <span className={cn("flex-none text-xs " + (g.passed ? "text-muted-foreground" : "text-destructive-foreground"))}>
                    {g.skipped
                      ? t("repo.gateSkipped", { paths: (g.paths || []).join(", ") })
                      : g.flaky
                        ? t("repo.gateFlaky")
                        : g.passed
                          ? t("repo.gatePassed")
                          : t("repo.gateFailed")}
                  </span>
                </>
              );
              return g.output && (!g.passed || g.flaky) ? (
                <details
                  key={g.name}
                  className="[&>summary]:flex [&>summary]:items-center [&>summary]:gap-2.5 [&>summary]:min-h-9 [&>summary]:cursor-pointer [&>summary]:list-none"
                >
                  <summary>{head}</summary>
                  <pre className="mt-2 max-h-80 overflow-auto rounded-lg bg-muted px-3 py-2 font-mono text-xs leading-normal whitespace-pre-wrap wrap-anywhere">{g.output}</pre>
                </details>
              ) : (
                <div key={g.name} className="[&>summary]:flex [&>summary]:items-center [&>summary]:gap-2.5 [&>summary]:min-h-9 [&>summary]:cursor-pointer [&>summary]:list-none">
                  <div className="flex items-center gap-2.5 min-h-9">{head}</div>
                </div>
              );
            })
          : task.gates!.map((name) => (
              <div key={name} className="[&>summary]:flex [&>summary]:items-center [&>summary]:gap-2.5 [&>summary]:min-h-9 [&>summary]:cursor-pointer [&>summary]:list-none">
                <div className="flex items-center gap-2.5 min-h-9">
                  <Circle size={15} className="text-muted-foreground" />
                  <span className="font-mono text-[0.92em] flex-1 min-w-0 wrap-anywhere">{name}</span>
                  <span className="flex-none text-xs text-muted-foreground">{t("repo.gateNever")}</span>
                </div>
              </div>
            ))}
      </div>
    </section>
  );
}

// Head is the line over a task's title, when it has something to say: its issue, that it waits for the plan, and
// whether it was approved at its first round.
function Head({ task }: { task: TaskView }) {
  const rounds = task.rounds?.length || 0;
  const first = task.state === "done" && rounds === 1 && !!task.rounds![0].review?.approved;
  const plan = task.state === "running" && task.plan_until ? t("tasks.planWait", { at: at(task.plan_until) }) : "";
  if (!task.issue && !first && !plan) return null;
  return (
    <div className="flex flex-wrap items-center gap-y-1.5 gap-x-2 mb-3">
      {task.issue && <Chip tone="blue">{task.issue}</Chip>}
      {plan && <Chip tone="orange">{plan}</Chip>}
      {first && (
        <span className="inline-flex items-center h-5 py-0 rounded-md border text-xs font-medium leading-none whitespace-nowrap gap-[5px] px-[7px] bg-[color-mix(in_oklch,_var(--tone)_12%,_transparent)] shadow-none text-[color-mix(in_oklch,_var(--tone)_82%,_var(--foreground))] flex-none mt-[1px] max-w-55 [&_svg]:text-success-foreground [&_svg]:fill-success/18">
          <CircleCheck size={12} /> {t("task.firstPass")}
        </span>
      )}
    </div>
  );
}

// Asks is what the task asks, below its title, without the title again and, when the page shows them with their
// proofs or with where they are done, without the points of when it is done or of what to do; a long one shows its
// start until opened.
function Asks({ task, withoutDoneWhen, withoutToDo }: { task: TaskView; withoutDoneWhen: boolean; withoutToDo: boolean }) {
  let lines = task.asked.trim().split("\n");
  if (lines[0]?.trim() === task.task.trim()) lines = lines.slice(1);
  if (withoutDoneWhen) lines = dropList(lines, doneWhen);
  if (withoutToDo) lines = dropList(lines, toDo);
  const text = lines.join("\n").trim();
  if (!text) return null;
  return (
    <div>
      <div className="text-sm leading-[1.65] text-muted-foreground">
        <Markdown text={text} />
      </div>
    </div>
  );
}

const doneWhen = /^\s*(#+\s*)?(\*\*|__)?\s*(hecho cuando|done when|listo cuando)\b/i;
const toDo = /^\s*(#+\s*)?(\*\*|__)?\s*(qu[ée] hacer|what to do)\s*(:|\*\*|__|$)/i;

// dropList is a task's text without the list that a line heading matches opens: that line and the list after it.
function dropList(lines: string[], heading: RegExp): string[] {
  const at = lines.findIndex((l) => heading.test(l));
  if (at < 0) return lines;
  let end = at + 1;
  while (
    end < lines.length &&
    (/^\s*([-*+]|\d+[.)])\s/.test(lines[end]) ||
      (lines[end].trim() === "" && end + 1 < lines.length && /^\s*([-*+]|\d+[.)])\s/.test(lines[end + 1])) ||
      /^\s{2,}\S/.test(lines[end]))
  )
    end++;
  return [...lines.slice(0, at), ...lines.slice(end)];
}

const level: Record<string, number> = { high: 0, medium: 1, low: 2 };
const riskTone: Record<string, string> = { high: "text-destructive-foreground", medium: "text-warning-foreground" };

// Verdict is what a round's reviewer said: approved or not, its summary and findings, and the risks of the change as
// the brief of its pull request reads them.
function Verdict({ task, round, risks, first }: { task: TaskView; round: Round; risks?: Risk[]; first: boolean }) {
  const r = round.review!;
  const rounds = task.rounds || [];
  const sorted = [...(risks || [])].sort((a, b) => (level[a.level] ?? 3) - (level[b.level] ?? 3)).slice(0, 3);
  return (
    <section className={cn("mt-5" + (first ? "" : " mt-5 pt-5 border-t"))}>
      <div className="flex gap-3">
        <Tile icon={ShieldCheck} tone={r.approved ? "green" : "orange"} size={26} />
        <div className="flex-1 min-w-0">
          <div className="pt-[3px] text-muted-foreground [&_b]:text-foreground [&_b]:font-medium">
            <b>{t("review.reviewer")}</b> {verdictText(r, task.report_only)}
            {rounds.length > 1 && <span className="text-muted-foreground"> · {t("review.round", { n: round.number })}</span>}
            {r.at && <span className="text-muted-foreground tabular-nums"> · {at(r.at)}</span>}
          </div>
          {r.problem && <div className="mt-1.5 text-destructive-foreground">{r.problem}</div>}
          {r.summary && (
            <div className="mt-1.5 text-foreground">
              <Markdown text={r.summary} />
            </div>
          )}
          {!!r.findings?.length && (
            <div className="mt-2">
              <Findings
                findings={r.findings}
                task={task.id}
                round={round.number}
                actionable={round.number === (task.judged_round || rounds[rounds.length - 1].number) && (!!task.can_go_on || task.state === "running")}
                running={task.state === "running"}
              />
            </div>
          )}
          {sorted.length > 0 && (
            <div className="grid gap-1.5 mt-2.5 px-3 py-2.5 rounded-[9px] bg-muted">
              {sorted.map((k, i) => (
                <div className="flex items-baseline gap-2.5" key={i}>
                  <span
                    className={cn(
                      "inline-flex flex-none items-center gap-[5px] text-xs font-medium before:content-[''] before:w-1.5 before:h-1.5 before:rounded-full before:bg-current before:[transform:translateY(-1px)]",
                      riskTone[k.level] || "text-muted-foreground",
                    )}
                  >
                    {t(("review.risk." + k.level) as never)}
                  </span>
                  <span>{k.what}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}

// Line is one thing that happened to a task: who did it, what, and when, with what more there is to read folded under
// it.
function Line({ icon, tone, who, children, when, more }: { icon: LucideIcon; tone?: Tone; who: string; children: ReactNode; when?: string; more?: ReactNode }) {
  const row = (
    <>
      <Tile icon={icon} tone={tone} size={22} />
      <span className="[&_b]:text-foreground [&_b]:font-medium">
        <b>{who}</b> {children}
      </span>
      <span className="flex text-muted-foreground">{more ? <ChevronRight size={13} /> : null}</span>
      <span className="text-muted-foreground text-xs tabular-nums">{when ? at(when) : ""}</span>
    </>
  );
  if (!more)
    return (
      <div className="grid [grid-template-columns:22px_minmax(0,_1fr)_14px_auto] items-center gap-2.5 min-h-8 mx-[-6px] my-0 px-1.5 py-[3px] rounded-md text-muted-foreground max-md:[grid-template-columns:22px_minmax(0,_1fr)_14px_auto] max-md:gap-2">
        {row}
      </div>
    );
  return (
    <details>
      <summary className="grid [grid-template-columns:22px_minmax(0,_1fr)_14px_auto] items-center gap-2.5 min-h-8 mx-[-6px] my-0 px-1.5 py-[3px] rounded-md text-muted-foreground max-md:[grid-template-columns:22px_minmax(0,_1fr)_14px_auto] max-md:gap-2">
        {row}
      </summary>
      <div className="mr-0 ml-8 mt-1 mb-2 px-3 py-2.5 rounded-[9px] bg-muted text-foreground wrap-anywhere max-md:ml-0">{more}</div>
    </details>
  );
}

// movedOn starts what kamar tells the agent of a task the user moved to another computer while it ran.
const movedOn = "Kamar: the user moved this task to another computer";

// Missing says which of the user's MCP servers chosen for tasks the computer that ran the agents does not have.
function Missing({ names }: { names: string[] }) {
  return (
    <span className="text-destructive-foreground">
      {" "}
      · {t("harness.missing")}: {names.join(", ")}
    </span>
  );
}

const ranAs = (agent: string) => (agent === "task" || agent === "trial" || agent === "reviewer" || agent === "confirm" ? t(`harness.${agent}`) : agent);

// Harness is what each agent of a round ran with: its model, effort, tools, what was denied it and its MCP servers.
function Harness({ runs }: { runs: HarnessRun[] }) {
  const list = (v?: string[]) => (v?.length ? v.join(", ") : t("harness.none"));
  return (
    <ul className="flex flex-col gap-2" data-harness>
      {runs.map((h, i) => (
        <li key={h.agent + i}>
          <div>
            <span className="font-medium">{ranAs(h.agent)}</span>
            <span className="text-muted-foreground"> · {[h.model, h.effort].filter(Boolean).join(" · ")}</span>
          </div>
          <div className="font-mono text-muted-foreground text-xs wrap-anywhere">
            {t("harness.tools")}: {list(h.tools?.map((tool) => (tool === "default" ? t("harness.default") : tool)))} · {t("harness.denied")}: {list(h.denied)} · {t("harness.mcp")}:{" "}
            {list(h.mcp)}
            {!!h.missing_mcp?.length && <Missing names={h.missing_mcp} />}
          </div>
        </li>
      ))}
    </ul>
  );
}

// Feed is who did what on a task and when: kamar, its agents, its reviewers and the user. The question the agent
// waits on is in Next, so here it says only that it asked.
function Feed({ task }: { task: TaskView }) {
  const rounds = task.rounds || [];
  const last = rounds[rounds.length - 1]?.number;
  const agent = t("activity.agent");
  const startedOn = (machine: string) => (machine && machine !== "server" ? t("act.startedOn", { name: machine }) : t("act.startedServer"));
  return (
    <div className="relative grid gap-[1px]">
      <Line icon={Plus} who="kamar" when={task.created}>
        {task.issue ? t("act.createdFrom", { issue: task.issue }) : t("act.created")}
      </Line>
      {task.started && (
        // task.started is its last start: a task gone on with started again, which its round says with its own time.
        <Line icon={Play} who="kamar" when={rounds[0]?.started || task.started}>
          {startedOn(rounds[0]?.machine || task.machine || "")}
        </Line>
      )}
      {task.setup && (
        <Line
          icon={Wrench}
          tone={task.setup.passed ? "gray" : "red"}
          who="kamar"
          more={
            task.setup.output && (
              <pre className="mt-2 max-h-80 overflow-auto rounded-lg bg-muted px-3 py-2 font-mono text-xs leading-normal whitespace-pre-wrap wrap-anywhere">
                {task.setup.output}
              </pre>
            )
          }
        >
          {task.setup.passed ? t("act.setupOK") : t("act.setupFailed")}
        </Line>
      )}
      {rounds.map((r, i) => {
        const before = rounds[i - 1]?.machine;
        const failed = r.gates?.filter((g) => !g.passed && !g.flaky) || [];
        const flaky = r.gates?.filter((g) => g.flaky) || [];
        const gates = !r.gates?.length
          ? ""
          : failed.length
            ? t("act.gatesFail", { name: failed.map((g) => g.name).join(", ") })
            : flaky.length
              ? t("act.gatesFlaky", { name: flaky.map((g) => g.name).join(", ") })
              : gatesOK(r.gates);
        const said = r.agent_said && withoutQuestion(r.verified ? withoutVerified(r.agent_said) : r.agent_said);
        const outputs = [...failed, ...flaky].filter((g) => g.output);
        const waiting = task.state === "waiting" && r.number === last;
        return (
          <div key={r.number}>
            {r.user_said?.startsWith(movedOn) && (
              <Line icon={MonitorUp} who="kamar" when={r.started}>
                {t("act.moved")}
              </Line>
            )}
            {r.user_said && !r.user_said.startsWith(movedOn) && (
              <Line icon={User} tone="blue" who={t("act.you")} when={r.started} more={<div className="whitespace-pre-wrap">{r.user_said}</div>}>
                {t("act.said")}
              </Line>
            )}
            {before && r.machine && r.machine !== before && (
              <Line icon={Play} who="kamar" when={r.started}>
                {startedOn(r.machine)}
              </Line>
            )}
            <Line
              icon={Bot}
              tone="yellow"
              who={agent}
              when={r.worked}
              more={
                (said || outputs.length > 0) && (
                  <>
                    {said && <Markdown text={said} />}
                    {outputs.map((g) => (
                      <div key={g.name}>
                        <div className="font-mono text-muted-foreground mx-0 mt-2 mb-1 text-xs">{g.name}</div>
                        <pre className="mt-2 max-h-80 overflow-auto rounded-lg bg-muted px-3 py-2 font-mono text-xs leading-normal whitespace-pre-wrap wrap-anywhere">
                          {g.output}
                        </pre>
                      </div>
                    ))}
                  </>
                )
              }
            >
              {roundText(task, r)}
              {gates && <span className={cn(failed.length ? "text-destructive-foreground" : "")}> · {gates}</span>}
              {r.committed_by_kamar && <span className="text-muted-foreground"> · {t("task.committedByKamar")}</span>}
              {r.cut && task.state !== "running" && task.state !== "stopping" && <span className="text-muted-foreground"> · {t("task.roundCut")}</span>}
            </Line>
            {!!r.harness?.length && (
              <Line icon={Wrench} who="kamar" when={r.worked} more={<Harness runs={r.harness} />}>
                {t("act.harness")}
                <span className="text-muted-foreground"> · {r.harness.map((h) => [ranAs(h.agent), h.model, h.effort].filter(Boolean).join(" ")).join(", ")}</span>
                {r.harness.some((h) => h.missing_mcp?.length) && <Missing names={[...new Set(r.harness.flatMap((h) => h.missing_mcp || []))]} />}
              </Line>
            )}
            {r.agent_asked && (
              <Line icon={MessageCircleQuestionMark} tone="accent" who={agent} when={r.worked} more={!waiting && <Markdown text={r.agent_asked} />}>
                {waiting ? t("act.asks") : t("act.asked")}
              </Line>
            )}
            {(r.tried || !!r.evidence?.length) && (
              <Line
                icon={MonitorCheck}
                tone="blue"
                who={agent}
                when={r.tried_at || r.worked}
                more={
                  (r.verified || r.evidence?.length || r.evidence_dropped?.length) && (
                    <>
                      {r.verified && <Markdown text={r.verified} />}
                      <Evidence task={task.id} round={r.number} tried={r.tried} files={r.evidence} dropped={r.evidence_dropped} flattened={r.evidence_flattened} />
                    </>
                  )
                }
              >
                {r.tried ? t("act.tried") : t("activity.evidence").toLocaleLowerCase()}
                {!!r.evidence?.length && <span className="text-muted-foreground"> · {tn("evidence.count", r.evidence.length)}</span>}
              </Line>
            )}
            {!!r.undone?.length && (
              <Line
                icon={ListChecks}
                tone="orange"
                who="kamar"
                when={r.ended}
                more={
                  <ul className="text-muted-foreground">
                    {r.undone.map((u) => (
                      <li key={u}>{u}</li>
                    ))}
                  </ul>
                }
              >
                {t("act.workBack", { n: r.number })}
              </Line>
            )}
            {!!r.unproven?.length && (
              <Line
                icon={ListChecks}
                tone="orange"
                who="kamar"
                when={r.ended}
                more={r.proofs && <Proofs task={task.id} round={r.number} proofs={r.proofs} unproven={r.unproven} files={r.evidence} />}
              >
                {t("act.proofsBack", { n: r.number })}
              </Line>
            )}
            {r.review && (
              <Line
                icon={ScanEye}
                tone={r.review.approved ? "green" : "orange"}
                who={t("review.reviewer")}
                when={r.review.at}
                more={
                  (r.review.summary || r.review.problem || r.review.findings?.length) && (
                    <>
                      {r.review.problem && <div className="mt-1.5 text-destructive-foreground">{r.review.problem}</div>}
                      {r.review.summary && <Markdown text={r.review.summary} />}
                      {!!r.review.findings?.length && <Findings findings={r.review.findings} task={task.id} round={r.number} actionable={false} running={false} />}
                    </>
                  )
                }
              >
                {t(r.review.problem ? "activity.noVerdict" : r.review.approved ? "activity.approved" : "activity.changesAsked")}
                {rounds.length > 1 && <span className="text-muted-foreground"> · {t("review.round", { n: r.number })}</span>}
              </Line>
            )}
          </div>
        );
      })}
      {task.ended && task.state !== "waiting" && (
        <Line icon={Flag} tone={task.state === "done" ? "green" : task.state === "cancelled" ? "gray" : "red"} who="kamar" when={task.ended}>
          {t("act.ended", { state: stateName(task.state).toLocaleLowerCase() })}
        </Line>
      )}
    </div>
  );
}

// Next is what to do with the task now, with its button: start it, stop it, answer its agent, open or merge its pull
// request, ask for changes, tell it how to go on or try it again.
function Next({ task, pull, activity, pr, facts }: { task: TaskView; pull?: Pull; activity?: Activity; pr?: PullView; facts: ReactNode }) {
  const [changes, setChanges] = useState(false);

  async function publish() {
    await act(() => api(`/tasks/${task.id}/publish`, {}), {
      change: onTasks([task.id], (x) => ({ ...x, publishing: true })),
      says: task.unpushed ? t("toast.pushedAgain") : task.machine ? t("toast.publishing", { machine: task.machine }) : t("toast.published"),
      sub: task.task,
    });
  }

  const retry = () => duplicateTask(task, true);

  // Asking for changes opens its box under the band, where it has the band's whole width.
  const askChanges = task.can_go_on && !changes && (
    <Button variant="outline" onClick={() => setChanges(true)}>
      {t("goOn.doneSend")}
    </Button>
  );
  const asked =
    task.can_go_on && changes ? (
      <Reply
        task={task}
        placeholder={t("goOn.donePlaceholder")}
        label={t("goOn.doneSend")}
        focus
        onCancel={() => setChanges(false)}
        onLeave={() => {
          setChanges(false);
          return () => setChanges(true);
        }}
      />
    ) : undefined;
  const band = { facts, below: asked };
  const cancel = (task.state === "waiting" || task.state === "needs_human") && (
    <Button variant="destructive-outline" onClick={() => stopTask(task)}>
      <Square size={12} /> {t("task.cancelWaiting")}
    </Button>
  );

  switch (task.state) {
    case "backlog":
      return <StartTask task={task} facts={facts} />;
    case "queued":
    case "running":
    case "stopping":
      return (
        <Band
          {...band}
          icon={task.state === "queued" ? Square : Bot}
          tone={task.state === "queued" ? undefined : "yellow"}
          title={task.state === "queued" ? t("task.next.queued") : t("task.next.running")}
          what={task.state === "stopping" ? stopText(task) : undefined}
        >
          <Button variant="destructive-outline" disabled={task.state === "stopping"} onClick={() => stopTask(task)}>
            <Square size={12} /> {task.state === "queued" ? t("task.cancel") : t("task.stop")}
          </Button>
        </Band>
      );
    case "waiting":
      return (
        <Band facts={facts} icon={MessageCircleQuestionMark} tone="accent" title={stateName(task.state)} below={<GoOn task={task} canGoOn={!!task.can_go_on} />}>
          {cancel}
        </Band>
      );
    case "done": {
      if (task.report_only)
        return (
          <Band
            {...band}
            icon={task.closed_failed ? CircleAlert : FileText}
            tone={task.closed_failed ? "orange" : "green"}
            title={t("task.next.report")}
            what={
              task.closed ? (
                <>
                  {t("task.next.reportClosed", { did: task.closed })}
                  {task.closed_failed && <span className="text-warning-foreground"> {t("task.next.reportClosedFailed", { why: task.closed_failed })}</span>}
                </>
              ) : task.issues ? (
                tn("task.next.reportIssues", task.issues.length)
              ) : (
                t("task.next.reportWhat")
              )
            }
          >
            {!!(task.report || task.unpublished?.length || task.issues?.length) && (
              <Button onClick={showReport}>
                <FileText size={13} /> {t("task.next.seeReport")}
              </Button>
            )}
            {askChanges}
          </Band>
        );
      if (!pull)
        return (
          <Band {...band} icon={Upload} title={task.publishing ? t("task.next.publishing", { machine: task.machine || "" }) : t("task.next.publish")}>
            <Button disabled={task.publishing} onClick={publish}>
              <Upload size={13} /> {t("task.publish")}
            </Button>
            {askChanges}
          </Band>
        );
      const state = pr?.state || task.pr_state || "open";
      if (state === "merged")
        return (
          <Band {...band} icon={GitMerge} tone="purple" title={t("task.next.merged", { n: pull.number })} what={pr?.merged_alone ? t("undo.alone") : t("task.next.nothingLeft")}>
            {pr?.merged_alone && <Undo path={pull.path} revertedBy={pr.reverted_by} />}
          </Band>
        );
      if (state === "closed")
        return (
          <Band {...band} icon={GitPullRequestClosed} title={t("task.next.closed", { n: pull.number })}>
            {askChanges}
          </Band>
        );
      return (
        <Band
          {...band}
          icon={GitPullRequest}
          tone="green"
          title={state === "draft" ? t("task.next.readyPR", { n: pull.number }) : t("task.next.merge", { n: pull.number })}
          what={state === "draft" ? t("task.next.readyWhat") : t("task.next.mergeWhat")}
        >
          {askChanges}
          {activity && pr ? (
            <PullActions path={pull.path} a={activity} base={pr.base} />
          ) : (
            <a className={buttonVariants({})} {...link(pull.path)}>
              <GitPullRequest size={13} /> {t("task.next.openPR")}
            </a>
          )}
        </Band>
      );
    }
    default: {
      const why = sentence(stopText(task) || whyText(task.why));
      const icon = task.state === "cancelled" ? CircleX : task.state === "not_done" ? CircleMinus : RotateCcw;
      const tone = task.state === "cancelled" ? "gray" : "red";
      // A task that needs a person only because kamar could not push its branch has it pushed again, and is done
      // again when it was.
      const again = task.unpushed ? (
        <Button disabled={task.publishing} onClick={publish}>
          <Upload size={13} /> {t("task.pushAgain")}
        </Button>
      ) : (
        <Button onClick={retry}>
          <RotateCcw size={13} /> {t("task.retry")}
        </Button>
      );
      const againWhat = task.unpushed ? t("task.next.pushAgainWhat") : t("task.next.retryWhat");
      if (task.can_go_on)
        return (
          <Band facts={facts} icon={icon} tone={tone} title={stateName(task.state)} what={task.unpushed ? againWhat : undefined} below={<GoOn task={task} why={why} />}>
            {cancel}
            {task.unpushed && again}
          </Band>
        );
      // Its agent cannot go on, but the options of kamar's stop that do not reach it still can be picked.
      if (task.decision && task.state === "needs_human")
        return (
          <Band facts={facts} icon={icon} tone={tone} title={stateName(task.state)} what={againWhat} below={<GoOn task={task} why={why} canGoOn={false} />}>
            {cancel}
            {again}
          </Band>
        );
      return (
        <Band
          facts={facts}
          icon={icon}
          tone={tone}
          title={stateName(task.state)}
          what={
            <>
              {why && <span className="text-foreground">{why} </span>}
              <span className="text-muted-foreground">{againWhat}</span>
            </>
          }
        >
          {cancel}
          {again}
        </Band>
      );
    }
  }
}

// The icon of a band takes the color of where its task is.
const bandTone: Record<Tone, string> = {
  gray: "[&_svg]:text-muted-foreground",
  accent: "[&_svg]:text-warning-foreground",
  green: "[&_svg]:text-success-foreground",
  orange: "[&_svg]:text-warning-foreground",
  red: "[&_svg]:text-destructive-foreground",
  yellow: "[&_svg]:text-warning-foreground",
  blue: "[&_svg]:text-info-foreground",
  purple: "[&_svg]:text-merged-foreground",
};

// Band is the decision of a task's page, across its whole width: where the task is and what that means, with the facts
// that bear on it, and on its right what to do; what needs more room, like answering its agent, goes under it.
function Band({
  icon: Icon,
  tone,
  title,
  what,
  facts,
  below,
  children,
}: {
  icon: LucideIcon;
  tone?: Tone;
  title: string;
  what?: ReactNode;
  facts?: ReactNode;
  below?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <section className="px-4 py-3.5 rounded-xl bg-popover border mb-7.5" aria-label={t("pull.next")}>
      <div className="flex items-center gap-5 max-md:flex-col max-md:items-stretch max-md:gap-3">
        <div className="flex-1 min-w-0">
          <div
            className={cn(
              "flex items-center gap-2 text-foreground text-base font-medium leading-[1.35] [&_svg]:flex-none [&_svg]:text-muted-foreground" + (tone ? " " + bandTone[tone] : ""),
            )}
          >
            <Icon size={16} /> <span>{title}</span>
          </div>
          {what && <div className="mr-0 ml-6 mt-[3px] mb-0 text-muted-foreground leading-normal wrap-anywhere">{what}</div>}
          {facts}
        </div>
        {children && <div className="flex flex-none flex-wrap items-center justify-end gap-2 max-w-[60%] max-md:justify-start max-md:max-w-none">{children}</div>}
      </div>
      {below && <div className="mt-3.5 pt-3.5 border-t">{below}</div>}
    </section>
  );
}

// Where says what runs a task: kamar's server, one of the user's computers or any of them, what a queued one waits for
// there, and where its next round runs once the user moved it, with the button to change it.
function Where({ task }: { task: TaskView }) {
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: places } = useData<Place[]>("/machines/places");
  const machine = task.machine || "";
  const m = machines?.find((x) => x.name === machine);
  const place = places?.find((p) => p.name === (machine || "server"));
  const names = place?.names;
  const waits =
    task.state !== "queued"
      ? ""
      : machine === anyMachine
        ? t("where.waitingForAny")
        : names && !names.includes(task.repo)
          ? t("where.notItsRepo", { name: placeName(machine) })
          : m && !m.online
            ? t("where.waitingFor", { name: machine })
            : place?.stays && task.worked_on && task.worked_on !== machine
              ? t("where.tooOld", { name: machine })
              : "";
  const next = task.next_machine && t(task.moving ? "where.moving" : "where.next", { name: placeName(task.next_machine) });
  return (
    <span className="inline-flex flex-wrap items-center gap-1">
      <span className="text-muted-foreground">
        <PlaceIcon machine={machine} size={13} />
      </span>
      <span className={machine ? "font-medium text-foreground" : ""}>{placeName(machine)}</span>
      {(next || waits) && <span className="text-muted-foreground"> · {next || waits}</span>}
      {movable(task) && !!machines?.length && (
        <Button variant="ghost-muted" size="sm" onClick={() => moveTask(task)}>
          {t("move.change")}
        </Button>
      )}
    </span>
  );
}

// nextOf is what a task of the backlog waits for: its turn, the user's OK to what a scheduled task or a guard made, or
// the user.
function nextOf(task: TaskView): string {
  if (task.start === "auto") return t("task.next.backlogAuto");
  if (task.start !== "ask") return t("task.next.backlog");
  const from = (task.scheduled || task.guard)?.name;
  return from ? t("task.next.backlogAsk.from", { name: from }) : t("task.next.backlogAsk");
}

// StartTask is the next step of a task in the backlog: start it, on kamar's server or on one of the user's computers,
// or drop it.
function StartTask({ task, facts }: { task: TaskView; facts: ReactNode }) {
  const { data: machines } = useData<Machine[]>("/machines");
  const home = useHome(task.repo);
  const [where, setWhere] = useState<string>();
  const machine = where ?? task.machine ?? (task.placed ? "" : home);
  const start = () => startTask(task, machine || "server");
  return (
    <Band
      icon={Circle}
      title={nextOf(task)}
      what={
        <div className="flex flex-wrap gap-[5px] m-0">
          <StartChips task={task} />
        </div>
      }
      facts={facts}
    >
      <Button variant="ghost-muted" onClick={() => stopTask(task)}>
        {t("task.drop")}
      </Button>
      <Button variant="outline" onClick={() => openStart(task)}>
        <Zap size={13} /> {t("start.open")}
      </Button>
      {machines && machines.length > 0 && (
        <div className="min-w-44">
          <MachinePicker value={machine} onChange={setWhere} repo={task.repo} />
        </div>
      )}
      <Button onClick={start}>
        <Play size={13} /> {t("task.start")}
      </Button>
    </Band>
  );
}

// withoutVerified is an agent's summary without its "Verified:" line, which the activity shows on its own.
function withoutVerified(text: string): string {
  return text
    .split("\n")
    .filter((line) => !/^\s*[-*•>]*\s*[*_]*\s*(verified|verificado)[^:\n]{0,40}:/i.test(line))
    .join("\n")
    .trim();
}

// withoutQuestion is what an agent said without the question it asked the user, which the page shows in Next or in
// its own line of the activity.
function withoutQuestion(text: string): string {
  const at = text.indexOf("QUESTION FOR THE USER");
  return (at < 0 ? text : text.slice(0, at)).trim();
}

function sentence(text: string): string {
  return text.charAt(0).toLocaleUpperCase() + text.slice(1);
}
