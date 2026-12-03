import {
  Bot,
  ChevronRight,
  Circle,
  CircleAlert,
  CircleCheck,
  CircleMinus,
  CircleX,
  Cloud,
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
  Monitor,
  MonitorCheck,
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
import { api, changed, useData, type Finding, type LearnedNote, type Machine, type PullView, type Risk, type Round, type TaskView } from "../api";
import { TaskChanges } from "../components/Changes";
import { Chip, type Tone } from "../components/Chip";
import { DoneWhen } from "../components/DoneWhen";
import { Evidence } from "../components/Evidence";
import { Findings } from "../components/Findings";
import { Clamp } from "../components/Fold";
import { GoOn, Reply } from "../components/GoOn";
import { LearnedNotes } from "../components/Learned";
import { MachinePicker } from "../components/MachinePicker";
import { Markdown } from "../components/Markdown";
import { copyLink, Menu } from "../components/Menu";
import { Proofs } from "../components/Proofs";
import { checkState, PullActions, type Activity } from "../components/PullActivity";
import { Runs } from "../components/Runs";
import { stateName, StatusIcon } from "../components/Status";
import { useTick } from "../components/TaskRow";
import { Tile } from "../components/Tile";
import { later, toast } from "../components/Toast";
import { stopTask } from "../components/StopTask";
import { openStart, StartChips } from "../components/StartPanel";
import { Topbar } from "../components/Topbar";
import { Undo } from "../components/Undo";
import { WorkDone } from "../components/WorkDone";
import { ago, at, clock, lasted, shortRepo, stopText, usd, whyText } from "../format";
import { proofCount, proven } from "../fold";
import { t, tn } from "../i18n";
import { link, navigate, query } from "../router";
import { tabOf, taskPath, type TaskTab } from "../tasktab";

// The session uses the chat's thread, loaded apart as the chat is, so as not to weigh on the rest of the web.
const TaskSession = lazy(() => import("../components/TaskSession"));

function counts(changes?: string): [number, number] | undefined {
  if (!changes) return undefined;
  const add = /(\d+) insertion/.exec(changes);
  const del = /(\d+) deletion/.exec(changes);
  return [add ? +add[1] : 0, del ? +del[1] : 0];
}

// Pull is where a task's pull request is: its repository and number, and its page in kamar.
interface Pull {
  repo: string;
  number: string;
  path: string;
}

function pullOf(url?: string): Pull | undefined {
  const m = url ? /github\.com\/([^/]+)\/([^/]+)\/pull\/(\d+)/.exec(url) : null;
  return m ? { repo: m[1] + "/" + m[2], number: m[3], path: `/pulls/${m[1]}/${m[2]}/${m[3]}` } : undefined;
}

const ended = (task: TaskView) => ["done", "not_done", "needs_human", "failed", "cancelled"].includes(task.state);

export function Task({ id }: { id: string }) {
  const { data: task, error } = useData<TaskView>("/tasks/" + id);
  const pull = pullOf(task?.pr);
  const { data: pr } = useData<PullView>(pull ? pull.path : null);
  const { data: activity, error: activityError } = useData<Activity>(pull ? pull.path + "/activity" : null);
  const [editing, setEditing] = useState<string>();
  const wide = useWide();
  const tab = tabOf(query("tab"), query("part"));
  const running = task?.state === "running" || task?.state === "stopping";
  useTick(!!running);

  async function duplicate(start: boolean) {
    try {
      const out = await api<{ id: string }>(`/tasks/${task!.id}/duplicate`, { start });
      changed();
      toast(start ? t("task.retried") : t("task.duplicated"), { open: () => navigate("/tasks/" + out.id) });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }

  async function saveText() {
    try {
      await api(`/tasks/${task!.id}/edit`, { text: editing });
      setEditing(undefined);
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }

  const crumbs = [{ to: "/tasks", label: t("nav.tasks") }, ...(task ? [shortRepo(task.repo)] : []), task?.issue || task?.id || id];
  if (error)
    return (
      <>
        <Topbar crumbs={crumbs} back="/tasks" />
        <div className="error" style={{ margin: 18 }}>
          {t("common.error", { why: error })}
        </div>
      </>
    );
  if (!task) return <Topbar crumbs={crumbs} back="/tasks" />;
  const removable = task.state !== "queued" && task.state !== "running" && task.state !== "waiting" && task.state !== "stopping";
  const menu = (
    <Menu label={t("task.actions")} icon={<MoreHorizontal size={15} />}>
      {(close) => (
        <>
          {task.state === "backlog" && (
            <button
              role="menuitem"
              onClick={() => {
                close();
                setEditing(task.asked);
              }}
            >
              <Pencil size={13} /> {t("task.edit")}
            </button>
          )}
          {ended(task) && (
            <button
              role="menuitem"
              onClick={() => {
                close();
                duplicate(true);
              }}
            >
              <RotateCcw size={13} /> {t("task.retry")}
            </button>
          )}
          <button
            role="menuitem"
            onClick={() => {
              close();
              duplicate(false);
            }}
          >
            <Copy size={13} /> {t("task.duplicate")}
          </button>
          <button
            role="menuitem"
            onClick={() => {
              close();
              copyLink("/tasks/" + task.id, () => toast(t("common.linkCopied")));
            }}
          >
            <Link2 size={13} /> {t("common.copyLink")}
          </button>
          {removable && (
            <button
              role="menuitem"
              className="danger"
              onClick={() => {
                close();
                later(t("task.deleting", { id: task.id }), async () => {
                  await api(`/tasks/${task.id}/delete`, {});
                  changed();
                  navigate("/tasks", true);
                });
              }}
            >
              <Trash2 size={13} /> {t("task.delete")}
            </button>
          )}
        </>
      )}
    </Menu>
  );
  const bar = (
    <Topbar crumbs={crumbs} back="/tasks">
      {menu}
    </Topbar>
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
  // On a wide screen the properties go beside the page, as a pull request's; narrower, under the title.
  const side = wide ? <TaskProps task={task} pull={pull} open={open} session={tab === "session"} /> : null;
  const laid = (page: ReactNode, fill = false) =>
    side ? (
      <div className={"tk-layout" + (fill ? " fill" : "")}>
        {page}
        {side}
      </div>
    ) : (
      page
    );
  const top = (
    <div className="tk-top">
      {!wide && <Head task={task} />}
      <h1>{task.task}</h1>
      {!wide && <Meta task={task} pull={pull} />}
      <Next task={task} pull={pull} activity={activity} pr={pr} facts={facts} />
      {!fresh && <Tabs task={task} tab={tab} proved={proved} tried={tried} open={open?.findings.length || 0} />}
    </div>
  );
  const asks =
    editing !== undefined ? (
      <div className="task-edit">
        <textarea className="input mono" rows={14} value={editing} onChange={(e) => setEditing(e.target.value)} autoFocus />
        <div className="task-edit-foot">
          <button className="btn quiet" onClick={() => setEditing(undefined)}>
            {t("common.cancel")}
          </button>
          <button className="btn primary" disabled={!editing.trim() || editing === task.asked} onClick={saveText}>
            {t("settings.save")}
          </button>
        </div>
      </div>
    ) : (
      <Asks task={task} withoutDoneWhen={!!proved} withoutToDo={!!worked} />
    );
  if (fresh)
    return (
      <>
        {bar}
        {laid(
          <div className="scroll">
            <div className="tk-page">
              {top}
              <div className="tk-body">{asks}</div>
            </div>
          </div>,
        )}
      </>
    );
  // The changes and the session fill the page below its top, and scroll on their own.
  if (tab === "changes" || tab === "session")
    return (
      <>
        {bar}
        {laid(
          <Fill>
            <div className="tk-page tk-fill">{top}</div>
            {tab === "changes" ? (
              <TaskChanges id={task.id} repo={pull?.repo} state={task.state} canGoOn={task.can_go_on} />
            ) : (
              <div className="tk-sessionpage">
                <Suspense fallback={null}>
                  <TaskSession task={task} />
                </Suspense>
                {!wide && <SessionSide task={task} />}
              </div>
            )}
          </Fill>,
          true,
        )}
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
            <section className="tk-section">
              <div className="block-title">{t("done.evidence")}</div>
              <Evidence task={task.id} round={tried.number} tried={tried.tried} files={tried.evidence} dropped={tried.evidence_dropped} flattened={tried.evidence_flattened} />
            </section>
          )}
          {!proved && !tried && <p className="faint tk-none">{t("task.part.noProofs")}</p>}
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
            <p className="faint tk-none">{t("task.part.noReview")}</p>
          )}
          <GateList task={task} />
        </>
      );
      break;
    case "rounds":
      body = <Feed task={task} />;
      break;
    default:
      body = <Summary task={task} pr={pr} proved={proved} tried={tried} reviewed={reviewed} open={open} asks={asks} pending={!wide} />;
  }
  return (
    <>
      {bar}
      {laid(
        <div className="scroll">
          <div className="tk-page">
            {top}
            <div className={"tk-body" + (tab === "summary" ? " wide" : "")} role="tabpanel">
              {body}
            </div>
          </div>
        </div>,
      )}
    </>
  );
}

