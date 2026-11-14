import { LayoutGrid, List, Plus } from "lucide-react";
import { useState } from "react";
import { useData, type Status, type TaskLine, type TaskState } from "../api";
import { Label, StatusIcon } from "../components/Status";
import { TaskRow } from "../components/TaskRow";
import { Topbar } from "../components/Topbar";
import { ago, shortRepo } from "../format";
import { t } from "../i18n";
import { link } from "../router";

const groups: { key: string; icon: TaskState; title: () => string; states: TaskState[] }[] = [
  { key: "running", icon: "running", title: () => t("tasks.col.running"), states: ["running", "stopping"] },
  { key: "needs", icon: "needs_human", title: () => t("tasks.col.needs"), states: ["needs_human"] },
  { key: "queued", icon: "queued", title: () => t("tasks.col.queued"), states: ["queued"] },
  { key: "done", icon: "done", title: () => t("tasks.col.done"), states: ["done"] },
  { key: "stopped", icon: "cancelled", title: () => t("tasks.col.stopped"), states: ["not_done", "failed", "cancelled"] },
];

function Card({ task }: { task: TaskLine }) {
  return (
    <a className="card" {...link("/tasks/" + task.id)}>
      <div className="top">
        <StatusIcon state={task.state} size={12} />
        <span>{task.id}</span>
        <span className="when">{ago(task.ended || task.started || task.created)}</span>
      </div>
      <div className="t">{task.task}</div>
      <div className="bottom">
        <span className="label">{shortRepo(task.repo)}</span>
        {task.issue && <span className="label">{task.issue}</span>}
        {task.pr && <Label color="green">PR</Label>}
      </div>
    </a>
  );
}

function saved(): "list" | "board" {
  try {
    return localStorage.getItem("kamar.tasks.view") === "board" ? "board" : "list";
  } catch {
    return "list";
  }
}

export function Tasks({ onNewTask }: { onNewTask: () => void }) {
  const { data: tasks, error } = useData<TaskLine[]>("/tasks?limit=300");
  const { data: status } = useData<Status>("/status");
  const [repo, setRepo] = useState("");
  const [view, setView] = useState(saved);
  const repos = Array.from(new Set([...(status?.repos.map((r) => r.repo) || []), ...(tasks?.map((x) => x.repo) || [])]));
  const shown = (tasks || []).filter((x) => !repo || x.repo === repo);
  function choose(v: "list" | "board") {
    setView(v);
    try {
      localStorage.setItem("kamar.tasks.view", v);
    } catch {
      /* the choice is only remembered where storage works */
    }
  }

  return (
    <>
      <Topbar crumbs={[t("nav.tasks")]}>
        {repos.length > 1 && (
          <select className="select desktop-only" value={repo} onChange={(e) => setRepo(e.target.value)}>
            <option value="">{t("tasks.allRepos")}</option>
            {repos.map((r) => (
              <option key={r}>{r}</option>
            ))}
          </select>
        )}
        <div className="seg">
          <button className={view === "list" ? "on" : ""} onClick={() => choose("list")} aria-label={t("tasks.list")}>
            <List size={14} />
            <span className="desktop-only">{t("tasks.list")}</span>
          </button>
          <button className={view === "board" ? "on" : ""} onClick={() => choose("board")} aria-label={t("tasks.board")}>
            <LayoutGrid size={14} />
            <span className="desktop-only">{t("tasks.board")}</span>
          </button>
        </div>
        <button className="btn primary" onClick={onNewTask}>
          <Plus size={14} /> <span className="desktop-only">{t("task.new")}</span>
        </button>
      </Topbar>
      {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
      {view === "board" ? (
        <div className="scroll" style={{ overflow: "hidden" }}>
          <div className="board">
            {groups.map((g) => {
              const in_ = shown.filter((x) => g.states.includes(x.state));
              return (
                <div className="column" key={g.key}>
                  <div className="column-head">
                    <StatusIcon state={g.icon} />
                    {g.title()} <span className="n">{in_.length}</span>
                  </div>
                  <div className="column-body">
                    {in_.map((x) => (
                      <Card key={x.id} task={x} />
                    ))}
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      ) : (
        <div className="scroll">
          {tasks && shown.length === 0 && (
            <div className="blank">
              <b>{t("tasks.none")}</b>
              <span>{t("tasks.noneHint")}</span>
              <button className="btn" onClick={onNewTask}>
                <Plus size={14} /> {t("task.new")}
              </button>
            </div>
          )}
          {groups.map((g) => {
            const in_ = shown.filter((x) => g.states.includes(x.state));
            if (in_.length === 0) return null;
            return (
              <div key={g.key}>
                <div className="group">
                  <StatusIcon state={g.icon} />
                  {g.title()} <span className="n">{in_.length}</span>
                </div>
                {in_.map((x) => (
                  <TaskRow key={x.id} task={x} live={g.key === "running"} />
                ))}
              </div>
            );
          })}
        </div>
      )}
    </>
  );
}
