import { Box, ExternalLink, X } from "lucide-react";
import { useEffect, useState } from "react";
import { type Overlap, sayOverlaps } from "~/data/act";
import { api, useData } from "~/data/api";
import type { Machine, TaskState } from "~/data/work";
import { ago, short, shortRepo } from "~/work/format";
import { Chip } from "~/components/work/Chip";
import { t } from "~/i18n";
import { navigate } from "~/router";
import { Keys } from "~/components/work/Keys";
import { Markdown } from "~/components/work/Markdown";
import { GitHubMark } from "~/components/work/RepoChooser";
import { MachinePicker, useHome } from "~/components/work/MachinePicker";
import { Select } from "~/components/work/Select";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { cn } from "~/lib/utils";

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
  creator?: string;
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
        <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--success-foreground)" strokeWidth="1.5" />
        <circle cx="7" cy="7" r="1.6" fill="var(--success-foreground)" />
      </svg>
    );
  switch (issue.state_type) {
    case "backlog":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--muted-foreground)" strokeWidth="1.5" strokeDasharray="2.2 2" />
        </svg>
      );
    case "started":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--warning-foreground)" strokeWidth="1.5" />
          <path d="M7 3.4 A3.6 3.6 0 0 1 7 10.6 Z" fill="var(--warning-foreground)" />
        </svg>
      );
    default:
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--muted-foreground)" strokeWidth="1.5" />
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
  return (
    <span
      className={cn(
        "inline-flex h-5 max-w-full items-center gap-1 truncate rounded-md border px-1.5 font-medium text-2xs text-muted-foreground " +
          (issue.priority === 1 ? "text-destructive-foreground" : "text-warning-foreground"),
      )}
    >
      {issue.priority_label}
    </span>
  );
}

export function SourceMark({ kind }: { kind: IssueLine["kind"] }) {
  return kind === "github" ? (
    <GitHubMark />
  ) : (
    <span className="inline-flex items-center justify-center w-3.5 h-3.5 rounded-sm bg-muted-foreground text-card text-[9.5px] font-medium">L</span>
  );
}

function shortRef(issue: IssueLine) {
  return issue.kind === "github" ? "#" + issue.ref.split("#")[1] : issue.ref;
}

// whoOf says who an issue is for: the person it is assigned to or, when it is nobody's, who created it.
function whoOf(issue: IssueLine) {
  if (issue.assignee) return t("issues.assigned", { who: issue.assignee });
  return issue.creator ? t("issues.unassignedBy", { who: issue.creator }) : t("issues.unassigned");
}

// IssueRow is an issue in the tasks' list, under the backlog.
export function IssueRow({ issue, onOpen }: { issue: IssueLine; onOpen: () => void }) {
  const who = whoOf(issue);
  const sub = [issue.kind === "linear" ? issue.state : "", issue.project || "", (issue.labels || []).join(", "), who].filter(Boolean).join(" · ");
  return (
    <button className="relative m-0 flex min-h-10 w-full cursor-pointer items-start gap-3 px-5 py-2.5 text-left text-foreground max-md:min-h-12" onClick={onOpen}>
      <IssueIcon issue={issue} />
      <span className="flex-none text-muted-foreground text-xs tabular-nums max-md:hidden min-w-13 w-10">{shortRef(issue)}</span>
      <div className="flex-1 min-w-0 flex flex-col">
        <div className="min-w-0 flex-1 overflow-hidden text-ellipsis whitespace-nowrap font-medium text-sm">{issue.title}</div>
        {sub && <div className="mt-[1px] text-muted-foreground text-xs overflow-hidden text-ellipsis whitespace-nowrap">{sub}</div>}
      </div>
      <div className="flex items-center flex-none gap-3">
        <PriorityTag issue={issue} />
        <span className="inline-flex h-5 max-w-full items-center truncate rounded-md border px-1.5 font-medium text-2xs text-muted-foreground gap-[5px] [&_svg]:w-3 [&_svg]:h-3">
          <SourceMark kind={issue.kind} /> {issue.kind === "github" ? shortRepo(issue.where) : issue.where}
        </span>
        <span className="text-right text-muted-foreground text-xs whitespace-nowrap tabular-nums min-w-11">{ago(issue.updated)}</span>
      </div>
    </button>
  );
}

// IssueCard is an issue on the tasks' board, in the backlog's column.
export function IssueCard({ issue, onOpen }: { issue: IssueLine; onOpen: () => void }) {
  return (
    <button
      className="block flex-none px-3 pt-[11px] pb-3 rounded-lg text-left bg-card border hover:border hover:[transition-duration:0s,_90ms] active:[transform:scale(0.99)]"
      onClick={onOpen}
    >
      <div className="flex items-center gap-[7px] mb-2 text-muted-foreground text-xs tabular-nums [&_svg]:w-3 [&_svg]:h-3">
        <SourceMark kind={issue.kind} />
        <span className="inline-flex items-center gap-[5px] text-muted-foreground">{shortRef(issue)}</span>
        <span className="ml-auto whitespace-nowrap">{short(issue.updated)}</span>
      </div>
      <div className="[display:-webkit-box] [-webkit-line-clamp:3] [-webkit-box-orient:vertical] overflow-hidden font-medium leading-[1.42]">{issue.title}</div>
      <div className="flex flex-wrap gap-[5px] mt-2.5">
        <Chip tone={issue.kind === "linear" ? "blue" : "green"}>{issue.kind === "github" ? shortRepo(issue.where) : issue.where}</Chip>
        {!!issue.priority && issue.priority <= 2 && <Chip tone={issue.priority === 1 ? "red" : "orange"}>{issue.priority_label}</Chip>}
      </div>
    </button>
  );
}