const wideScreen = "(min-width: 1101px)";

// useWide says whether the screen has room for a task's properties beside its page, and follows it as it changes.
function useWide(): boolean {
  const [wide, setWide] = useState(() => window.matchMedia(wideScreen).matches);
  useEffect(() => {
    const m = window.matchMedia(wideScreen);
    const on = () => setWide(m.matches);
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  return wide;
}

function Prop({ label, children }: { label: string; children: ReactNode }) {
  return (
    <dl className="prop">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </dl>
  );
}

// TaskProps are a task's properties beside its page, as a pull request's: where it is, what it works on and what runs
// it, its pull request and what it took; then what waits on the user, and beside its session what its runs cost and how
// to go on with it.
function TaskProps({ task, pull, open, session }: { task: TaskView; pull?: Pull; open?: Open; session: boolean }) {
  const rounds = task.rounds?.length || 0;
  const first = task.state === "done" && rounds === 1 && !!task.rounds![0].review?.approved;
  const plan = task.state === "running" && task.plan_until ? t("tasks.planWait", { at: at(task.plan_until) }) : "";
  const span = task.started && task.ended ? lasted(task.started, task.ended) : task.started && task.state === "running" ? clock(task.started) : "";
  const time = span === "0 s" ? "" : span;
  const waiting = (task.notes || []).filter((n) => n.outcome === "waiting");
  return (
    <aside className="props tk-props">
      <div className="block">
        <h4>{t("task.properties")}</h4>
        <Prop label={t("prop.status")}>
          <StatusIcon state={task.state} /> <span className="strong">{stateName(task.state)}</span>
        </Prop>
        {plan && <p className="tk-props-note">{plan}</p>}
        <Prop label={t("prop.repo")}>{task.repo}</Prop>
        {task.issue && (
          <Prop label={t("prop.issue")}>
            <span className="strong">{task.issue}</span>
          </Prop>
        )}
        {task.branch && (
          <Prop label={t("prop.branch")}>
            <span className="mono">
              {task.branch}
              {task.base && " → " + task.base}
            </span>
          </Prop>
        )}
        <Prop label={t("prop.machine")}>
          <Where task={task} />
        </Prop>
        {pull && (
          <Prop label={t("prop.pull")}>
            <a className="link inline" {...link(pull.path)}>
              <GitPullRequest size={13} /> #{pull.number}
            </a>
            <a className="faint inline" href={task.pr} target="_blank" rel="noreferrer" title="GitHub" aria-label="GitHub">
              <ExternalLink size={12} />
            </a>
          </Prop>
        )}
        {first && (
          <Prop label={t("task.tab.reviewer")}>
            <CircleCheck size={13} className="tk-ok" /> {t("task.firstPass")}
          </Prop>
        )}
        {rounds > 0 && (
          <Prop label={t("task.rounds")}>
            <span className="num">{rounds}</span>
          </Prop>
        )}
        {time && (
          <Prop label={t("prop.took")}>
            <span className="num">{time}</span>
          </Prop>
        )}
        {task.cost && (
          <Prop label={t("prop.cost")}>
            <span className="num">{usd(task.cost.usd)}</span>
          </Prop>
        )}
        <Prop label={t("prop.created")}>{ago(task.created)}</Prop>
        {task.ended && <Prop label={t("prop.ended")}>{ago(task.ended)}</Prop>}
      </div>
      {(open || waiting.length > 0) && (
        <div className="block">
          <h4>{t("task.sum.pending")}</h4>
          <Pending task={task} open={open} waiting={waiting} />
        </div>
      )}
      {session && <SessionParts task={task} />}
    </aside>
  );
}

// Pending is what waits on the user in a task: the reviewer's findings they can still send back to its agent, and the
// notes it learned that wait for them in the brain.
function Pending({ task, open, waiting }: { task: TaskView; open?: Open; waiting: LearnedNote[] }) {
  return (
    <>
      {open && (
        <div className="tk-pend">
          <div className="tk-pend-head">{tn("task.fact.findingsN", open.findings.length)}</div>
          <div className="tk-findings">
            <Findings findings={open.findings} task={task.id} round={open.round.number} actionable running={task.state === "running"} />
          </div>
        </div>
      )}
      {waiting.length > 0 && (
        <div className="tk-pend">
          <div className="tk-pend-head">
            {tn("task.sum.notesWaitN", waiting.length)}
            <a className="link tk-pend-link" {...link("/memory/waiting")}>
              {t("task.sum.notesReview")}
            </a>
          </div>
          <LearnedNotes notes={waiting} />
        </div>
      )}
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
    <div ref={box} className="tk-fillpage">
      {children}
    </div>
  );
}

// Open are the findings of the last round's reviewer that the user can still send back to the agent: to fix, or as not
// real.
interface Open {
  round: Round;
  findings: Finding[];
}

function openFindings(task: TaskView): Open | undefined {
  const rounds = task.rounds || [];
  const r = rounds[rounds.length - 1];
  if (!r?.review?.findings?.length || !(task.can_go_on || task.state === "running")) return undefined;
  return { round: r, findings: r.review.findings };
}

// Meta is the line under a task's title: its repository, its branch, the computer that runs it, its pull request, and
// its rounds, how long it took and what it cost.
function Meta({ task, pull }: { task: TaskView; pull?: Pull }) {
  const rounds = task.rounds?.length || 0;
  const span = task.started && task.ended ? lasted(task.started, task.ended) : task.started && task.state === "running" ? clock(task.started) : "";
  const time = span === "0 s" ? "" : span;
  const spent = [rounds ? tn("task.roundsN", rounds) : "", time, task.cost ? usd(task.cost.usd) : ""].filter(Boolean).join(" · ");
  return (
    <div className="tk-where">
      <span className="tk-where-item strong">{task.repo}</span>
      {task.branch && (
        <span className="tk-where-item mono tk-branch" title={task.base ? task.branch + " → " + task.base : task.branch}>
          <GitBranch size={12} className="faint" /> {task.branch}
          {task.base && <span className="faint"> → {task.base}</span>}
        </span>
      )}
      <span className="tk-where-item">
        <Where task={task} />
      </span>
      {pull && (
        <span className="tk-where-item">
          <a className="link inline" {...link(pull.path)}>
            <GitPullRequest size={12} /> #{pull.number}
          </a>
          <a className="faint inline" href={task.pr} target="_blank" rel="noreferrer" title="GitHub">
            <ExternalLink size={11} />
          </a>
        </span>
      )}
      {spent && <span className="tk-where-item num">{spent}</span>}
    </div>
  );
}

// Facts are the line of the decision band under what to do: how many points of when it is done have their proof, how
// many gates passed, the findings not resolved and the pull request's CI, those there are.
function Facts({ task, proved, open, pull, activity, activityError }: { task: TaskView; proved?: Round; open?: Open; pull?: Pull; activity?: Activity; activityError: boolean }) {
  const out: { key: string; text: string; tone?: string }[] = [];
  if (proved) {
    const [n, of] = proofCount(proved);
    out.push({ key: "proofs", text: t("task.fact.proofs", { n, of }), tone: n === of ? "tk-good" : "tk-bad" });
  }
  const gates = [...(task.rounds || [])].reverse().find((r) => r.gates?.length)?.gates;
  if (gates) {
    const passed = gates.filter((g) => g.passed || g.flaky).length;
    out.push({ key: "gates", text: t("task.fact.gates", { n: passed, of: gates.length }), tone: passed === gates.length ? "tk-good" : "tk-bad" });
  }
  if (open) out.push({ key: "findings", text: tn("task.fact.findingsN", open.findings.length), tone: "tk-warn-text" });
  if (pull && activity && !activity.checks_forbidden && activity.checks.length) {
    const states = activity.checks.map(checkState);
    const fail = states.filter((s) => s === "fail").length;
    const going = states.filter((s) => s === "running").length;
    const ok = states.filter((s) => s === "ok" || s === "skip").length;
    out.push(
      fail
        ? { key: "ci", text: t("task.fact.ciFail", { n: fail, of: states.length }), tone: "tk-bad" }
        : going
          ? { key: "ci", text: t("task.fact.ciRunning", { n: going }) }
          : { key: "ci", text: t("task.fact.ci", { n: ok, of: states.length }), tone: "tk-good" },
    );
  } else if (pull && (activityError || activity?.checks_forbidden)) out.push({ key: "ci", text: t("task.fact.ciUnread") });
  if (!out.length) return null;
  return (
    <div className="tk-facts num">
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
          <span className="tk-diff">
            <span className="add">+{diff[0]}</span> <span className="del">−{diff[1]}</span>
          </span>
        ) : undefined,
    },
    { id: "session", label: t("task.tab.session"), n: running ? <Loader size={11} className="spin" aria-label={t("task.next.running")} /> : undefined },
  ];
  return (
    <div className="tk-tabs" role="tablist" aria-label={t("task.tab.label")}>
      {items.map((x) => (
        <a
          key={x.id}
          ref={tab === x.id ? inView : undefined}
          role="tab"
          aria-selected={tab === x.id}
          className={"tk-tab" + (tab === x.id ? " on" : "")}
          {...tabLink(task.id, x.id)}
        >
          {x.label}
          {x.n !== undefined && <span className="tk-tab-n num">{x.n}</span>}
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

// Summary is a task at a glance: what it did, what its agent said in the last round and the points of when it is done
// with their proofs, and beside them what waits for the user.
function Summary({
  task,
  pr,
  proved,
  tried,
  reviewed,
  open,
  asks,
  pending,
}: {
  task: TaskView;
  pr?: PullView;
  proved?: Round;
  tried?: Round;
  reviewed?: Round;
  open?: Open;
  asks: ReactNode;
  pending: boolean;
}) {
  const rounds = task.rounds || [];
  const did = pr?.brief?.summary || reviewed?.review?.summary;
  const lastRound = rounds[rounds.length - 1];
  const said = lastRound?.agent_said && withoutQuestion(lastRound.verified ? withoutVerified(lastRound.agent_said) : lastRound.agent_said);
  const waiting = (task.notes || []).filter((n) => n.outcome === "waiting");
  const empty = !did && !said && !proved && !tried && !task.report_only;
  return (
    <div className={"tk-sum" + (pending ? "" : " alone")}>
      <div className="tk-sum-main">
        {task.report_only && <Written task={task} />}
        {did && (
          <section className="tk-sum-block">
            <h2 className="tk-sum-title">{t("task.sum.did")}</h2>
            <div className="description">
              <Clamp lines={8}>
                <Markdown text={did} />
              </Clamp>
            </div>
          </section>
        )}
        {said && (
          <section className="tk-sum-block">
            <h2 className="tk-sum-title">
              {t("task.sum.lastRound")}
              {rounds.length > 1 && <span className="faint tk-sum-n">{t("review.round", { n: lastRound.number })}</span>}
            </h2>
            <div className="description tk-sum-said">
              <Clamp lines={6}>
                <Markdown text={said} />
              </Clamp>
            </div>
          </section>
        )}
        {proved && <Points task={task} round={proved} />}
        {!proved && tried && (
          <section className="tk-sum-block">
            <h2 className="tk-sum-title">{t("done.evidence")}</h2>
            <div className="tk-box tk-points">
              <a className="tk-pt" {...tabLink(task.id, "proofs")}>
                <FileText size={15} className="faint" />
                <span className="tk-pt-text">{tn("evidence.count", tried.evidence!.length)}</span>
                <span className="tk-pt-files faint num">{t("review.round", { n: tried.number })}</span>
                <ChevronRight size={13} className="faint" />
              </a>
            </div>
          </section>
        )}
        {/* A task with nothing done yet shows what it asks, so that the page says what it is about. */}
        {empty && (
          <>
            <p className="faint tk-sum-none">{t("task.sum.none")}</p>
            {asks}
          </>
        )}
      </div>
      {pending && (
        <aside className={"tk-sum-side" + (!open && !waiting.length ? " none" : "")}>
          <h2 className="tk-sum-title">{t("task.sum.pending")}</h2>
          <Pending task={task} open={open} waiting={waiting} />
          {!open && !waiting.length && <p className="faint tk-pend-none">{t("task.sum.nothing")}</p>}
        </aside>
      )}
    </div>
  );
}

// Points is the short list of when the task is done: each point with whether it has its proof and how many files prove
// it, which leads to the tab of proofs.
function Points({ task, round }: { task: TaskView; round: Round }) {
  const kept = new Map((round.evidence || []).map((f) => [f.name, f]));
  const [n, of] = proofCount(round);
  return (
    <section className="tk-sum-block">
      <h2 className="tk-sum-title">
        {t("done.title")}
        <span className={"tk-count" + (n === of ? " ok" : "")}>{t("done.proven", { n, of })}</span>
      </h2>
      <div className="tk-box tk-points">
        {(round.proofs || []).map((p, i) => {
          const ok = proven(p, kept);
          return (
            <a key={i} className="tk-pt" {...tabLink(task.id, "proofs")}>
              {ok ? (
                <CircleCheck size={15} className="tk-ok" />
              ) : p.not_done || p.files?.length ? (
                <CircleAlert size={15} className="tk-warn" />
              ) : (
                <Circle size={15} className="faint" />
              )}
              <span className="tk-pt-text">{p.point}</span>
              <span className="tk-pt-files faint num">{p.files?.length ? tn("task.sum.filesN", p.files.length) : t("task.sum.noFiles")}</span>
              <ChevronRight size={13} className="faint" />
            </a>
          );
        })}
      </div>
    </section>
  );
}

// SessionSide is what goes with a task's session: what its runs cost, how to go on with it in Claude Code and the
// notes it learned. Beside the session on a wide screen; on a phone, behind a button over it, open from the start when
// an old link to the part "more" brought the user here.
function SessionSide({ task }: { task: TaskView }) {
  const [open, setOpen] = useState(() => query("part") === "mas");
  if (!task.cost && !task.resume && !task.notes?.length) return null;
  return (
    <>
      <button className="tk-session-toggle" aria-expanded={open} aria-controls="tk-session-side" onClick={() => setOpen(!open)}>
        <span>{t("task.sessionSide")}</span>
        {task.cost && <span className="faint num">{usd(task.cost.usd)}</span>}
        <ChevronRight size={13} className="faint tk-session-chev" />
      </button>
      <aside id="tk-session-side" className={"tk-session-side" + (open ? " open" : "")}>
        <SessionParts task={task} />
      </aside>
    </>
  );
}

// SessionParts are what goes with a task's session: what its runs cost, how to go on with it and the notes it learned.
function SessionParts({ task }: { task: TaskView }) {
  return (
    <>
      {task.cost && (
        <section className="tk-section">
          <div className="block-title">{t("runs.title")}</div>
          <Runs cost={task.cost} />
        </section>
      )}
      {task.resume && <Resume task={task} />}
      {task.notes && task.notes.length > 0 && (
        <section className="tk-section">
          <div className="block-title">{t("learned.title")}</div>
          <LearnedNotes notes={task.notes} />
        </section>
      )}
    </>
  );
}

// Written is the report a task that ends with one left: what it says, the files its agent changed all the same, which
// kamar did not publish, and the issues of Linear it proposes, which wait in the Inbox.
function Written({ task }: { task: TaskView }) {
  if (!task.report && !task.unpublished?.length && !task.issues?.length) return null;
  return (
    <section className="tk-section tk-report">
      <div className="block-title">{t("report.title")}</div>
      {task.unpublished && task.unpublished.length > 0 && (
        <div className="tk-report-left">
          <b>{t("report.unpublished")}</b> <span className="mono">{task.unpublished.join(", ")}</span>
        </div>
      )}
      {task.report ? (
        <div className="description">
          <Markdown text={task.report} />
        </div>
      ) : (
        <p className="faint tk-none">{t("report.none")}</p>
      )}
      {task.issues && task.issues.length > 0 && (
        <>
          <div className="block-title">{tn("report.issuesN", task.issues.length)}</div>
          <ul className="tk-report-issues">
            {task.issues.map((d, i) => (
              <li key={i}>
                <span className="strong">{d.title}</span>
                {(d.team || d.labels?.length) && <span className="faint"> · {[d.team, ...(d.labels || [])].filter(Boolean).join(" · ")}</span>}
              </li>
            ))}
          </ul>
          <a className="link" {...link("/")}>
            {t("report.issuesWait")}
          </a>
        </>
      )}
    </section>
  );
}

// verdictText is what the reviewer made of the task's change, or of its report when it ends with one.
function verdictText(task: TaskView, approved: boolean, minors: number): string {
  if (!approved) return t("activity.changesAsked");
  if (task.report_only) return minors ? tn("review.reportMinors", minors) : t("review.reportClean");
  return minors ? tn("review.minors", minors) : t("review.clean");
}

// Resume is how to go on with the task's session in Claude Code, and where.
function Resume({ task }: { task: TaskView }) {
  return (
    <section className="tk-section">
      <div className="block-title">{t("task.resume")}</div>
      <div className="resume">
        <code className="mono">{task.resume}</code>
        <button
          className="icon-btn"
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
        </button>
      </div>
      <div className="faint resume-on">{task.resume_on === "server" ? t("task.resumeOnServer") : t("task.resumeOn", { machine: task.resume_on || "" })}</div>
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
    <section className="tk-section">
      <div className="block-title">
        {t("task.gates")}
        {ran && (task.rounds?.length || 0) > 1 && <span className="n">{t("review.round", { n: ran.number })}</span>}
      </div>
      <div className="tk-box tk-gates">
        {ran
          ? ran.gates!.map((g) => {
              const head = (
                <>
                  {g.skipped ? (
                    <CircleMinus size={15} className="faint" />
                  ) : g.passed ? (
                    <CircleCheck size={15} className={g.flaky ? "tk-warn" : "tk-ok"} />
                  ) : (
                    <CircleX size={15} className="tk-bad" />
                  )}
                  <span className="mono tk-gate-what">{g.name}</span>
                  <span className={"tk-gate-state " + (g.passed ? "faint" : "tk-bad")}>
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
                <details key={g.name} className="tk-gate-row">
                  <summary>{head}</summary>
                  <pre className="gate-output">{g.output}</pre>
                </details>
              ) : (
                <div key={g.name} className="tk-gate-row">
                  <div className="tk-gate-head">{head}</div>
                </div>
              );
            })
          : task.gates!.map((name) => (
              <div key={name} className="tk-gate-row">
                <div className="tk-gate-head">
                  <Circle size={15} className="faint" />
                  <span className="mono tk-gate-what">{name}</span>
                  <span className="tk-gate-state faint">{t("repo.gateNever")}</span>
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
    <div className="tk-head">
      {task.issue && <Chip tone="blue">{task.issue}</Chip>}
      {plan && <Chip tone="orange">{plan}</Chip>}
      {first && (
        <span className="ui-chip tk-first">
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
    <div className="tk-asks">
      <Clamp lines={8}>
        <div className="description">
          <Markdown text={text} />
        </div>
      </Clamp>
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

// Verdict is what a round's reviewer said: approved or not, its summary and findings, and the risks of the change as
// the brief of its pull request reads them.
function Verdict({ task, round, risks, first }: { task: TaskView; round: Round; risks?: Risk[]; first: boolean }) {
  const r = round.review!;
  const rounds = task.rounds || [];
  const minors = r.findings?.length || 0;
  const sorted = [...(risks || [])].sort((a, b) => (level[a.level] ?? 3) - (level[b.level] ?? 3)).slice(0, 3);
  return (
    <section className={"tk-section" + (first ? "" : " tk-earlier")}>
      <div className="tk-verdict">
        <Tile icon={ShieldCheck} tone={r.approved ? "green" : "orange"} size={26} />
        <div className="tk-verdict-body">
          <div className="tk-verdict-who">
            <b>{t("review.reviewer")}</b> {verdictText(task, r.approved, minors)}
            {rounds.length > 1 && <span className="faint"> · {t("review.round", { n: round.number })}</span>}
            {r.at && <span className="faint num"> · {at(r.at)}</span>}
          </div>
          {r.problem && <div className="tk-problem">{r.problem}</div>}
          {r.summary && (
            <div className="tk-verdict-text">
              <Clamp lines={5}>
                <Markdown text={r.summary} />
              </Clamp>
            </div>
          )}
          {!!r.findings?.length && (
            <div className="tk-findings">
              <Findings
                findings={r.findings}
                task={task.id}
                round={round.number}
                actionable={round.number === rounds[rounds.length - 1].number && (!!task.can_go_on || task.state === "running")}
                running={task.state === "running"}
              />
            </div>
          )}
          {sorted.length > 0 && (
            <div className="tk-risks">
              {sorted.map((k, i) => (
                <div className="tk-risk" key={i}>
                  <span className={"tk-risk-level " + k.level}>{t(("review.risk." + k.level) as never)}</span>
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
      <span className="tk-line-what">
        <b>{who}</b> {children}
      </span>
      <span className="tk-line-fold">{more ? <ChevronRight size={13} /> : null}</span>
      <span className="tk-when num">{when ? at(when) : ""}</span>
    </>
  );
  if (!more) return <div className="tk-line">{row}</div>;
  return (
    <details className="tk-line-more">
      <summary className="tk-line">{row}</summary>
      <div className="tk-line-note">{more}</div>
    </details>
  );
}

// Feed is who did what on a task and when: kamar, its agents, its reviewers and the user. The question the agent
// waits on is in Next, so here it says only that it asked.
function Feed({ task }: { task: TaskView }) {
  const rounds = task.rounds || [];
  const last = rounds[rounds.length - 1]?.number;
  const agent = t("activity.agent");
  return (
    <div className="feed tk-feed">
      <Line icon={Plus} who="kamar" when={task.created}>
        {task.issue ? t("act.createdFrom", { issue: task.issue }) : t("act.created")}
      </Line>
      {task.started && (
        // task.started is its last start: a task gone on with started again, which its round says with its own time.
        <Line icon={Play} who="kamar" when={rounds[0]?.started || task.started}>
          {task.machine ? t("act.startedOn", { name: task.machine }) : t("act.startedServer")}
        </Line>
      )}
      {task.setup && (
        <Line icon={Wrench} tone={task.setup.passed ? "gray" : "red"} who="kamar" more={task.setup.output && <pre className="gate-output">{task.setup.output}</pre>}>
          {task.setup.passed ? t("act.setupOK") : t("act.setupFailed")}
        </Line>
      )}
      {rounds.map((r) => {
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
            {r.user_said && (
              <Line icon={User} tone="blue" who={t("act.you")} when={r.started} more={<div className="tk-quote">{r.user_said}</div>}>
                {t("act.said")}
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
                    {said && (
                      <Clamp>
                        <Markdown text={said} />
                      </Clamp>
                    )}
                    {outputs.map((g) => (
                      <div key={g.name}>
                        <div className="mono faint tk-gate-name">{g.name}</div>
                        <pre className="gate-output">{g.output}</pre>
                      </div>
                    ))}
                  </>
                )
              }
            >
              {r.agent_stopped ? t("task.agentStopped", { why: r.agent_stopped }) : t("activity.round", { n: r.number, turns: r.turns })}
              {gates && <span className={failed.length ? "tk-bad" : ""}> · {gates}</span>}
              {r.committed_by_kamar && <span className="faint"> · {t("task.committedByKamar")}</span>}
              {r.cut && task.state !== "running" && task.state !== "stopping" && <span className="faint"> · {t("task.roundCut")}</span>}
            </Line>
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
                      {r.verified && (
                        <Clamp>
                          <Markdown text={r.verified} />
                        </Clamp>
                      )}
                      <Evidence task={task.id} round={r.number} tried={r.tried} files={r.evidence} dropped={r.evidence_dropped} flattened={r.evidence_flattened} />
                    </>
                  )
                }
              >
                {r.tried ? t("act.tried") : t("activity.evidence").toLocaleLowerCase()}
                {!!r.evidence?.length && <span className="faint"> · {tn("evidence.count", r.evidence.length)}</span>}
              </Line>
            )}
            {!!r.undone?.length && (
              <Line
                icon={ListChecks}
                tone="orange"
                who="kamar"
                when={r.ended}
                more={
                  <ul className="faint">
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
                      {r.review.problem && <div className="tk-problem">{r.review.problem}</div>}
                      {r.review.summary && (
                        <Clamp>
                          <Markdown text={r.review.summary} />
                        </Clamp>
                      )}
                      {!!r.review.findings?.length && <Findings findings={r.review.findings} task={task.id} round={r.number} actionable={false} running={false} />}
                    </>
                  )
                }
              >
                {r.review.approved ? t("activity.approved") : t("activity.changesAsked")}
                {rounds.length > 1 && <span className="faint"> · {t("review.round", { n: r.number })}</span>}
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
  const [busy, setBusy] = useState(false);
  const [changes, setChanges] = useState(false);

  async function act(what: "cancel" | "publish") {
    setBusy(true);
    try {
      const out = await api<{ url?: string; publishing?: boolean; machine?: string }>(`/tasks/${task.id}/${what}`, {});
      const done = task.unpushed ? t("toast.pushedAgain") : t("toast.published");
      const published = out?.publishing && !out.url ? t("toast.publishing", { machine: out.machine || "" }) : done;
      toast(what === "cancel" ? (task.state === "running" ? t("toast.stopping") : t("toast.cancelled")) : published, { sub: task.task });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }

  async function retry() {
    setBusy(true);
    try {
      const out = await api<{ id: string }>(`/tasks/${task.id}/duplicate`, { start: true });
      changed();
      toast(t("task.retried"), { open: () => navigate("/tasks/" + out.id) });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }

  // Asking for changes opens its box under the band, where it has the band's whole width.
  const askChanges = task.can_go_on && !changes && (
    <button className="btn" onClick={() => setChanges(true)}>
      {t("goOn.doneSend")}
    </button>
  );
  const asked =
    task.can_go_on && changes ? <Reply task={task} placeholder={t("goOn.donePlaceholder")} label={t("goOn.doneSend")} focus onCancel={() => setChanges(false)} /> : undefined;
  const band = { facts, below: asked };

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
          <button className="btn danger" disabled={busy || task.state === "stopping"} onClick={() => stopTask(task)}>
            <Square size={12} /> {task.state === "queued" ? t("task.cancel") : t("task.stop")}
          </button>
        </Band>
      );
    case "waiting":
      return <Band facts={facts} icon={MessageCircleQuestionMark} tone="accent" title={stateName(task.state)} below={<GoOn task={task} canGoOn={!!task.can_go_on} />} />;
    case "done": {
      if (task.report_only)
        return (
          <Band
            {...band}
            icon={FileText}
            tone="green"
            title={t("task.next.report")}
            what={task.issues ? tn("task.next.reportIssues", task.issues.length) : t("task.next.reportWhat")}
          >
            {askChanges}
          </Band>
        );
      if (!pull)
        return (
          <Band {...band} icon={Upload} title={task.publishing ? t("task.next.publishing", { machine: task.machine || "" }) : t("task.next.publish")}>
            <button className="btn primary" disabled={busy || task.publishing} onClick={() => act("publish")}>
              <Upload size={13} /> {t("task.publish")}
            </button>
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
            <a className="btn primary" {...link(pull.path)}>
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
        <button className="btn primary" disabled={busy || task.publishing} onClick={() => act("publish")}>
          <Upload size={13} /> {t("task.pushAgain")}
        </button>
      ) : (
        <button className="btn primary" disabled={busy} onClick={retry}>
          <RotateCcw size={13} /> {t("task.retry")}
        </button>
      );
      const againWhat = task.unpushed ? t("task.next.pushAgainWhat") : t("task.next.retryWhat");
      if (task.can_go_on)
        return (
          <Band facts={facts} icon={icon} tone={tone} title={stateName(task.state)} what={task.unpushed ? againWhat : undefined} below={<GoOn task={task} why={why} />}>
            {task.unpushed && again}
          </Band>
        );
      // Its agent cannot go on, but the options of kamar's stop that do not reach it still can be picked.
      if (task.decision && task.state === "needs_human")
        return (
          <Band facts={facts} icon={icon} tone={tone} title={stateName(task.state)} what={againWhat} below={<GoOn task={task} why={why} canGoOn={false} />}>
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
              {why && <span className="tk-band-why">{why} </span>}
              <span className="faint">{againWhat}</span>
            </>
          }
        >
          {again}
        </Band>
      );
    }
  }
}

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
    <section className="tk-band" aria-label={t("pull.next")}>
      <div className="tk-band-row">
        <div className="tk-band-main">
          <div className={"tk-band-title" + (tone ? " " + tone : "")}>
            <Icon size={16} /> <span>{title}</span>
          </div>
          {what && <div className="tk-band-what">{what}</div>}
          {facts}
        </div>
        {children && <div className="tk-band-acts">{children}</div>}
      </div>
      {below && <div className="tk-band-below">{below}</div>}
    </section>
  );
}

// Where says what runs a task: kamar's server, or one of the user's computers, and that a queued task waits for that
// computer while it is off.
function Where({ task }: { task: TaskView }) {
  const { data: machines } = useData<Machine[]>(task.machine ? "/machines" : null);
  if (!task.machine)
    return (
      <span className="inline">
        <Cloud size={13} className="faint" /> {t("where.server")}
      </span>
    );
  const m = machines?.find((x) => x.name === task.machine);
  return (
    <span className="inline">
      <Monitor size={13} className="faint" /> <span className="strong">{task.machine}</span>
      {task.state === "queued" && m && !m.online && <span className="faint"> · {t("where.waitingFor", { name: task.machine })}</span>}
    </span>
  );
}

// StartTask is the next step of a task in the backlog: start it, on kamar's server or on one of the user's computers,
// or drop it.
function StartTask({ task, facts }: { task: TaskView; facts: ReactNode }) {
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: me } = useData<{ machine?: string }>("/me");
  const [where, setWhere] = useState<string>();
  const [busy, setBusy] = useState(false);
  const machine = where ?? task.machine ?? me?.machine ?? "";
  async function start() {
    setBusy(true);
    try {
      await api(`/tasks/${task.id}/start`, { machine: machine || "server" });
      toast(t("toast.started"), { sub: task.task });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <Band
      icon={Circle}
      title={task.start === "auto" ? t("task.next.backlogAuto") : t("task.next.backlog")}
      what={
        <div className="sp-next">
          <StartChips task={task} />
        </div>
      }
      facts={facts}
    >
      <button className="btn quiet" disabled={busy} onClick={() => stopTask(task)}>
        {t("task.drop")}
      </button>
      <button className="btn" disabled={busy} onClick={() => openStart(task)}>
        <Zap size={13} /> {t("start.open")}
      </button>
      {machines && machines.length > 0 && (
        <div className="start-where">
          <MachinePicker value={machine} onChange={setWhere} />
        </div>
      )}
      <button className="btn primary" disabled={busy} onClick={start}>
        <Play size={13} /> {t("task.start")}
      </button>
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
