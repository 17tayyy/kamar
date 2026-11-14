import { GitMerge, GitPullRequest, GitPullRequestClosed, GitPullRequestDraft } from "lucide-react";
import type { PullLine, TaskState } from "../api";
import { t } from "../i18n";

// StatusIcon draws where a task stands as a small circle: empty when queued, filling while it runs, a check when
// done, a mark when it stopped short.
export function StatusIcon({ state, size = 14 }: { state: TaskState; size?: number }) {
  const common = { width: size, height: size, viewBox: "0 0 14 14", className: "status-icon" };
  switch (state) {
    case "queued":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.5" fill="none" stroke="var(--text-3)" strokeWidth="1.5" />
        </svg>
      );
    case "running":
    case "stopping": {
      const c = state === "running" ? "var(--yellow)" : "var(--orange)";
      return (
        <svg {...common} className="status-icon spin">
          <circle cx="7" cy="7" r="5.5" fill="none" stroke={c} strokeWidth="1.5" />
          <path d="M7 3.5 A3.5 3.5 0 0 1 7 10.5 Z" fill={c} />
        </svg>
      );
    }
    case "needs_human":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.25" fill="var(--orange)" />
          <rect x="6.25" y="3.4" width="1.5" height="4.6" rx="0.75" fill="var(--panel)" />
          <circle cx="7" cy="10" r="0.9" fill="var(--panel)" />
        </svg>
      );
    case "done":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.25" fill="var(--green)" />
          <path d="M4.3 7.2 L6.2 9 L9.8 5.2" fill="none" stroke="var(--panel)" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    case "not_done":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.5" fill="none" stroke="var(--orange)" strokeWidth="1.5" strokeDasharray="2.2 2.1" />
        </svg>
      );
    case "failed":
    case "cancelled": {
      const c = state === "failed" ? "var(--red)" : "var(--gray)";
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.25" fill={c} />
          <path d="M4.9 4.9 L9.1 9.1 M9.1 4.9 L4.9 9.1" stroke="var(--panel)" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
      );
    }
  }
}

export function stateName(state: TaskState): string {
  return t(("state." + state) as any);
}

export function PullIcon({ state, size = 15 }: { state: PullLine["state"]; size?: number }) {
  switch (state) {
    case "merged":
      return <GitMerge size={size} color="var(--purple)" />;
    case "draft":
      return <GitPullRequestDraft size={size} color="var(--text-3)" />;
    case "closed":
      return <GitPullRequestClosed size={size} color="var(--red)" />;
    default:
      return <GitPullRequest size={size} color="var(--green)" />;
  }
}

export function Label({ color, children, title }: { color?: "red" | "orange" | "yellow" | "green" | "purple"; children: React.ReactNode; title?: string }) {
  return (
    <span className={"label " + (color || "")} title={title}>
      <i />
      {children}
    </span>
  );
}

export function BriefLabel({ status }: { status: PullLine["brief_status"] }) {
  if (status === "fresh") return null;
  const color = status === "failed" ? "red" : status === "stale" ? "yellow" : undefined;
  return <Label color={color}>{t(("pulls.brief." + status) as any)}</Label>;
}

export function RiskLabel({ level }: { level: string }) {
  const color = level === "high" ? "red" : level === "medium" ? "orange" : undefined;
  return <Label color={color}>{t(("risk." + level) as any) || level}</Label>;
}
