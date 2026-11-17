import { GitPullRequest, LayoutGrid, List, Play, Plus, Search, Square, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { api, useData, usePaged, type Status, type TaskLine, type TaskState } from "../api";
import { More } from "../components/More";
import { IssueCard, IssueDialog, IssueRow, sourceName, type IssueLine, type IssuesData } from "../components/Issue";
import { Orbit } from "../components/Orbit";
import { SelectionBar, useSelection } from "../components/Selection";
import { later, toast } from "../components/Toast";
import { scoped, useProject } from "../project";
import { askAbout } from "./Pulls";
import { Empty } from "../components/Empty";
import { Keys } from "../components/Keys";
import { Skeleton } from "../components/Skeleton";
import { PullIcon, StatusIcon, Tag } from "../components/Status";
import { TaskItems, TaskRow } from "../components/TaskRow";
import { Topbar } from "../components/Topbar";
import { ago, shortRepo } from "../format";
import { t, tn } from "../i18n";
import { link } from "../router";
import { contextMenu } from "../components/ContextMenu";

// The columns go the way work does: waiting in the backlog, queued, running, needing the user, its pull request in
// review, done once merged, and what stopped short, last.
const groups: { key: string; icon: TaskState | "review"; title: () => string; has: (x: TaskLine) => boolean }[] = [
  { key: "backlog", icon: "backlog", title: () => t("tasks.col.backlog"), has: (x) => x.state === "backlog" },
  { key: "queued", icon: "queued", title: () => t("tasks.col.queued"), has: (x) => x.state === "queued" },
  { key: "running", icon: "running", title: () => t("tasks.col.running"), has: (x) => x.state === "running" || x.state === "stopping" },
  { key: "needs", icon: "needs_human", title: () => t("tasks.col.needs"), has: (x) => x.state === "needs_human" || x.state === "waiting" },
  { key: "review", icon: "review", title: () => t("tasks.col.review"), has: inReview },
  { key: "done", icon: "done", title: () => t("tasks.col.done"), has: (x) => x.state === "done" && !inReview(x) && x.pr_state !== "closed" },
  {
    key: "stopped",
    icon: "cancelled",
    title: () => t("tasks.col.stopped"),
    has: (x) => ["not_done", "failed", "cancelled"].includes(x.state) || (x.state === "done" && x.pr_state === "closed"),
  },
];

// inReview says whether a done task's pull request waits for a merge: open, a draft, or one kamar does not follow.
function inReview(x: TaskLine): boolean {
  return x.state === "done" && !!x.pr && x.pr_state !== "merged" && x.pr_state !== "closed";
}

function GroupIcon({ icon }: { icon: TaskState | "review" }) {
  return icon === "review" ? <GitPullRequest size={14} color="var(--green)" /> : <StatusIcon state={icon} />;
}

function Card({ task }: { task: TaskLine }) {
  return (
    <a className="tcard" {...link("/tasks/" + task.id)} {...contextMenu((close) => <TaskItems task={task} close={close} />)}>
      <div className="top">
        <StatusIcon state={task.state} size={12} />
        <span>{task.id}</span>
        <span className="when">{ago(task.ended || task.started || task.created)}</span>
      </div>
      <div className="t">{task.task}</div>
      <div className="bottom">
        <Tag>{shortRepo(task.repo)}</Tag>
        {task.issue && <Tag>{task.issue}</Tag>}
        {task.pr && <PullIcon state={task.pr_state || "open"} size={13} />}
      </div>
    </a>
  );
}

const afterTask = (x: TaskLine) => x.id;

function saved(): "list" | "board" {
  try {
    return localStorage.getItem("kamar.tasks.view") === "board" ? "board" : "list";
  } catch {
    return "list";
  }
}

export function Tasks({ onNewTask }: { onNewTask: () => void }) {
  const project = useProject();
  const [q, setQ] = useState("");
  const [words, setWords] = useState("");
  const [repo, setRepo] = useState("");
  useEffect(() => {
    const timer = window.setTimeout(() => setWords(q.trim()), 250);
    return () => window.clearTimeout(timer);
  }, [q]);
  const filters = new URLSearchParams({ q: words, repo }).toString();
  const paged = usePaged<TaskLine>(scoped("/tasks?" + filters, project), afterTask, 60);
  const { data: backlog } = useData<TaskLine[]>(scoped("/tasks?state=backlog&limit=200&" + filters, project));
  const tasks = paged.items && [...(backlog || []).filter((b) => !paged.items!.some((x) => x.id === b.id)), ...paged.items];
  const error = paged.error;
  const { data: status } = useData<Status>(scoped("/status", project));
  const { data: issueData } = useData<IssuesData>(scoped("/issues", project));
  const [open, setOpen] = useState<IssueLine>();
  const [view, setView] = useState(saved);
  const repos = Array.from(new Set([...(status?.repos.map((r) => r.repo) || []), ...(tasks?.map((x) => x.repo) || [])]));
  const shown = tasks || [];
  // The issues without a task wait in the backlog, after its tasks; one with a task shows as that task.
  const issues = (issueData?.issues || []).filter(
    (i) => !i.task && (!repo || i.repo === repo) && (!words || words.toLowerCase().split(/\s+/).every((w) => (i.title + " " + i.ref).toLowerCase().includes(w))),
  );
  const problems = issueData ? (["linear", "github"] as const).filter((k) => issueData[k].state === "error") : [];
  const listed = groups.flatMap((g) => shown.filter(g.has));
  const sel = useSelection(view === "list" ? listed.map((x) => x.id) : []);
  const picked = listed.filter((x) => sel.has(x.id));
  const stoppable = picked.filter((x) => x.state === "backlog" || x.state === "queued" || x.state === "running");
  const startable = picked.filter((x) => x.state === "backlog");
  const removable = picked.filter((x) => !["queued", "running", "waiting", "stopping"].includes(x.state));
  function choose(v: "list" | "board") {
    setView(v);
    try {
      localStorage.setItem("kamar.tasks.view", v);
    } catch {
      /* remembered only where storage works */
    }
  }

  return (
    <>
      <Topbar crumbs={[t("nav.tasks")]}>
        <div className="seg inline">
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
          <Plus size={14} /> <span className="desktop-only">{t("task.new")}</span> <span className="desktop-only"><Keys k={["C"]} /></span>
        </button>
      </Topbar>
      <div className="list-tools">
        <label className="list-search">
          <Search size={13} className="faint" />
          <input type="search" placeholder={t("tasks.search")} value={q} onChange={(e) => setQ(e.target.value)} />
        </label>
        {repos.length > 1 && (
          <select className="select" value={repo} onChange={(e) => setRepo(e.target.value)} aria-label={t("prop.repo")}>
            <option value="">{t("tasks.allRepos")}</option>
            {repos.map((r) => (
              <option key={r}>{r}</option>
            ))}
          </select>
        )}
      </div>
      {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
      {!tasks && !error && <Skeleton />}
      {problems.map((k) => (
        <div key={k} className="error" style={{ margin: "10px 14px 0" }}>
          {t("issues.failed", { source: sourceName(k), why: issueData?.[k].problem || "" })}
        </div>
      ))}
      {tasks && shown.length === 0 && issues.length === 0 && (
        <Empty kind="tasks" title={t("tasks.none")} desc={t("tasks.noneHint")}>
          <button className="btn primary" onClick={onNewTask}>
            <Plus size={14} /> {t("task.new")} <Keys k={["C"]} />
          </button>
        </Empty>
      )}
      {tasks && (shown.length > 0 || issues.length > 0) &&
        (view === "board" ? (
          <div className="scroll" style={{ overflow: "hidden" }}>
            <div className="board">
              {groups.map((g) => {
                const in_ = shown.filter(g.has);
                const waiting = g.key === "backlog" ? issues : [];
                return (
                  <div className="column" key={g.key}>
                    <div className="column-head">
                      <GroupIcon icon={g.icon} />
                      {g.title()} <span className="n">{in_.length + waiting.length}</span>
                    </div>
                    <div className="column-body">
                      {in_.map((x) => (
                        <Card key={x.id} task={x} />
                      ))}
                      {waiting.map((i) => (
                        <IssueCard key={i.ref} issue={i} onOpen={() => setOpen(i)} />
                      ))}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        ) : (
          <div className="scroll">
            <div className="list">
              {groups.map((g) => {
                const in_ = shown.filter(g.has);
                const waiting = g.key === "backlog" ? issues : [];
                if (in_.length === 0 && waiting.length === 0) return null;
                return (
                  <div key={g.key}>
                    <div className="group">
                      <GroupIcon icon={g.icon} />
                      {g.title()} <span className="n">{in_.length + waiting.length}</span>
                    </div>
                    {in_.map((x) => (
                      <TaskRow key={x.id} task={x} live={g.key === "running"} sel={sel} />
                    ))}
                    {waiting.map((i) => (
                      <IssueRow key={i.ref} issue={i} onOpen={() => setOpen(i)} />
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
        <button className="btn" onClick={() => askAbout(picked.map((x) => ({ kind: "task", ref: x.id, title: x.task })))}>
          <Orbit size={14} /> {t("strange.ask")}
        </button>
        {startable.length > 0 && (
          <button
            className="btn"
            onClick={() => {
              const ids = startable.map((x) => x.id);
              sel.clear();
              Promise.all(ids.map((id) => api(`/tasks/${id}/start`, {})))
                .then(() => toast(tn("select.started", ids.length)))
                .catch((e) => toast((e as Error).message, { kind: "error" }));
            }}
          >
            <Play size={11} /> {tn("select.start", startable.length)}
          </button>
        )}
        {removable.length > 0 && (
          <button
            className="btn quiet danger"
            onClick={() => {
              const ids = removable.map((x) => x.id);
              sel.clear();
              later(tn("select.deleting", ids.length), () => Promise.all(ids.map((id) => api(`/tasks/${id}/delete`, {}))));
            }}
          >
            <Trash2 size={11} /> {tn("select.delete", removable.length)}
          </button>
        )}
        {stoppable.length > 0 && (
          <button
            className="btn quiet danger"
            onClick={() => {
              const ids = stoppable.map((x) => x.id);
              sel.clear();
              later(tn("select.stopping", ids.length), () => Promise.all(ids.map((id) => api(`/tasks/${id}/cancel`, {}))));
            }}
          >
            <Square size={11} /> {tn("select.stop", stoppable.length)}
          </button>
        )}
      </SelectionBar>
    </>
  );
}
