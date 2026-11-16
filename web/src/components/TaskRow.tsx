import { Monitor, Square } from "lucide-react";
import { useEffect, useState } from "react";
import { api, type TaskLine } from "../api";
import { useAgentParts } from "../agents";
import { ago, clock, shortRepo, whyText } from "../format";
import { t } from "../i18n";
import { link } from "../router";
import { Pick, type Selection } from "./Selection";
import { PullIcon, StatusIcon, Tag } from "./Status";
import { toast } from "./Toast";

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
export function TaskRow({ task, live, verb, sel }: { task: TaskLine; live?: boolean; verb?: string; sel?: Selection }) {
  const parts = useAgentParts(task.id);
  const running = task.state === "running";
  const last = live && running ? [...parts].reverse().find((p) => p.kind === "tool" || p.text) : undefined;
  const [stopping, setStopping] = useState(false);
  useTick(running && !!live);
  const why = task.state === "waiting" ? task.question : task.state !== "done" && whyText(task.why);
  const second = last ? `${last.tool || ""} ${last.kind === "tool" ? last.detail || "" : last.text || ""}`.trim() : "";
  const tall = !!(second || why);
  return (
    <a className={"row" + (tall ? " tall" : "") + (sel?.has(task.id) ? " selected" : "")} {...link("/tasks/" + task.id)}>
      {verb && <span className="verb hot lead">{verb}</span>}
      <Pick id={task.id} sel={sel}>
        <StatusIcon state={task.state} />
      </Pick>
      <span className="id">{task.id}</span>
      <div className="lines">
        <div className="title">{task.task}</div>
        {second && (
          <div className="activity" key={second}>
            <span>{second}</span>
          </div>
        )}
        {!second && why && <div className="sub">{why}</div>}
      </div>
      <div className="end">
        {running && (
          <button
            className="btn quiet hover-only danger"
            disabled={stopping}
            onClick={async (e) => {
              e.preventDefault();
              setStopping(true);
              try {
                await api(`/tasks/${task.id}/cancel`, {});
                toast(t("toast.stopping"), { sub: task.task });
              } catch (err) {
                setStopping(false);
                toast((err as Error).message, { kind: "error" });
              }
            }}
          >
            <Square size={11} /> {t("task.stop")}
          </button>
        )}
        {task.issue && <Tag>{task.issue}</Tag>}
        <Tag>{shortRepo(task.repo)}</Tag>
        {task.machine && (
          <Tag title={t("prop.machine") + ": " + task.machine}>
            <Monitor size={11} /> {task.machine}
          </Tag>
        )}
        {task.pr && <PullIcon state={task.pr_state || "open"} size={14} />}
        {running && live ? (
          <span className="working">
            <span className="pulse" style={{ width: 5, height: 5, borderRadius: 3, background: "var(--yellow)" }} />
            {clock(task.started)}
          </span>
        ) : (
          <span className="date">{ago(task.ended || task.started || task.created)}</span>
        )}
      </div>
    </a>
  );
}
