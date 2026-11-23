import { Bot, CircleAlert, ListChecks, CircleCheck, CircleX, MonitorCheck, Cloud, Copy, Link2, MessagesSquare, CornerDownRight, ExternalLink, FileText, GitCompareArrows, GitPullRequest, MessageCircleQuestionMark, Monitor, MoreHorizontal, Pencil, Plus, Play, RotateCcw, ScanEye, Square, Trash2, Upload } from "lucide-react";
import { useState, type ReactNode } from "react";
import { api, changed, useData, type Machine, type Step, type TaskView } from "../api";
import { TaskChanges } from "../components/Changes";
import { CostBreakdown } from "../components/Cost";
import { LearnedNotes } from "../components/Learned";
import { TaskChat } from "../components/TaskChat";
import { MachinePicker } from "../components/MachinePicker";
import { copyLink, Menu } from "../components/Menu";
import { link, navigate, query } from "../router";
import { useAgentParts } from "../agents";
import { Diffstat } from "../components/Diffstat";
import { GoOn } from "../components/GoOn";
import { Session } from "../components/Session";
import { StatusIcon, stateName } from "../components/Status";
import { useTick } from "../components/TaskRow";
import { later, toast } from "../components/Toast";
import { Evidence } from "../components/Evidence";
import { Findings } from "../components/Findings";
import { Proofs } from "../components/Proofs";
import { Markdown } from "../components/Markdown";
import { Topbar } from "../components/Topbar";
import { ago, at, clock, lasted, whyText } from "../format";
import { t, tn } from "../i18n";

function Event({ glyph, children, note }: { glyph: ReactNode; children: ReactNode; note?: ReactNode }) {
  return (
    <div className="event">
      <div className="glyph-cell">{glyph}</div>
      <div className="what">
        {children}
        {note}
      </div>
    </div>
  );
}

