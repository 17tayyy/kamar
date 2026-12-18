import { ArrowDown, ArrowUpToLine, Copy, ExternalLink, GitPullRequest, Link2, Monitor, Play, RotateCcw, Square, Trash2, Zap } from "lucide-react";
import { useEffect, useState } from "react";
import { api, changed, type Outlook, type TaskLine } from "../api";
import { useAgentParts } from "../agents";
import { at, clock, shortRepo, stopText, whyText } from "../format";
import { t } from "../i18n";
import { link, navigate } from "../router";
import { Ago } from "./Ago";
import { contextMenu } from "./ContextMenu";
import { copyLink } from "./Menu";
import { Pick, type Selection } from "./Selection";
import { PullIcon, StatusIcon, Tag } from "./Status";
import { openStart, StartChips } from "./StartPanel";
import { stopTask } from "./StopTask";
import { movable, moveTask } from "./MoveTask";
import { PlaceIcon, placeName } from "./MachinePicker";
import { later, toast } from "./Toast";

const ended = (s: string) => ["done", "not_done", "needs_human", "failed", "cancelled"].includes(s);

// TaskItems are what a task can do, on a right click on it wherever it is listed.
export function TaskItems({ task, close }: { task: TaskLine; close: () => void }) {
  const run = (what: () => Promise<unknown>) => async () => {
    close();
    try {
      await what();
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  };
  const pr = task.pr ? /github\.com\/([^/]+)\/([^/]+)\/pull\/(\d+)/.exec(task.pr) : null;
  const removable = !["queued", "running", "waiting", "stopping"].includes(task.state);
  return (
    <>
      <button
        role="menuitem"
        onClick={() => {
          close();
          navigate("/tasks/" + task.id);
        }}
      >
        <ExternalLink size={13} /> {t("ctx.open")}
      </button>
      {task.state === "backlog" && (
        <button role="menuitem" onClick={run(() => api(`/tasks/${task.id}/start`, {}).then(() => toast(t("toast.taskQueued"), { sub: task.task })))}>
          <Play size={13} /> {t("task.start")}
        </button>
      )}
      {task.state === "backlog" && (
        <>
          <button
            role="menuitem"
            onClick={() => {
              close();
              openStart(task);
            }}
          >
            <Zap size={13} /> {t("start.open")}
          </button>
          <button role="menuitem" onClick={run(() => api(`/tasks/${task.id}/start-mode`, { move: "top" }))}>
            <ArrowUpToLine size={13} /> {t("start.top")}
          </button>
          <button role="menuitem" onClick={run(() => api(`/tasks/${task.id}/start-mode`, { move: "down" }))}>
            <ArrowDown size={13} /> {t("start.down")}
          </button>
        </>
      )}
      {movable(task) && (
        <button
          role="menuitem"
          onClick={() => {
            close();
            moveTask(task);
          }}
        >
          <Monitor size={13} /> {t("move.open")}
        </button>
      )}
      {(task.state === "queued" || task.state === "running" || task.state === "waiting" || task.state === "needs_human") && (
        <button
          role="menuitem"
          className="danger"
          onClick={() => {
            close();
            stopTask(task);
          }}
        >
          <Square size={12} /> {task.state === "running" ? t("task.stop") : task.state === "queued" ? t("task.cancel") : t("task.cancelWaiting")}
        </button>
      )}
      {ended(task.state) && (
        <button
          role="menuitem"
          onClick={run(() => api<{ id: string }>(`/tasks/${task.id}/duplicate`, { start: true }).then((o) => toast(t("task.retried"), { open: () => navigate("/tasks/" + o.id) })))}
        >
          <RotateCcw size={13} /> {t("task.retry")}
        </button>
      )}
      {pr && (
        <button
          role="menuitem"
          onClick={() => {
            close();
            navigate(`/pulls/${pr[1]}/${pr[2]}/${pr[3]}`);
          }}
        >
          <GitPullRequest size={13} /> {t("ctx.seePull")}
        </button>
      )}
      <div className="menu-sep" />
      <button
        role="menuitem"
        onClick={run(() =>
          api<{ id: string }>(`/tasks/${task.id}/duplicate`, { start: false }).then((o) => toast(t("task.duplicated"), { open: () => navigate("/tasks/" + o.id) })),
        )}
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
            });
          }}
        >
          <Trash2 size={13} /> {t("task.delete")}
        </button>
      )}
    </>
  );
}

