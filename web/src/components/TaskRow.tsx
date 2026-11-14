import { GitPullRequest, Square } from "lucide-react";
import { useState } from "react";
import { api, type TaskLine } from "../api";
import { useAgentParts } from "../agents";
import { ago, shortRepo } from "../format";
import { t } from "../i18n";
import { link } from "../router";
import { StatusIcon } from "./Status";

// TaskRow is a task in a list: where it stands, what it asked for and, while it runs, what its agent does now.
export function TaskRow({ task, live }: { task: TaskLine; live?: boolean }) {
  const parts = useAgentParts(task.id);
  const last = live ? [...parts].reverse().find((p) => p.kind === "tool" || p.text) : undefined;
  const [stopping, setStopping] = useState(false);
  const running = task.state === "running";
  const why = task.state !== "done" && task.why;
  return (
    <a className={"row" + (last || why ? " tall" : "")} {...link("/tasks/" + task.id)}>
      <span style={{ marginTop: last || why ? 2 : 0 }}>
        <StatusIcon state={task.state} />
      </span>
      <span className="id" style={{ marginTop: last || why ? 1 : 0 }}>
        {task.id}
      </span>
      <div className="lines">
        <div className="title">{task.task}</div>
        {last && (
          <div className="activity">
            <span>{last.kind === "tool" ? `${last.tool} ${last.detail || ""}` : last.text}</span>
          </div>
        )}
        {!last && why && <div className="sub">{why}</div>}
      </div>
      <div className="end">
        {running && (
          <button
            className="btn quiet hover-only danger"
            disabled={stopping}
            onClick={async (e) => {
              e.preventDefault();
              setStopping(true);
              await api(`/tasks/${task.id}/cancel`, {}).catch(() => setStopping(false));
            }}
          >
            <Square size={11} /> {t("task.stop")}
          </button>
        )}
        {task.issue && <span className="label">{task.issue}</span>}
        <span className="label desktop-only">{shortRepo(task.repo)}</span>
        {task.pr && <GitPullRequest size={14} color="var(--green)" />}
        <span className="date">{ago(task.ended || task.started || task.created)}</span>
      </div>
    </a>
  );
}
