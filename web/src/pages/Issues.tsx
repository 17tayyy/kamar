import { Box, Cloud, ExternalLink, Monitor, Search, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { api, useData, type Machine, type TaskState } from "../api";
import { Empty } from "../components/Empty";
import { Keys } from "../components/Keys";
import { Markdown } from "../components/Markdown";
import { GitHubMark } from "../components/RepoChooser";
import { Skeleton } from "../components/Skeleton";
import { StatusIcon, stateName } from "../components/Status";
import { toast } from "../components/Toast";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { t } from "../i18n";
import { scoped, useProject } from "../project";
import { link, navigate, query } from "../router";

export interface IssueLine {
  kind: "github" | "linear";
  ref: string;
  title: string;
  body?: string;
  state: string;
  state_type?: string;
  url: string;
  where: string;
  project?: string;
  author?: string;
  assignee?: string;
  labels?: string[];
  priority?: number;
  priority_label?: string;
  updated: string;
  repo?: string;
  task?: { id: string; state: TaskState };
  handed?: boolean;
}

interface SourceState {
  state: "ok" | "none" | "error";
  problem?: string;
}

interface IssuesData {
  issues: IssueLine[];
  github: SourceState;
  linear: SourceState;
  repos: string[];
}

const tabs = ["all", "linear", "github"] as const;
type Tab = (typeof tabs)[number];

// IssueIcon draws where an issue stands: GitHub's open ring, or Linear's state, from a dashed ring in the backlog to a
// half-filled one once started.
function IssueIcon({ issue }: { issue: IssueLine }) {
  const common = { width: 14, height: 14, viewBox: "0 0 14 14", className: "status-icon", "aria-label": issue.state };
  if (issue.kind === "github")
    return (
      <svg {...common}>
        <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--green)" strokeWidth="1.5" />
        <circle cx="7" cy="7" r="1.6" fill="var(--green)" />
      </svg>
    );
  switch (issue.state_type) {
    case "backlog":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--text-3)" strokeWidth="1.5" strokeDasharray="2.2 2" />
        </svg>
      );
    case "started":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--yellow)" strokeWidth="1.5" />
          <path d="M7 3.4 A3.6 3.6 0 0 1 7 10.6 Z" fill="var(--yellow)" />
        </svg>
      );
    default:
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--text-2)" strokeWidth="1.5" />
        </svg>
      );
  }
}

function sourceName(kind: IssueLine["kind"]) {
  return kind === "github" ? "GitHub" : "Linear";
}

// priorityTag shows Linear's urgent and high priorities, the ones worth seeing in a list.
function PriorityTag({ issue }: { issue: IssueLine }) {
  if (!issue.priority || issue.priority > 2) return null;
  return <span className={"tag tint " + (issue.priority === 1 ? "red" : "orange")}>{issue.priority_label}</span>;
}

function IssueRow({ issue, onOpen }: { issue: IssueLine; onOpen: () => void }) {
  const who = issue.assignee ? t("issues.assigned", { who: issue.assignee }) : issue.author ? t("issues.by", { who: issue.author }) : "";
  const sub = [issue.kind === "linear" ? issue.state : "", issue.project || "", (issue.labels || []).join(", "), who].filter(Boolean).join(" · ");
  return (
    <button className="row tall issue-row" onClick={onOpen}>
      <IssueIcon issue={issue} />
      <span className="id">{issue.kind === "github" ? "#" + issue.ref.split("#")[1] : issue.ref}</span>
      <div className="lines">
        <div className="title">{issue.title}</div>
        {sub && <div className="sub">{sub}</div>}
      </div>
      <div className="end">
        <PriorityTag issue={issue} />
        {issue.task && (
          <span className="tag" title={t("issues.hasTask")}>
            <StatusIcon state={issue.task.state} size={12} /> {stateName(issue.task.state)}
          </span>
        )}
        <span className="date">{ago(issue.updated)}</span>
      </div>
    </button>
  );
}