// useTick re-renders every second while on, for clocks that run.
export function useTick(on: boolean) {
  const [, set] = useState(0);
  useEffect(() => {
    if (!on) return;
    const timer = window.setInterval(() => set((n) => n + 1), 1000);
    return () => window.clearInterval(timer);
  }, [on]);
}

// TaskRow is a task in a list: where it stands, what it asked for and, while it runs, what its agent does now and
// for how long.
export function TaskRow({ task, live, verb, sel, outlook }: { task: TaskLine; live?: boolean; verb?: string; sel?: Selection; outlook?: Outlook }) {
  const parts = useAgentParts(task.id);
  const running = task.state === "running";
  const last = live && running ? [...parts].reverse().find((p) => p.kind === "tool" || p.text) : undefined;
  const [stopping, setStopping] = useState(false);
  useTick(running && !!live);
  const stop = task.state !== "waiting" && task.state !== "done" && stopText(task);
  const why = task.state === "waiting" ? whyText(task.question) : task.state !== "done" && (stop || whyText(task.why));
  const plan = running && task.plan_until ? t("tasks.planWait", { at: at(task.plan_until) }) : "";
  const second = plan ? "" : last ? `${last.tool || ""} ${last.kind === "tool" ? last.detail || "" : last.text || ""}`.trim() : "";
  const tall = !!(plan || second || why);
  return (
    <a
      className={"row" + (tall ? " tall" : "") + (sel?.has(task.id) ? " selected" : "")}
      {...link("/tasks/" + task.id)}
      {...contextMenu((close) => <TaskItems task={task} close={close} />)}
    >
      {verb && <span className="verb hot lead">{verb}</span>}
      <Pick id={task.id} sel={sel}>
        <StatusIcon state={task.state} />
      </Pick>
      <span className="id task-id">{task.id}</span>
      <div className="lines">
        <div className="title">{task.task}</div>
        {second && (
          <div className="activity" key={second}>
            <span>{second}</span>
          </div>
        )}
        {plan && <div className="sub">{plan}</div>}
        {!plan && !second && why && <div className={"sub" + (stop ? " stop-why" : "")}>{why}</div>}
      </div>
      <div className="end">
        {running && (
          <button
            className="btn quiet hover-only danger"
            disabled={stopping}
            onClick={(e) => {
              e.preventDefault();
              stopTask(task, () => setStopping(true));
            }}
          >
            <Square size={11} /> {t("task.stop")}
          </button>
        )}
        {task.state === "backlog" && (
          <span className="row-chips">
            <StartChips task={task} outlook={outlook} />
          </span>
        )}
        {task.issue && <Tag>{task.issue}</Tag>}
        <Tag>{shortRepo(task.repo)}</Tag>
        {task.machine && (
          <Tag title={t("prop.machine") + ": " + placeName(task.machine)}>
            <PlaceIcon machine={task.machine} size={11} /> {placeName(task.machine)}
          </Tag>
        )}
        {task.pr && <PullIcon state={task.pr_state || "open"} size={14} />}
        {running && live ? (
          <span className="working">
            <span className="pulse" style={{ width: 5, height: 5, borderRadius: 3, background: "var(--yellow)" }} />
            {clock(task.started)}
          </span>
        ) : (
          <Ago at={task.ended || task.started || task.created} />
        )}
      </div>
    </a>
  );
}
