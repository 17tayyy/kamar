import { Bot, CircleCheck, CircleX, ExternalLink, GitPullRequest, Plus, Play, ScanEye, Square, Upload } from "lucide-react";
import { useState, type ReactNode } from "react";
import { api, useData, type Step, type TaskView } from "../api";
import { useAgentParts } from "../agents";
import { Session } from "../components/Session";
import { Label, StatusIcon, stateName } from "../components/Status";
import { Topbar } from "../components/Topbar";
import { ago, at } from "../format";
import { t } from "../i18n";

function Event({ glyph, children, note }: { glyph: ReactNode; children: ReactNode; note?: ReactNode }) {
  return (
    <div className="event">
      <div className="glyph">{glyph}</div>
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
      <Event glyph={<Plus size={14} />}>
        {t("activity.created")} · <span className="faint">{ago(task.created)}</span>
      </Event>
      {task.started && (
        <Event glyph={<Play size={13} />}>
          {t("activity.started")} · <span className="faint">{ago(task.started)}</span>
        </Event>
      )}
      {task.rounds?.map((r) => (
        <div key={r.number}>
          <Event glyph={<Bot size={14} />} note={r.agent_said && <div className="note">{r.agent_said}</div>}>
            <b>{t("activity.agent")}</b> {r.agent_stopped ? t("task.agentStopped", { why: r.agent_stopped }) : t("activity.round", { n: r.number, turns: r.turns })}
            {r.committed_by_kamar && <span className="faint"> · {t("task.committedByKamar")}</span>}
          </Event>
          {r.gates?.map((g) => (
            <Event
              key={g.name}
              glyph={g.passed ? <CircleCheck size={14} color="var(--green)" /> : <CircleX size={14} color="var(--red)" />}
              note={g.output && <div className="gate-output">{g.output}</div>}
            >
              <b className="mono">{g.name}</b> {g.passed ? t("activity.gatePassed") : g.timed_out ? t("activity.gateTimedOut") : t("activity.gateFailed")}
            </Event>
          ))}
          {r.review && (
            <Event
              glyph={<ScanEye size={14} color={r.review.approved ? "var(--green)" : "var(--orange)"} />}
              note={
                (r.review.summary || r.review.findings?.length || r.review.problem) && (
                  <div className="note" style={{ whiteSpace: "normal" }}>
                    {r.review.problem && <div style={{ color: "var(--red)" }}>{r.review.problem}</div>}
                    {r.review.summary && <div>{r.review.summary}</div>}
                    {r.review.findings?.map((f, i) => (
                      <div key={i} style={{ display: "flex", gap: 8, marginTop: 8 }}>
                        <Label color={f.severity === "blocker" ? "red" : f.severity === "major" ? "orange" : undefined}>{f.severity}</Label>
                        <div>
                          <span className="mono faint">
                            {f.file}
                            {f.line ? ":" + f.line : ""}
                          </span>{" "}
                          {f.problem}
                        </div>
                      </div>
                    ))}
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
        <Event glyph={<StatusIcon state={task.state} />} note={task.why && task.state !== "done" && <div className="note">{task.why}</div>}>
          <b>{stateName(task.state)}</b> · <span className="faint">{ago(task.ended)}</span>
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

export function Task({ id }: { id: string }) {
  const { data: task, error } = useData<TaskView>("/tasks/" + id);
  const { data: log } = useData<{ steps: Step[] }>("/tasks/" + id + "/log");
  const live = useAgentParts(task?.id || id);
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<string>();

  async function act(what: "cancel" | "publish") {
    setBusy(true);
    setActionError(undefined);
    try {
      await api(`/tasks/${task!.id}/${what}`, {});
    } catch (e) {
      setActionError((e as Error).message);
    } finally {
      setBusy(false);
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
  const running = task.state === "running" || task.state === "stopping";
  const steps = log?.steps || [];
  return (
    <>
      <Topbar crumbs={crumbs} back="/tasks" />
      <div className="scroll">
        <div className="detail">
          <div className="detail-main">
            <div className="inner">
              <h1>{task.task}</h1>
              <div className="description pre">{task.asked}</div>
              <div className="block-title">{t("task.activity")}</div>
              <Activity task={task} />
              <div className="block-title">
                {t("task.session")} <span className="n">{steps.reduce((n, s) => n + s.parts.length, 0) || ""}</span>
              </div>
              <div className="boxed">
                <Session steps={steps} live={running ? live : []} running={running} />
              </div>
            </div>
          </div>
          <aside className="props">
            <h4>{t("task.properties")}</h4>
            <Prop label={t("prop.status")}>
              <StatusIcon state={task.state} /> {stateName(task.state)}
            </Prop>
            <Prop label={t("prop.repo")}>{task.repo}</Prop>
            {task.issue && <Prop label={t("prop.issue")}>{task.issue}</Prop>}
            <Prop label={t("prop.base")}>
              {task.base ? <span className="mono">{task.base}</span> : <span className="faint">{t("task.baseHint")}</span>}
            </Prop>
            <Prop label={t("prop.pr")}>
              {task.pr ? (
                <a className="link inline" href={task.pr} target="_blank" rel="noreferrer">
                  <GitPullRequest size={13} /> #{task.pr.split("/").pop()} <ExternalLink size={11} />
                </a>
              ) : (
                <span className="faint">{task.wants_pr ? t("prop.prWhenDone") : t("prop.noPR")}</span>
              )}
            </Prop>
            <Prop label={t("prop.created")}>{at(task.created)}</Prop>
            {task.started && <Prop label={t("prop.started")}>{at(task.started)}</Prop>}
            {task.ended && <Prop label={t("prop.ended")}>{at(task.ended)}</Prop>}
            {task.gates && task.gates.length > 0 && (
              <Prop label={t("task.gates")}>
                <span className="mono" style={{ display: "flex", flexDirection: "column", gap: 2 }}>
                  {task.gates.map((g) => (
                    <span key={g}>{g}</span>
                  ))}
                </span>
              </Prop>
            )}
            {task.commits && task.commits.length > 0 && (
              <Prop label={t("task.commits")}>
                <span style={{ display: "flex", flexDirection: "column", gap: 2 }}>
                  {task.commits.map((c) => (
                    <span key={c} className="mono" title={c}>
                      {c.length > 40 ? c.slice(0, 39) + "…" : c}
                    </span>
                  ))}
                  {task.changes && <span className="faint">{task.changes}</span>}
                </span>
              </Prop>
            )}
            {task.worktree && (
              <Prop label={t("task.worktree")}>
                <span className="mono faint" style={{ fontSize: 11 }}>
                  {task.worktree}
                </span>
              </Prop>
            )}
            <div className="actions">
              {(task.state === "queued" || task.state === "running") && (
                <button className="btn danger" disabled={busy} onClick={() => act("cancel")}>
                  <Square size={12} /> {task.state === "running" ? t("task.stop") : t("task.cancel")}
                </button>
              )}
              {task.state === "done" && !task.pr && (
                <button className="btn" disabled={busy} onClick={() => act("publish")}>
                  <Upload size={13} /> {t("task.publish")}
                </button>
              )}
              {actionError && <div className="error">{actionError}</div>}
            </div>
          </aside>
        </div>
      </div>
    </>
  );
}