function Activity({ task }: { task: TaskView }) {
  return (
    <div className="feed">
      <Event glyph={<Plus size={13} />}>
        {t("activity.created")} · <span className="when">{ago(task.created)}</span>
      </Event>
      {task.started && (
        <Event glyph={<Play size={12} />}>
          {task.machine ? t("activity.startedOn", { name: task.machine }) : t("activity.started")} · <span className="when">{ago(task.started)}</span>
        </Event>
      )}
      {task.setup && (
        <Event
          glyph={task.setup.passed ? <CircleCheck size={13} color="var(--green)" /> : <CircleX size={13} color="var(--red)" />}
          note={task.setup.output && <div className="gate-output">{task.setup.output}</div>}
        >
          <b>{t("activity.setup")}</b> {task.setup.passed ? t("activity.setupOK") : task.setup.timed_out ? t("activity.gateTimedOut") : t("activity.setupFailed")}
        </Event>
      )}
      {task.rounds?.map((r) => (
        <div key={r.number}>
          {r.user_said && (
            <Event glyph={<CornerDownRight size={13} />} note={<div className="note">{r.user_said}</div>}>
              <b>{t("activity.youSaid")}</b>
            </Event>
          )}
          <Event glyph={<Bot size={13} />} note={r.agent_said && <div className="note md-note"><Markdown text={r.verified ? withoutVerified(r.agent_said) : r.agent_said} /></div>}>
            <b>{t("activity.agent")}</b> {r.agent_stopped ? t("task.agentStopped", { why: r.agent_stopped }) : t("activity.round", { n: r.number, turns: r.turns })}
            {r.committed_by_kamar && <span className="faint"> · {t("task.committedByKamar")}</span>}
            {r.cut && task.state !== "running" && task.state !== "stopping" && <span className="faint"> · {t("task.roundCut")}</span>}
          </Event>
          {r.agent_asked && (
            <Event glyph={<MessageCircleQuestionMark size={13} color="var(--accent)" />} note={<div className="note md-note"><Markdown text={r.agent_asked} /></div>}>
              <b>{t("activity.agentAsked")}</b>
            </Event>
          )}
          {(r.verified || r.tried || !!r.evidence?.length || !!r.evidence_dropped?.length) && (
            <Event
              glyph={<MonitorCheck size={13} color="var(--accent)" />}
              note={
                <div className="note md-note">
                  {r.verified && <Markdown text={r.verified} />}
                  {(r.tried || !!r.evidence?.length || !!r.evidence_dropped?.length) && (
                    <Evidence task={task.id} round={r.number} tried={r.tried} files={r.evidence} dropped={r.evidence_dropped} flattened={r.evidence_flattened} />
                  )}
                </div>
              }
            >
              <b>{t(!r.tried && (r.evidence?.length || r.evidence_dropped?.length) ? "activity.evidence" : "activity.verified")}</b>
              {!!r.evidence?.length && <span className="faint"> · {tn("evidence.count", r.evidence.length)}</span>}
            </Event>
          )}
          {!!r.proofs?.length && (
            <Event
              glyph={<ListChecks size={13} color={r.unproven?.length ? "var(--orange)" : "var(--accent)"} />}
              note={
                <div className="note">
                  <Proofs task={task.id} round={r.number} proofs={r.proofs} unproven={r.unproven} files={r.evidence} />
                </div>
              }
            >
              <b>{t("proofs.title")}</b>
              {!!r.unproven?.length && <span className="faint"> · {t("proofs.sentBack")}</span>}
            </Event>
          )}
          {r.gates?.map((g) => (
            <Event
              key={g.name}
              glyph={
                g.flaky ? <CircleAlert size={13} color="var(--orange)" /> : g.passed ? <CircleCheck size={13} color="var(--green)" /> : <CircleX size={13} color="var(--red)" />
              }
              note={g.output && <div className="gate-output">{g.output}</div>}
            >
              <b className="mono" style={{ fontSize: 12 }}>
                {g.name}
              </b>{" "}
              {g.flaky ? t("activity.gateFlaky") : g.passed ? t("activity.gatePassed") : g.timed_out ? t("activity.gateTimedOut") : t("activity.gateFailed")}
            </Event>
          ))}
          {r.review && (
            <Event
              glyph={<ScanEye size={13} color={r.review.approved ? "var(--green)" : "var(--orange)"} />}
              note={
                (r.review.summary || r.review.findings?.length || r.review.problem) && (
                  <div className="note" style={{ whiteSpace: "normal" }}>
                    {r.review.problem && <div style={{ color: "var(--red)" }}>{r.review.problem}</div>}
                    {r.review.summary && <div>{r.review.summary}</div>}
                    {!!r.review.findings?.length && (
                      <Findings
                        findings={r.review.findings}
                        task={task.id}
                        round={r.number}
                        actionable={r.number === task.rounds![task.rounds!.length - 1].number && (!!task.can_go_on || task.state === "running")}
                        running={task.state === "running"}
                      />
                    )}
                  </div>
                )
              }
            >
              <b>{t("task.review")}</b> {r.review.approved ? t("activity.approved") : t("activity.changesAsked")}
            </Event>
          )}
        </div>
      ))}
      {task.ended && (
        <Event glyph={<StatusIcon state={task.state} />} note={task.why && task.state !== "done" && <div className="note">{whyText(task.why)}</div>}>
          <b>{stateName(task.state)}</b> · <span className="when">{ago(task.ended)}</span>
          {task.pr && (
            <>
              {" · "}
              <a className="link" href={task.pr} target="_blank" rel="noreferrer">
                {task.pr.replace("https://github.com/", "")}
              </a>
            </>
          )}
        </Event>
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

function counts(changes?: string): [number, number] | undefined {
  if (!changes) return undefined;
  const add = /(\d+) insertion/.exec(changes);
  const del = /(\d+) deletion/.exec(changes);
  return [add ? +add[1] : 0, del ? +del[1] : 0];
}

export function Task({ id }: { id: string }) {
  const { data: task, error } = useData<TaskView>("/tasks/" + id);
  const { data: log } = useData<{ steps: Step[] }>("/tasks/" + id + "/log");
  const live = useAgentParts(task?.id || id);
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState<string>();
  const tab = query("tab") === "changes" ? "changes" : query("tab") === "session" ? "session" : "task";
  const running = task?.state === "running" || task?.state === "stopping";
  useTick(!!running);

  async function act(what: "cancel" | "publish") {
    setBusy(true);
    try {
      const out = await api<{ url?: string; publishing?: boolean; machine?: string }>(`/tasks/${task!.id}/${what}`, {});
      const published = out?.publishing && !out.url ? t("toast.publishing", { machine: out.machine || "" }) : t("toast.published");
      toast(what === "cancel" ? (task!.state === "running" ? t("toast.stopping") : t("toast.cancelled")) : published, { sub: task!.task });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }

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

  const crumbs = [{ to: "/tasks", label: t("nav.tasks") }, task?.id || id];
  if (error)
    return (
      <>
        <Topbar crumbs={crumbs} back="/tasks" />
        <div className="error" style={{ margin: 18 }}>{t("common.error", { why: error })}</div>
      </>
    );
  if (!task) return <Topbar crumbs={crumbs} back="/tasks" />;
  const steps = log?.steps || [];
  const diff = counts(task.changes);
  const worked = task.started && task.ended ? t("session.worked", { time: lasted(task.started, task.ended) }) : undefined;
  const ended = ["done", "not_done", "needs_human", "failed", "cancelled"].includes(task.state);
  const removable = task.state !== "queued" && task.state !== "running" && task.state !== "waiting" && task.state !== "stopping";
  const prPage = task.pr ? (/github\.com\/([^/]+)\/([^/]+)\/pull\/(\d+)/.exec(task.pr) || undefined) : undefined;
  const ghRepo = prPage ? prPage[1] + "/" + prPage[2] : undefined;
  const here = "/tasks/" + task.id;
  // A task that has not run yet has no session nor changes to show.
  const tabs = !task.started && (task.state === "backlog" || task.state === "queued") ? null : (
    <div className="seg" role="tablist">
      <button className={tab === "task" ? "on" : ""} onClick={() => navigate(here, true)}>
        <FileText size={13} /> {t("task.tabTask")}
      </button>
      <button className={tab === "session" ? "on" : ""} onClick={() => navigate(here + "?tab=session", true)}>
        <MessagesSquare size={13} /> {t("task.tabSession")}
        {running && <span className="pulse" style={{ width: 6, height: 6, borderRadius: 3, background: "var(--yellow)", marginLeft: 2 }} />}
      </button>
      <button className={tab === "changes" ? "on" : ""} onClick={() => navigate(here + "?tab=changes", true)}>
        <GitCompareArrows size={13} /> {t("pull.tabChanges")} {diff && <span className="n">{diff[0] + diff[1] > 0 ? "+" + diff[0] + " −" + diff[1] : ""}</span>}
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
          {ended && (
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
  if (tab === "session")
    return (
      <>
        <Topbar crumbs={crumbs} back="/tasks">
          {tabs}
          {menu}
        </Topbar>
        <TaskChat task={task} />
      </>
    );
  if (tab === "changes")
    return (
      <>
        <Topbar crumbs={crumbs} back="/tasks">
          {tabs}
          {menu}
        </Topbar>
        <TaskChanges id={task.id} repo={ghRepo} state={task.state} canGoOn={task.can_go_on} />
      </>
    );
  return (
    <>
      <Topbar crumbs={crumbs} back="/tasks">
        {tabs}
        {menu}
      </Topbar>
      <div className="scroll">
        <div className="detail">
          <div className="detail-main">
            <div className="inner">
              <h1>{task.task}</h1>
              {editing !== undefined ? (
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
              ) : task.asked.trim() !== task.task.trim() ? (
                <div className="description pre">{task.asked}</div>
              ) : null}
              <div className="block-title">{t("task.activity")}</div>
              <Activity task={task} />
              <div className="block-title">
                {t("task.session")} <span className="n">{steps.reduce((n, s) => n + s.parts.length, 0) || ""}</span>
                {running && (
                  <span className="right working">
                    <span className="pulse" style={{ width: 5, height: 5, borderRadius: 3, background: "var(--yellow)" }} />
                    {clock(task.started)}
                  </span>
                )}
              </div>
              <div className="boxed">
                <Session steps={steps} live={running ? live : []} running={!!running} worked={worked} />
              </div>
            </div>
          </div>
          <aside className="props">
            {task.state === "backlog" && <StartTask task={task} />}
            {task.can_go_on && task.state !== "done" && <GoOn task={task} />}
            {(task.state === "queued" || task.state === "running" || (task.state === "done" && !task.pr)) && (
              <div className="block next">
                <div className="label">{t("pull.next")}</div>
                <div className="what">{task.state === "done" ? (task.publishing ? t("task.next.publishing", { machine: task.machine || "" }) : t("task.next.publish")) : task.state === "running" ? t("task.next.running") : t("task.next.queued")}</div>
                {task.state === "done" ? (
                  <button className="btn primary" disabled={busy} onClick={() => act("publish")}>
                    <Upload size={13} /> {t("task.publish")}
                  </button>
                ) : (
                  <button className="btn danger" disabled={busy} onClick={() => act("cancel")}>
                    <Square size={12} /> {task.state === "running" ? t("task.stop") : t("task.cancel")}
                  </button>
                )}
              </div>
            )}
            {task.can_go_on && task.state === "done" && <GoOn task={task} />}
            <div className="block">
              <h4>{t("task.properties")}</h4>
              <Prop label={t("prop.status")}>
                <StatusIcon state={task.state} /> <span className="strong">{stateName(task.state)}</span>
              </Prop>
              <Prop label={t("prop.repo")}>{task.repo}</Prop>
              <Prop label={t("prop.machine")}>
                <Where task={task} />
              </Prop>
              {task.issue && <Prop label={t("prop.issue")}>{task.issue}</Prop>}
              <Prop label={t("prop.base")}>{task.base ? <span className="mono">{task.base}</span> : <span className="faint">{t("task.baseHint")}</span>}</Prop>
              <Prop label={t("prop.pr")}>
                {task.pr ? (
                  <span className="inline">
                    {prPage ? (
                      <a className="link inline" {...link(`/pulls/${prPage[1]}/${prPage[2]}/${prPage[3]}`)}>
                        <GitPullRequest size={13} /> #{prPage[3]}
                      </a>
                    ) : (
                      <GitPullRequest size={13} />
                    )}
                    <a className="faint inline" href={task.pr} target="_blank" rel="noreferrer" title="GitHub">
                      <ExternalLink size={11} />
                    </a>
                  </span>
                ) : (
                  <span className="faint">{task.wants_pr ? t("prop.prWhenDone") : t("prop.noPR")}</span>
                )}
              </Prop>
              {diff && (
                <Prop label={t("prop.changes")}>
                  <Diffstat add={diff[0]} del={diff[1]} />
                </Prop>
              )}
              <Prop label={t("prop.created")}>{at(task.created)}</Prop>
              {task.started && <Prop label={t("prop.started")}>{at(task.started)}</Prop>}
              {task.ended && <Prop label={t("prop.ended")}>{at(task.ended)}</Prop>}
            </div>
            {task.cost && (
              <div className="block">
                <h4>{t("cost.title")}</h4>
                <CostBreakdown cost={task.cost} />
              </div>
            )}
            {task.notes && task.notes.length > 0 && (
              <div className="block">
                <h4>{t("learned.title")}</h4>
                <LearnedNotes notes={task.notes} />
              </div>
            )}
            {task.gates && task.gates.length > 0 && (
              <div className="block">
                <h4>{t("task.gates")}</h4>
                {task.gates.map((g) => (
                  <div className="mono faint" key={g} style={{ padding: "3px 0" }}>
                    {g}
                  </div>
                ))}
              </div>
            )}
            {task.commits && task.commits.length > 0 && (
              <div className="block">
                <h4>{t("task.commits")}</h4>
                {task.commits.map((c) => (
                  <div key={c} className="mono" style={{ padding: "3px 0", color: "var(--text-2)" }} title={c}>
                    {c.length > 44 ? c.slice(0, 43) + "…" : c}
                  </div>
                ))}
              </div>
            )}
            {task.resume && (
              <div className="block">
                <h4>{t("task.resume")}</h4>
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
                <div className="faint resume-on">
                  {task.resume_on === "server" ? t("task.resumeOnServer") : t("task.resumeOn", { machine: task.resume_on || "" })}
                </div>
              </div>
            )}
            {task.worktree && (
              <div className="block">
                <h4>{t("task.worktree")}</h4>
                <div className="mono faint" style={{ fontSize: 11, overflowWrap: "anywhere" }}>
                  {task.worktree}
                </div>
              </div>
            )}
          </aside>
        </div>
      </div>
    </>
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
  async function drop() {
    setBusy(true);
    try {
      await api(`/tasks/${task.id}/cancel`, {});
      toast(t("toast.cancelled"), { sub: task.task });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="block next">
      <div className="label">{t("pull.next")}</div>
      <div className="what">{t("task.next.backlog")}</div>
      {machines && machines.length > 0 && (
        <div className="start-where">
          <MachinePicker value={machine} onChange={setWhere} />
        </div>
      )}
      <button className="btn primary" disabled={busy} onClick={start}>
        <Play size={13} /> {t("task.start")}
      </button>
      <button className="btn quiet" disabled={busy} onClick={drop}>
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

