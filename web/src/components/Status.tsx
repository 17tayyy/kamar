import { GitMerge, GitPullRequest, GitPullRequestClosed, GitPullRequestDraft, Hand, History, TriangleAlert, FileClock } from "lucide-react";
import type { PullLine, TaskState } from "../api";
import { t } from "../i18n";

// StatusIcon draws where a task stands as a small circle: a ring when queued, filling while it runs, a check when
// done, a mark when it stopped short.
export function StatusIcon({ state, size = 14 }: { state: TaskState; size?: number }) {
  const common = { width: size, height: size, viewBox: "0 0 14 14", className: "status-icon", "aria-label": stateName(state) };
  switch (state) {
    case "backlog":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--text-3)" strokeWidth="1.5" strokeDasharray="2.2 2" />
        </svg>
      );
    case "queued":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--text-3)" strokeWidth="1.5" />
        </svg>
      );
    case "running":
    case "stopping": {
      const c = state === "running" ? "var(--yellow)" : "var(--orange)";
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke={c} strokeWidth="1.5" />
          <g className="pie spin" style={{ animationDuration: "3s" }}>
            <path d="M7 3.4 A3.6 3.6 0 0 1 10.6 7 L7 7 Z" fill={c} />
            <path d="M7 7 L7 10.6 A3.6 3.6 0 0 1 3.4 7 Z" fill={c} opacity="0.45" />
          </g>
        </svg>
      );
    }
    case "needs_human":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.3" fill="var(--accent)" />
          <rect x="6.25" y="3.4" width="1.5" height="4.5" rx="0.75" fill="var(--panel)" />
          <circle cx="7" cy="10.05" r="0.95" fill="var(--panel)" />
        </svg>
      );
    case "waiting":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.3" fill="var(--accent)" />
          <path d="M5.25 5.5 A1.8 1.8 0 1 1 7.9 7.05 C7.3 7.4 7 7.75 7 8.35" fill="none" stroke="var(--panel)" strokeWidth="1.45" strokeLinecap="round" />
          <circle cx="7" cy="10.3" r="0.9" fill="var(--panel)" />
        </svg>
      );
    case "done":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.3" fill="var(--green)" />
          <path d="M4.3 7.2 L6.2 9 L9.8 5.2" fill="none" stroke="var(--panel)" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    case "not_done":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--orange)" strokeWidth="1.5" strokeDasharray="2.3 2" />
        </svg>
      );
    case "failed":
    case "cancelled": {
      const c = state === "failed" ? "var(--red)" : "var(--text-3)";
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.3" fill={c} />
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

export function Tag({ children, color, title }: { children: React.ReactNode; color?: "red" | "orange" | "yellow" | "green" | "accent"; title?: string }) {
  return (
    <span className={"tag" + (color ? " tint " + color : "")} title={title}>
      {children}
    </span>
  );
}

const riskColor: Record<string, string> = { high: "var(--red)", medium: "var(--orange)", low: "var(--text-3)" };

// RiskGlyph is a three-bar meter: one bar for low risk, two for medium, three for high, readable without color.
export function RiskGlyph({ level, count, title }: { level: string; count?: number; title?: string }) {
  const n = level === "high" ? 3 : level === "medium" ? 2 : 1;
  const c = riskColor[level] || "var(--text-3)";
  return (
    <span className="glyph" style={{ color: c }} title={title || t(("risk." + level) as any)}>
      <svg width="13" height="13" viewBox="0 0 13 13" aria-hidden="true">
        {[0, 1, 2].map((i) => (
          <rect key={i} x={1 + i * 4} y={9 - i * 3} width="3" height={3 + i * 3} rx="1" fill={c} opacity={i < n ? 1 : 0.25} />
        ))}
      </svg>
      {count !== undefined && count > 1 && <span>{count}</span>}
    </span>
  );
}

// OverlapGlyph marks pull requests that touch the same files: two offset squares, and how many it shares with.
export function OverlapGlyph({ with: others }: { with: number[] }) {
  return (
    <span className="glyph" style={{ color: "var(--orange)" }} title={t("pulls.overlaps", { list: others.join(", #") })}>
      <svg width="13" height="13" viewBox="0 0 13 13" aria-hidden="true">
        <rect x="1" y="1" width="7.5" height="7.5" rx="2" fill="none" stroke="currentColor" strokeWidth="1.3" />
        <rect x="4.5" y="4.5" width="7.5" height="7.5" rx="2" fill="color-mix(in oklch, currentColor 22%, transparent)" stroke="currentColor" strokeWidth="1.3" />
      </svg>
      <span>{others.length}</span>
    </span>
  );
}

export function BriefGlyph({ status }: { status: PullLine["brief_status"] }) {
  if (status === "fresh") return null;
  const title = t(("pulls.brief." + status) as any);
  if (status === "failed")
    return (
      <span className="glyph" title={title}>
        <TriangleAlert size={13} color="var(--red)" />
      </span>
    );
  if (status === "stale")
    return (
      <span className="glyph" title={title}>
        <History size={13} color="var(--yellow)" />
      </span>
    );
  if (status === "ask")
    return (
      <span className="glyph" title={title}>
        <Hand size={13} color="var(--text-3)" />
      </span>
    );
  return (
    <span className="glyph" title={title}>
      <FileClock size={13} color="var(--text-3)" />
    </span>
  );
}
