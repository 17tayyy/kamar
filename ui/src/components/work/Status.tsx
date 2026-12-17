import { FileClock, GitMerge, GitPullRequest, GitPullRequestClosed, GitPullRequestDraft, Hand, History, TriangleAlert } from "lucide-react";
import type { PullLine, TaskState } from "~/data/work";
import { t } from "~/i18n";
import { toneText } from "~/components/work/Chip";
import { cn } from "~/lib/utils";

// StatusIcon draws where a task stands as a small circle: a ring when queued, filling while it runs, a check when
// done, a mark when it stopped short.
export function StatusIcon({ state, size = 14 }: { state: TaskState; size?: number }) {
  const common = { width: size, height: size, viewBox: "0 0 14 14", className: "shrink-0", "aria-label": stateName(state) };
  switch (state) {
    case "backlog":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--muted-foreground)" strokeWidth="1.5" strokeDasharray="2.2 2" />
        </svg>
      );
    case "queued":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--muted-foreground)" strokeWidth="1.5" />
        </svg>
      );
    case "running":
    case "stopping": {
      const c = "var(--warning-foreground)";
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke={c} strokeWidth="1.5" />
          <g className="animate-spin" style={{ animationDuration: "3s" }}>
            <path d="M7 3.4 A3.6 3.6 0 0 1 10.6 7 L7 7 Z" fill={c} />
            <path d="M7 7 L7 10.6 A3.6 3.6 0 0 1 3.4 7 Z" fill={c} opacity="0.45" />
          </g>
        </svg>
      );
    }
    case "needs_human":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.3" fill="var(--warning-foreground)" />
          <rect x="6.25" y="3.4" width="1.5" height="4.5" rx="0.75" fill="var(--card)" />
          <circle cx="7" cy="10.05" r="0.95" fill="var(--card)" />
        </svg>
      );
    case "waiting":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.3" fill="var(--warning-foreground)" />
          <path d="M5.25 5.5 A1.8 1.8 0 1 1 7.9 7.05 C7.3 7.4 7 7.75 7 8.35" fill="none" stroke="var(--card)" strokeWidth="1.45" strokeLinecap="round" />
          <circle cx="7" cy="10.3" r="0.9" fill="var(--card)" />
        </svg>
      );
    case "done":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.3" fill="var(--success-foreground)" />
          <path d="M4.3 7.2 L6.2 9 L9.8 5.2" fill="none" stroke="var(--card)" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    case "not_done":
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="5.6" fill="none" stroke="var(--warning-foreground)" strokeWidth="1.5" strokeDasharray="2.3 2" />
        </svg>
      );
    case "failed":
    case "cancelled": {
      const c = state === "failed" ? "var(--destructive-foreground)" : "var(--muted-foreground)";
      return (
        <svg {...common}>
          <circle cx="7" cy="7" r="6.3" fill={c} />
          <path d="M4.9 4.9 L9.1 9.1 M9.1 4.9 L4.9 9.1" stroke="var(--card)" strokeWidth="1.5" strokeLinecap="round" />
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
      return <GitMerge size={size} className="text-merged-foreground" />;
    case "draft":
      return <GitPullRequestDraft size={size} className="text-muted-foreground" />;
    case "closed":
      return <GitPullRequestClosed size={size} className="text-destructive-foreground" />;
    default:
      return <GitPullRequest size={size} className="text-success-foreground" />;
  }
}

export function Tag({ children, color, title }: { children: React.ReactNode; color?: "red" | "orange" | "yellow" | "green" | "accent"; title?: string }) {
  return (
    <span
      className={cn(
        "inline-flex h-5 max-w-full items-center gap-1 truncate rounded-md border px-1.5 font-medium text-2xs text-muted-foreground" + (color ? " " + toneText[color] : ""),
      )}
      title={title}
    >
      {children}
    </span>
  );
}

const riskColor: Record<string, string> = { high: "var(--destructive-foreground)", medium: "var(--warning-foreground)", low: "var(--muted-foreground)" };

// RiskGlyph is a three-bar meter: one bar for low risk, two for medium, three for high, readable without color.
export function RiskGlyph({ level, count, title }: { level: string; count?: number; title?: string }) {
  const n = level === "high" ? 3 : level === "medium" ? 2 : 1;
  const c = riskColor[level] || "var(--muted-foreground)";
  return (
    <span className="inline-flex items-center gap-[3px] flex-none text-xs font-medium tabular-nums" style={{ color: c }} title={title || t(("risk." + level) as any)}>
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
    <span
      className="inline-flex items-center gap-[3px] flex-none text-xs font-medium tabular-nums"
      style={{ color: "var(--warning-foreground)" }}
      title={t("pulls.overlaps", { list: others.join(", #") })}
    >
      <svg width="13" height="13" viewBox="0 0 13 13" aria-hidden="true">
        <rect x="1" y="1" width="7.5" height="7.5" rx="2" fill="none" stroke="currentColor" strokeWidth="1.3" />
        <rect x="4.5" y="4.5" width="7.5" height="7.5" rx="2" fill="color-mix(in oklch, currentColor 22%, transparent)" stroke="currentColor" strokeWidth="1.3" />
      </svg>
      <span>{others.length}</span>
    </span>
  );
}

const briefIcons = {
  failed: [TriangleAlert, "text-destructive-foreground"],
  stale: [History, "text-warning-foreground"],
  ask: [Hand, "text-muted-foreground"],
  none: [FileClock, "text-muted-foreground"],
} as const;

// BriefGlyph says what is the matter with a pull request's brief; an up-to-date one shows nothing.
export function BriefGlyph({ status }: { status: PullLine["brief_status"] }) {
  if (status === "fresh") return null;
  const [Icon, color] = briefIcons[status];
  return (
    <span className="inline-flex flex-none" title={t(`pulls.brief.${status}`)}>
      <Icon className={color} size={13} />
    </span>
  );
}