export function Issues() {
  const project = useProject();
  const [tab, setTab] = useState<Tab>((query("source") as Tab) || "all");
  const [filter, setFilter] = useState("");
  const [open, setOpen] = useState<IssueLine>();
  const { data, error } = useData<IssuesData>(scoped("/issues", project));
  const shown = useMemo(() => {
    const q = filter.trim().toLowerCase();
    return (data?.issues || []).filter(
      (i) =>
        (tab === "all" || i.kind === tab) && (!q || [i.ref, i.title, i.where, i.project || "", ...(i.labels || [])].some((s) => s.toLowerCase().includes(q))),
    );
  }, [data, tab, filter]);
  const groups = useMemo(() => {
    const by = new Map<string, IssueLine[]>();
    for (const i of shown) {
      const key = i.kind + ":" + i.where;
      by.set(key, [...(by.get(key) || []), i]);
    }
    return Array.from(by.entries()).map(([key, items]) => ({ key, kind: items[0].kind, where: items[0].where, items }));
  }, [shown]);
  const none = data && data.github.state === "none" && data.linear.state === "none";
  const problems = data ? (["linear", "github"] as const).filter((k) => data[k].state === "error" || (data[k].state === "ok" && data[k].problem)) : [];

  return (
    <>
      <Topbar crumbs={[t("nav.issues")]}>
        <div className="seg">
          {tabs.map((s) => (
            <button
              key={s}
              className={s === tab ? "on" : ""}
              onClick={() => {
                setTab(s);
                navigate("/issues" + (s === "all" ? "" : "?source=" + s), true);
              }}
            >
              {s === "all" ? t("issues.all") : sourceName(s)}
            </button>
          ))}
        </div>
      </Topbar>
      <div className="scroll">
        {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
        {!data && !error && <Skeleton />}
        {none && (
          <Empty kind="search" title={t("issues.connect")} desc={t("issues.connectHint")}>
            <a className="btn" {...link("/settings/keys")}>
              {t("issues.toKeys")}
            </a>
          </Empty>
        )}
        {data && !none && (
          <>
            <div className="issues-tools">
              <label className="filter">
                <Search size={14} className="faint" />
                <input placeholder={t("issues.search")} value={filter} onChange={(e) => setFilter(e.target.value)} />
              </label>
            </div>
            {problems.map((k) => (
              <div key={k} className="error" style={{ margin: "6px 14px" }}>
                {t("issues.failed", { source: sourceName(k), why: data[k].problem || "" })}
              </div>
            ))}
            {groups.length === 0 && <Empty kind="calm" title={t("issues.none")} desc={t("issues.noneHint")} />}
            <div className="list">
              {groups.map((g) => (
                <div key={g.key}>
                  <div className="group">
                    {g.kind === "github" ? <GitHubMark /> : <span className="linear-mark">L</span>}
                    {g.where} <span className="n">{g.items.length}</span>
                  </div>
                  {g.items.map((i) => (
                    <IssueRow key={i.ref} issue={i} onOpen={() => setOpen(i)} />
                  ))}
                </div>
              ))}
            </div>
          </>
        )}
      </div>
      {open && data && <IssueDialog issue={open} repos={data.repos} onClose={() => setOpen(undefined)} />}
    </>
  );
}

// IssueDialog shows an issue and makes a task of it: on its repository or the one the user picks, there or on one of
// their computers, started now or left in the backlog.
function IssueDialog({ issue, repos, onClose }: { issue: IssueLine; repos: string[]; onClose: () => void }) {
  const [repo, setRepo] = useState(issue.repo || (repos.length === 1 ? repos[0] : ""));
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: me } = useData<{ machine?: string }>("/me");
  const [where, setWhere] = useState<string>();
  const machine = where ?? me?.machine ?? "";
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  async function take(start: boolean) {
    if (!repo || busy) return;
    setBusy(true);
    setError(undefined);
    try {
      const got = await api<{ id: string }>("/issues/take", { ref: issue.ref, repo, start, machine: machine || "server" });
      toast(start ? t("toast.taskQueued") : t("toast.taskBacklog"), { sub: issue.title });
      onClose();
      navigate("/tasks/" + got.id);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="dialog issue-dialog" role="dialog" aria-label={issue.title}>
        <div className="dialog-head">
          {issue.kind === "github" ? <GitHubMark /> : <span className="linear-mark">L</span>}
          <span>{issue.where}</span>
          <span className="faint">›</span>
          <span style={{ color: "var(--text)" }}>{issue.kind === "github" ? "#" + issue.ref.split("#")[1] : issue.ref}</span>
          <button className="icon-btn close" onClick={onClose} aria-label={t("common.close")}>
            <X size={15} />
          </button>
        </div>
        <div className="dialog-body issue-body">
          <h2 className="issue-title">{issue.title}</h2>
          <div className="issue-meta">
            <IssueIcon issue={issue} />
            <span>{issue.kind === "github" && issue.state === "open" ? t("issues.openState") : issue.state}</span>
            {issue.project && <span className="faint">{issue.project}</span>}
            <PriorityTag issue={issue} />
            {(issue.labels || []).map((l) => (
              <span key={l} className="tag">
                {l}
              </span>
            ))}
            <a className="link" href={issue.url} target="_blank" rel="noreferrer">
              <ExternalLink size={12} /> {t("issues.open", { source: sourceName(issue.kind) })}
            </a>
          </div>
          <div className="issue-text">{issue.body ? <Markdown text={issue.body} /> : <p className="faint">{t("issues.noBody")}</p>}</div>
          {issue.task && (
            <a className="issue-task" {...link("/tasks/" + issue.task.id)} onClick={onClose}>
              <StatusIcon state={issue.task.state} size={13} />
              {t("issues.hasTask")} · {stateName(issue.task.state)}
            </a>
          )}
          <p className="faint issue-quiet">{issue.handed ? t("issues.handed") : t("issues.quiet")}</p>
        </div>
        <div className="dialog-props">
          <label className={"pill" + (repo ? " on" : "")}>
            <Box size={13} />
            <select value={repo} onChange={(e) => setRepo(e.target.value)}>
              {!repo && <option value="">{t("issues.pickRepo")}</option>}
              {repos.map((r) => (
                <option key={r}>{r}</option>
              ))}
            </select>
          </label>
          {machines && machines.length > 0 && (
            <label className="pill" title={t("where.title")}>
              {machine ? <Monitor size={13} /> : <Cloud size={13} />}
              <select value={machine} onChange={(e) => setWhere(e.target.value)}>
                <option value="">{t("where.server")}</option>
                {machines.map((m) => (
                  <option key={m.name} value={m.name}>
                    {m.online ? m.name : t("where.off", { name: m.name })}
                  </option>
                ))}
              </select>
            </label>
          )}
        </div>
        {error && (
          <div style={{ padding: "0 16px 12px" }}>
            <div className="error">{error}</div>
          </div>
        )}
        <div className="dialog-foot">
          <span className="hint">
            <Keys k={["Esc"]} /> {t("common.close")}
          </span>
          <div className="right">
            <button className="btn" disabled={busy || !repo} onClick={() => take(true)} title={t("task.createStartHint")}>
              {t("task.createStart")}
            </button>
            <button className="btn primary" disabled={busy || !repo} onClick={() => take(false)}>
              {t("task.create")}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
