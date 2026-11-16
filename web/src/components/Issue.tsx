import { Box, Cloud, ExternalLink, Monitor, X } from "lucide-react";
import { useEffect, useState } from "react";
import { api, useData, type Machine, type TaskState } from "../api";
import { ago, shortRepo } from "../format";
import { t } from "../i18n";
import { navigate } from "../router";
import { Keys } from "./Keys";
import { Markdown } from "./Markdown";
import { askAbout } from "../pages/Pulls";
import { Orbit } from "./Orbit";
import { GitHubMark } from "./RepoChooser";
import { Tag } from "./Status";
import { toast } from "./Toast";

// The issues the user might hand to kamar, from GitHub and Linear, wait in the tasks' backlog as cards of their own:
// nothing runs until the user starts one, which makes it a task.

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

export interface SourceState {
  state: "ok" | "none" | "error";
  problem?: string;
}

export interface IssuesData {
  issues: IssueLine[];
  github: SourceState;
  linear: SourceState;
  repos: string[];
}

// IssueIcon draws where an issue stands: GitHub's open ring, or Linear's state, from a dashed ring in the backlog to a
// half-filled one once started.
export function IssueIcon({ issue }: { issue: IssueLine }) {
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

export function sourceName(kind: IssueLine["kind"]) {
  return kind === "github" ? "GitHub" : "Linear";
}

// priorityTag shows Linear's urgent and high priorities, the ones worth seeing in a list.
function PriorityTag({ issue }: { issue: IssueLine }) {
  if (!issue.priority || issue.priority > 2) return null;
  return <span className={"tag tint " + (issue.priority === 1 ? "red" : "orange")}>{issue.priority_label}</span>;
}

export function SourceMark({ kind }: { kind: IssueLine["kind"] }) {
  return kind === "github" ? <GitHubMark /> : <span className="linear-mark">L</span>;
}

function shortRef(issue: IssueLine) {
  return issue.kind === "github" ? "#" + issue.ref.split("#")[1] : issue.ref;
}

// IssueRow is an issue in the tasks' list, under the backlog.
export function IssueRow({ issue, onOpen }: { issue: IssueLine; onOpen: () => void }) {
  const who = issue.assignee ? t("issues.assigned", { who: issue.assignee }) : issue.author ? t("issues.by", { who: issue.author }) : "";
  const sub = [issue.kind === "linear" ? issue.state : "", issue.project || "", (issue.labels || []).join(", "), who].filter(Boolean).join(" · ");
  return (
    <button className="row tall issue-row" onClick={onOpen}>
      <IssueIcon issue={issue} />
      <span className="id">{shortRef(issue)}</span>
      <div className="lines">
        <div className="title">{issue.title}</div>
        {sub && <div className="sub">{sub}</div>}
      </div>
      <div className="end">
        <PriorityTag issue={issue} />
        <span className="tag issue-where">
          <SourceMark kind={issue.kind} /> {issue.kind === "github" ? shortRepo(issue.where) : issue.where}
        </span>
        <span className="date">{ago(issue.updated)}</span>
      </div>
    </button>
  );
}

// IssueCard is an issue on the tasks' board, in the backlog's column.
export function IssueCard({ issue, onOpen }: { issue: IssueLine; onOpen: () => void }) {
  return (
    <button className="tcard issue-card" onClick={onOpen}>
      <div className="top">
        <IssueIcon issue={issue} />
        <span>{shortRef(issue)}</span>
        <span className="when">{ago(issue.updated)}</span>
      </div>
      <div className="t">{issue.title}</div>
      <div className="bottom">
        <Tag>
          <SourceMark kind={issue.kind} /> {issue.kind === "github" ? shortRepo(issue.where) : issue.where}
        </Tag>
        <PriorityTag issue={issue} />
      </div>
    </button>
  );
}

// IssueDialog shows an issue and starts it: it makes a task of it, on its repository or the one the user picks, on
// kamar's server or one of the user's computers.
export function IssueDialog({ issue, repos, onClose }: { issue: IssueLine; repos: string[]; onClose: () => void }) {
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

  async function start() {
    if (!repo || busy) return;
    setBusy(true);
    setError(undefined);
    try {
      const got = await api<{ id: string }>("/issues/take", { ref: issue.ref, repo, start: true, machine: machine || "server" });
      toast(t("toast.taskQueued"), { sub: issue.title });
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
          <SourceMark kind={issue.kind} />
          <span>{issue.where}</span>
          <span className="faint">›</span>
          <span style={{ color: "var(--text)" }}>{shortRef(issue)}</span>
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
            <button
              className="btn"
              onClick={() => {
                onClose();
                askAbout([{ kind: issue.kind === "github" ? "issue" : "linear", ref: issue.ref, title: issue.title }]);
              }}
            >
              <Orbit size={14} /> {t("strange.ask")}
            </button>
            <button className="btn primary" disabled={busy || !repo} onClick={start}>
              {t("issues.start")}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