// IssueDialog shows an issue and starts it: it makes a task of it, on its repository or the one the user picks, on
// kamar's server or one of the user's computers.
export function IssueDialog({ issue, repos, onClose }: { issue: IssueLine; repos: string[]; onClose: () => void }) {
  const [repo, setRepo] = useState(issue.repo || (repos.length === 1 ? repos[0] : ""));
  const { data: machines } = useData<Machine[]>("/machines");
  const [where, setWhere] = useState<string>();
  const home = useHome(repo);
  const machine = where ?? home;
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
      const got = await api<{ id: string; overlaps?: Overlap[] }>("/issues/take", { ref: issue.ref, kind: issue.kind, repo, start: true, machine: machine || "server" });
      toast(t("toast.taskQueued"), { sub: issue.title });
      sayOverlaps(got);
      onClose();
      navigate("/tasks/" + got.id);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }

  return (
    <div
      className="dialog-backdrop fixed inset-0 z-[110] flex items-start justify-center overflow-y-auto px-4 pt-[12vh] pb-4"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <div className="dialog-glass flex max-w-xl flex-col rounded-xl border text-sm w-[min(680px,_calc(100vw_-_32px))]" role="dialog" aria-label={issue.title}>
        <div className="flex items-center gap-2 px-4 pt-3.5 pb-1 text-sm">
          <SourceMark kind={issue.kind} />
          <span>{issue.where}</span>
          <span className="text-muted-foreground">›</span>
          <span style={{ color: "var(--foreground)" }}>{shortRef(issue)}</span>
          <Button variant="ghost-muted" size="icon-sm" className="ms-auto" onClick={onClose} aria-label={t("common.close")}>
            <X size={15} />
          </Button>
        </div>
        <div className="flex flex-col gap-3 px-4 py-2 max-h-[min(58vh,_560px)] overflow-y-auto">
          <h2 className="mx-0 mt-0 mb-2 text-lg font-medium">{issue.title}</h2>
          <div className="flex flex-wrap items-center gap-2 mb-3.5 text-muted-foreground text-xs">
            <IssueIcon issue={issue} />
            <span>{issue.kind === "github" && issue.state === "open" ? t("issues.openState") : issue.state}</span>
            {issue.project && <span className="text-muted-foreground">{issue.project}</span>}
            <span className="text-muted-foreground">{issue.assignee && issue.creator ? whoOf(issue) + " · " + t("issues.by", { who: issue.creator }) : whoOf(issue)}</span>
            <PriorityTag issue={issue} />
            {(issue.labels || []).map((l) => (
              <span key={l} className="inline-flex h-5 max-w-full items-center gap-1 truncate rounded-md border px-1.5 font-medium text-2xs text-muted-foreground">
                {l}
              </span>
            ))}
            <a
              className="inline-flex items-center gap-1 text-foreground underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground"
              href={issue.url}
              target="_blank"
              rel="noreferrer"
            >
              <ExternalLink size={12} /> {t("issues.open", { source: sourceName(issue.kind) })}
            </a>
          </div>
          <div className="text-sm leading-[1.55]">{issue.body ? <Markdown text={issue.body} /> : <p className="text-muted-foreground">{t("issues.noBody")}</p>}</div>
          <p className="text-muted-foreground mx-0 mt-3.5 mb-0 text-xs">{issue.handed ? t("issues.handed") : t("issues.quiet")}</p>
        </div>
        <div className="flex flex-wrap gap-1.5 px-4 pt-0 pb-3">
          <Select
            className={cn(
              "disabled:cursor-default disabled:opacity-60 inline-flex items-center gap-1.5 h-6.5 px-[9px] py-0 border-0 rounded-md bg-accent/60 text-muted-foreground text-xs font-medium hover:bg-accent hover:text-foreground hover:[transition-duration:0s] [&_input]:border-0 [&_input]:bg-transparent [&_input]:text-foreground [&_input]:text-xs [&_input]:w-37.5 max-md:min-w-0",
              repo && "text-foreground",
            )}
            icon={<Box size={13} />}
            value={repo}
            label={t("prop.repo")}
            onChange={setRepo}
            options={repos.map((r) => ({ value: r, label: r }))}
          />
          {machines && machines.length > 0 && <MachinePicker value={machine} onChange={setWhere} repo={repo} />}
        </div>
        {error && (
          <div style={{ padding: "0 16px 12px" }}>
            <div className="rounded-lg border border-destructive/24 bg-destructive/6 px-3 py-2 text-destructive-foreground text-sm wrap-anywhere">{error}</div>
          </div>
        )}
        <div className="flex flex-wrap items-center gap-2 border-t px-4 py-3">
          <span className="flex items-center gap-1.5 text-muted-foreground text-xs">
            <Keys k={["Esc"]} /> {t("common.close")}
          </span>
          <div className="ms-auto flex items-center gap-2">
            <Button disabled={busy || !repo} onClick={start}>
              {t("issues.start")}
            </Button>
          </div>
        </div>
      </div>
    </div>
  );
}
