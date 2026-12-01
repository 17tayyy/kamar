import {
  Bot,
  ChevronRight,
  Circle,
  CircleCheck,
  CircleMinus,
  CircleX,
  Cloud,
  Copy,
  ExternalLink,
  FileText,
  Flag,
  GitCompareArrows,
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  Link2,
  ListChecks,
  MessageCircleQuestionMark,
  MessagesSquare,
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
import { lazy, Suspense, useState, type ReactNode } from "react";
import { api, changed, useData, type Machine, type PullView, type Risk, type Round, type TaskView } from "../api";
import { TaskChanges } from "../components/Changes";
import { Chip, type Tone } from "../components/Chip";
import { DoneWhen } from "../components/DoneWhen";
import { Evidence } from "../components/Evidence";
import { Findings } from "../components/Findings";
import { Clamp, Fold, useFolds, words } from "../components/Fold";
import { GoOn, Reply } from "../components/GoOn";
import { LearnedNotes } from "../components/Learned";
import { MachinePicker } from "../components/MachinePicker";
import { Markdown } from "../components/Markdown";
import { copyLink, Menu } from "../components/Menu";
import { Proofs } from "../components/Proofs";
import { Checks, PullActions, type Activity } from "../components/PullActivity";
import { Runs } from "../components/Runs";
import { StatusIcon, stateName } from "../components/Status";
import { useTick } from "../components/TaskRow";
import { Tile } from "../components/Tile";
import { later, toast } from "../components/Toast";
import { stopTask } from "../components/StopTask";
import { openStart, StartChips } from "../components/StartPanel";
import { Topbar } from "../components/Topbar";
import { Undo } from "../components/Undo";
import { WorkDone } from "../components/WorkDone";
import { at, clock, lasted, shortRepo, stopText, usd, whyText } from "../format";
import { parts, proofCount, taskLines, taskOpens, waits, type Part } from "../fold";
import { t, tn, type Key } from "../i18n";
import { link, navigate, query } from "../router";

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
  const tab = query("tab") === "changes" ? "changes" : query("tab") === "session" ? "session" : "review";
  const part = partOf(query("part"));
  const folds = useFolds<Part>("task", id, task ? taskOpens(task) : undefined, tab === "review" ? part : undefined);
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
        <div className="error" style={{ margin: 18 }}>{t("common.error", { why: error })}</div>
      </>
    );
  if (!task) return <Topbar crumbs={crumbs} back="/tasks" />;
  const diff = counts(task.changes);
  const removable = task.state !== "queued" && task.state !== "running" && task.state !== "waiting" && task.state !== "stopping";
  const here = "/tasks/" + task.id;
  // A task that has not run yet has no session nor changes to show.
  const tabs = !task.started && (task.state === "backlog" || task.state === "queued") ? null : (
    <div className="seg" role="tablist">
      <button className={tab === "review" ? "on" : ""} onClick={() => navigate(here, true)}>
        <ScanEye size={13} /> {t("task.tabReview")}
      </button>
      <button className={tab === "changes" ? "on" : ""} onClick={() => navigate(here + "?tab=changes", true)}>
        <GitCompareArrows size={13} /> {t("pull.tabChanges")}
        {diff && diff[0] + diff[1] > 0 && (
          <span className="tk-diff">
            <span className="add">+{diff[0]}</span> <span className="del">−{diff[1]}</span>
          </span>
        )}
      </button>
      <button className={tab === "session" ? "on" : ""} onClick={() => navigate(here + "?tab=session", true)}>
        <MessagesSquare size={13} /> {t("task.tabSession")}
        {running && <span className="pulse" style={{ width: 6, height: 6, borderRadius: 3, background: "var(--yellow)", marginLeft: 2 }} />}
      </button>
    </div>
  );
  const menu = (
    <Menu label={t("task.actions")} icon={<MoreHorizontal size={15} />}>
      {(close) => (
        <>
          {task.state === "backlog" && (
            <button role="menuitem" onClick={() => { close(); setEditing(task.asked); }}>
              <Pencil size={13} /> {t("task.edit")}
            </button>
          )}
          {ended(task) && (
            <button role="menuitem" onClick={() => { close(); duplicate(true); }}>
              <RotateCcw size={13} /> {t("task.retry")}
            </button>
          )}
          <button role="menuitem" onClick={() => { close(); duplicate(false); }}>
            <Copy size={13} /> {t("task.duplicate")}
          </button>
          <button role="menuitem" onClick={() => { close(); copyLink("/tasks/" + task.id, () => toast(t("common.linkCopied"))); }}>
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
      {tabs}
      {menu}
    </Topbar>
  );
  if (tab === "session")
    return (
      <>
        {bar}
        <Suspense fallback={null}>
          <TaskSession task={task} />
        </Suspense>
      </>
    );
  if (tab === "changes")
    return (
      <>
        {bar}
        <TaskChanges id={task.id} repo={pull?.repo} state={task.state} canGoOn={task.can_go_on} />
      </>
    );
  const rounds = task.rounds || [];
  const proved = [...rounds].reverse().find((r) => r.proofs?.length);
  const worked = [...rounds].reverse().find((r) => r.work?.length);
  const tried = proved ? undefined : [...rounds].reverse().find((r) => r.evidence?.length);
  const reviewed = [...rounds].reverse().find((r) => r.review);
  const title = (
    <>
      <Head task={task} />
      <h1>{task.task}</h1>
    </>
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
  const props = <Props task={task} pull={pull} activity={activity} activityError={!!activityError} />;
  const next = <Next task={task} pull={pull} activity={activity} pr={pr} />;
  // A task that has not run yet has only what it asks and how to start it: one page, without parts.
  if (!tabs)
    return (
      <>
        {bar}
        <div className="scroll">
          <div className="detail">
            <div className="detail-main">
              <div className="inner">
                {title}
                <div className="tk-state">
                  <StatusIcon state={task.state} /> <span className="strong">{stateName(task.state)}</span>
                </div>
                {asks}
              </div>
            </div>
            <aside className="props">
              {next}
              {props}
            </aside>
          </div>
        </div>
      </>
    );
  const findings = rounds.reduce((n, r) => n + (r.review?.findings?.length || 0), 0);
  const lines = taskLines(task, words);
  const fold = (p: Part, body: ReactNode) => (
    <Fold id={p} title={t(("task.part." + p) as Key)} line={lines[p]} open={folds.open(p)} onToggle={() => folds.toggle(p)}>
      {body}
    </Fold>
  );
  return (
    <>
      {bar}
      <div className="scroll">
        <div className="detail">
          <div className="detail-main">
            <div className="inner">
              {title}
              <div className="fd-list">
                {fold(
                  "resumen",
                  <>
                    <Glance task={task} reviewed={reviewed} proved={proved} tried={tried} findings={findings} reveal={folds.reveal} />
                    {task.report_only && <Written task={task} />}
                  </>,
                )}
                {fold(
                  "pruebas",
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
                  </>,
                )}
                {fold(
                  "revisor",
                  <>
                    {/* A task stopped for a person opens here from the Inbox: what to do with it goes with why. */}
                    {waits(task) && <div className="tk-next-here">{next}</div>}
                    {reviewed ? (
                      [...rounds]
                        .reverse()
                        .filter((r) => r.review)
                        .map((r, i) => <Verdict key={r.number} task={task} round={r} risks={i === 0 ? pr?.brief?.risks : undefined} first={i === 0} />)
                    ) : (
                      <p className="faint tk-none">{t("task.part.noReview")}</p>
                    )}
                    <GateList task={task} />
                  </>,
                )}
                {fold("actividad", <Feed task={task} />)}
                {fold(
                  "mas",
                  <>
                    {task.notes && task.notes.length > 0 && (
                      <section className="tk-section">
                        <div className="block-title">{t("learned.title")}</div>
                        <LearnedNotes notes={task.notes} />
                      </section>
                    )}
                    {task.cost && (
                      <section className="tk-section">
                        <div className="block-title">{t("runs.title")}</div>
                        <Runs cost={task.cost} />
                      </section>
                    )}
                    {task.resume && <Resume task={task} />}
                    {!task.notes?.length && !task.cost && !task.resume && <p className="faint tk-none">{t("task.part.noMore")}</p>}
                  </>,
                )}
              </div>
            </div>
          </div>
          <aside className="props">
            {next}
            {props}
          </aside>
        </div>
      </div>
    </>
  );
}

export type { Part };

// taskPath is the address of a task's page, with one block of its review open and in view.
export function taskPath(id: string, part: Part = "resumen"): string {
  return "/tasks/" + id + (part === "resumen" ? "" : "?tab=review&part=" + part);
}

function partOf(name: string): Part | undefined {
  return (parts as string[]).includes(name) ? (name as Part) : undefined;
}

// Glance is the summary of a task: its state and what its reviewer said in one line, and what each other block holds,
// with the way to it.
function Glance({ task, reviewed, proved, tried, findings, reveal }: { task: TaskView; reviewed?: Round; proved?: Round; tried?: Round; findings: number; reveal: (p: Part) => void }) {
  const r = reviewed?.review;
  const minors = r?.findings?.length || 0;
  const shown = proved ? proofCount(proved) : undefined;
  const rounds = task.rounds || [];
  const more = [task.notes?.length ? tn("task.part.notesN", task.notes.length) : "", task.cost ? usd(task.cost.usd) : "", task.resume ? t("task.resume") : ""].filter(Boolean);
  const rows: { part: Part; icon: LucideIcon; what: string; tone?: string }[] = [
    {
      part: "pruebas",
      icon: ListChecks,
      what: shown ? t("done.proven", { n: shown[0], of: shown[1] }) : tried?.evidence?.length ? tn("evidence.count", tried.evidence.length) : t("task.part.noProofs"),
      tone: shown ? (shown[0] === shown[1] ? "tk-good" : "tk-bad") : undefined,
    },
    {
      part: "revisor",
      icon: ShieldCheck,
      what: r ? (findings ? tn("task.part.findingsN", findings) : verdictText(task, r.approved, 0)) : t("task.part.noReview"),
    },
    { part: "actividad", icon: MessagesSquare, what: rounds.length ? tn("task.roundsN", rounds.length) : t("task.part.noActivity") },
    { part: "mas", icon: MoreHorizontal, what: more.length ? more.join(" · ") : t("task.part.noMore") },
  ];
  return (
    <>
      <div className="tk-state">
        <StatusIcon state={task.state} /> <span className="strong">{stateName(task.state)}</span>
        {r && (
          <span className="tk-state-review">
            {" · "}
            <b>{t("review.reviewer")}</b> {verdictText(task, r.approved, minors)}
            {rounds.length > 1 && <span className="faint"> · {t("review.round", { n: reviewed!.number })}</span>}
          </span>
        )}
      </div>
      <div className="tk-glance">
        {/* A task that ends with its report has proofs only when its task asked for them. */}
        {rows.filter((x) => !(task.report_only && x.part === "pruebas" && !shown && !tried?.evidence?.length)).map((x) => (
          <a key={x.part} className="tk-glance-row" {...partLink(task.id, x.part, reveal)}>
            <x.icon size={14} className="faint" />
            <span className="tk-glance-name">{t(("task.part." + x.part) as Key)}</span>
            <span className={"tk-glance-what " + (x.tone || "faint")}>{x.what}</span>
            <ChevronRight size={13} className="faint" />
          </a>
        ))}
      </div>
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

function partLink(id: string, part: Part, reveal: (p: Part) => void) {
  const to = taskPath(id, part);
  return {
    href: to,
    onClick: (e: React.MouseEvent) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
      e.preventDefault();
      navigate(to, true);
      reveal(part);
    },
  };
}

// Props are where a task is: its repository, the computer that runs it, its branch, gates, CI and pull request.
function Props({ task, pull, activity, activityError }: { task: TaskView; pull?: Pull; activity?: Activity; activityError: boolean }) {
  return (
    <div className="block tk-props">
      <Prop label={t("prop.repo")}>
        <span className="strong">{task.repo}</span>
      </Prop>
      <Prop label={t("prop.machine")}>
        <Where task={task} />
      </Prop>
      {(task.branch || task.base) && (
        <Prop label={t("prop.branch")}>
          <span className="mono tk-branch">
            {task.branch}
            {task.base && <span className="faint"> → {task.base}</span>}
          </span>
        </Prop>
      )}
      <Prop label={t("prop.pr")}>
        {pull ? (
          <span className="inline">
            <a className="link inline" {...link(pull.path)}>
              <GitPullRequest size={13} /> #{pull.number}
            </a>
            <a className="faint inline" href={task.pr} target="_blank" rel="noreferrer" title="GitHub">
              <ExternalLink size={11} />
            </a>
          </span>
        ) : (
          <span className="faint">{task.wants_pr ? t("prop.prWhenDone") : t("prop.noPR")}</span>
        )}
      </Prop>
      <Prop label={t("pull.ci")}>
        {!pull ? (
          <span className="faint">{t("prop.ciNone")}</span>
        ) : activity ? (
          activity.checks_forbidden ? <span className="faint">{t("pull.checksForbidden")}</span> : <Checks checks={activity.checks} />
        ) : activityError ? (
          <span className="faint">{t("prop.ciUnread")}</span>
        ) : null}
      </Prop>
      <Gates task={task} />
    </div>
  );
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
          onClick={() => navigator.clipboard?.writeText(task.resume!).then(() => toast(t("task.resumeCopied")), () => {})}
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

// Head is the line over a task's title: its issue, whether it was approved at its first round, and its rounds, how long
// it took and what it cost.
function Head({ task }: { task: TaskView }) {
  const rounds = task.rounds?.length || 0;
  const first = task.state === "done" && rounds === 1 && !!task.rounds![0].review?.approved;
  const span = task.started && task.ended ? lasted(task.started, task.ended) : task.started && task.state === "running" ? clock(task.started) : "";
  const time = span === "0 s" ? "" : span;
  const meta = [rounds ? tn("task.roundsN", rounds) : "", time, task.cost ? usd(task.cost.usd) : ""].filter(Boolean).join(" · ");
  const plan = task.state === "running" && task.plan_until ? t("tasks.planWait", { at: at(task.plan_until) }) : "";
  if (!task.issue && !first && !meta && !plan) return null;
  return (
    <div className="tk-head">
      {task.issue && <Chip tone="blue">{task.issue}</Chip>}
      {plan && <Chip tone="orange">{plan}</Chip>}
      {first && (
        <span className="ui-chip tk-first">
          <CircleCheck size={12} /> {t("task.firstPass")}
        </span>
      )}
      {meta && <span className="tk-meta num">{meta}</span>}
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
  while (end < lines.length && (/^\s*([-*+]|\d+[.)])\s/.test(lines[end]) || (lines[end].trim() === "" && end + 1 < lines.length && /^\s*([-*+]|\d+[.)])\s/.test(lines[end + 1])) || /^\s{2,}\S/.test(lines[end])))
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
              <Line icon={ListChecks} tone="orange" who="kamar" when={r.ended} more={r.proofs && <Proofs task={task.id} round={r.number} proofs={r.proofs} unproven={r.unproven} files={r.evidence} />}>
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

function Prop({ label, children }: { label: string; children: ReactNode }) {
  return (
    <dl className="prop">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </dl>
  );
}

// Gates says how many of the task's gates its last round passed, and where; or how many it has, before they ran.
function Gates({ task }: { task: TaskView }) {
  const ran = [...(task.rounds || [])].reverse().find((r) => r.gates?.length)?.gates;
  if (!ran && !task.gates?.length) return null;
  const where = task.machine || t("where.server");
  return (
    <Prop label={t("task.gates")}>
      {ran ? (
        <span className={ran.every((g) => g.passed || g.flaky) ? "tk-good" : "tk-bad"} title={ran.map((g) => g.name).join(", ")}>
          {t("prop.gatesPassed", { n: ran.filter((g) => g.passed || g.flaky).length, of: ran.length, where })}
        </span>
      ) : (
        <span className="faint" title={task.gates!.join("\n")}>
          {t("prop.gatesNotRun", { n: task.gates!.length })}
        </span>
      )}
    </Prop>
  );
}

// Next is what to do with the task now, with its button: start it, stop it, answer its agent, open or merge its pull
// request, ask for changes, tell it how to go on or try it again.
function Next({ task, pull, activity, pr }: { task: TaskView; pull?: Pull; activity?: Activity; pr?: PullView }) {
  const [busy, setBusy] = useState(false);
  const [changes, setChanges] = useState(false);

  async function act(what: "cancel" | "publish") {
    setBusy(true);
    try {
      const out = await api<{ url?: string; publishing?: boolean; machine?: string }>(`/tasks/${task.id}/${what}`, {});
      const published = out?.publishing && !out.url ? t("toast.publishing", { machine: out.machine || "" }) : t("toast.published");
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

  const askChanges = task.can_go_on && (
    <>
      {!changes && (
        <button className="btn" onClick={() => setChanges(true)}>
          {t("goOn.doneSend")}
        </button>
      )}
      {changes && <Reply task={task} placeholder={t("goOn.donePlaceholder")} label={t("goOn.doneSend")} />}
    </>
  );

  switch (task.state) {
    case "backlog":
      return <StartTask task={task} />;
    case "queued":
    case "running":
    case "stopping":
      return (
        <Card icon={task.state === "queued" ? Square : Bot} title={task.state === "queued" ? t("task.next.queued") : t("task.next.running")}>
          {task.state === "stopping" && stopText(task) && <div className="tk-next-what">{stopText(task)}</div>}
          <button className="btn danger" disabled={busy || task.state === "stopping"} onClick={() => stopTask(task)}>
            <Square size={12} /> {task.state === "queued" ? t("task.cancel") : t("task.stop")}
          </button>
        </Card>
      );
    case "waiting":
      return <GoOn task={task} canGoOn={!!task.can_go_on} />;
    case "done": {
      if (task.report_only)
        return (
          <Card icon={FileText} tone="green" title={t("task.next.report")}>
            <div className="tk-next-what">{task.issues ? tn("task.next.reportIssues", task.issues.length) : t("task.next.reportWhat")}</div>
            <div className="tk-acts">{askChanges}</div>
          </Card>
        );
      if (!pull)
        return (
          <Card icon={Upload} title={task.publishing ? t("task.next.publishing", { machine: task.machine || "" }) : t("task.next.publish")}>
            <div className="tk-acts">
              <button className="btn primary" disabled={busy || task.publishing} onClick={() => act("publish")}>
                <Upload size={13} /> {t("task.publish")}
              </button>
              {askChanges}
            </div>
          </Card>
        );
      const state = pr?.state || task.pr_state || "open";
      if (state === "merged")
        return (
          <Card icon={GitMerge} tone="purple" title={t("task.next.merged", { n: pull.number })}>
            {pr?.merged_alone ? (
              <>
                <div className="tk-next-what">{t("undo.alone")}</div>
                <Undo path={pull.path} revertedBy={pr.reverted_by} />
              </>
            ) : (
              <div className="tk-next-what">{t("task.next.nothingLeft")}</div>
            )}
          </Card>
        );
      if (state === "closed")
        return (
          <Card icon={GitPullRequestClosed} title={t("task.next.closed", { n: pull.number })}>
            <div className="tk-acts">{askChanges}</div>
          </Card>
        );
      return (
        <Card icon={GitPullRequest} title={state === "draft" ? t("task.next.readyPR", { n: pull.number }) : t("task.next.merge", { n: pull.number })}>
          <div className="tk-next-what">{state === "draft" ? t("task.next.readyWhat") : t("task.next.mergeWhat")}</div>
          <div className="tk-acts">
            {activity && pr ? (
              <PullActions path={pull.path} a={activity} base={pr.base} />
            ) : (
              <a className="btn primary" {...link(pull.path)}>
                <GitPullRequest size={13} /> {t("task.next.openPR")}
              </a>
            )}
            {askChanges}
          </div>
        </Card>
      );
    }
    default: {
      const why = sentence(stopText(task) || whyText(task.why));
      if (task.can_go_on) return <GoOn task={task} why={why} />;
      const again = (
        <Card icon={task.state === "cancelled" ? CircleX : RotateCcw} tone={task.state === "cancelled" ? "gray" : "red"} title={stateName(task.state)}>
          {why && <div className="tk-next-what">{why}</div>}
          <div className="tk-next-what faint">{t("task.next.retryWhat")}</div>
          <button className="btn primary" disabled={busy} onClick={retry}>
            <RotateCcw size={13} /> {t("task.retry")}
          </button>
        </Card>
      );
      // Its agent cannot go on, but the options of kamar's stop that do not reach it still can be picked.
      if (task.decision && task.state === "needs_human")
        return (
          <>
            <GoOn task={task} canGoOn={false} />
            {again}
          </>
        );
      return again;
    }
  }
}

function Card({ icon: Icon, tone, title, children }: { icon: LucideIcon; tone?: Tone; title: string; children?: ReactNode }) {
  return (
    <div className="block next tk-next">
      <div className="label">{t("pull.next")}</div>
      <div className={"tk-next-title" + (tone ? " " + tone : "")}>
        <Icon size={15} /> <span>{title}</span>
      </div>
      {children}
    </div>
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
function StartTask({ task }: { task: TaskView }) {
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
    <div className="block next">
      <div className="label">{t("pull.next")}</div>
      <div className="what">{task.start === "auto" ? t("task.next.backlogAuto") : t("task.next.backlog")}</div>
      <div className="sp-next">
        <StartChips task={task} />
      </div>
      {machines && machines.length > 0 && (
        <div className="start-where">
          <MachinePicker value={machine} onChange={setWhere} />
        </div>
      )}
      <button className="btn primary" disabled={busy} onClick={start}>
        <Play size={13} /> {t("task.start")}
      </button>
      <button className="btn" disabled={busy} onClick={() => openStart(task)}>
        <Zap size={13} /> {t("start.open")}
      </button>
      <button className="btn quiet" disabled={busy} onClick={() => stopTask(task)}>
        {t("task.drop")}
      </button>
    </div>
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
