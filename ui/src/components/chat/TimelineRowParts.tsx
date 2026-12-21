// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { type ReactNode } from "react";
import { Hint } from "~/components/ui/tooltip";
import { locale, t } from "~/i18n";
import { cn } from "~/lib/utils";

export function MessageAuthorHeading({ children }: { children: string }) {
  return <h3 className="sr-only select-none">{children}</h3>;
}

const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

// formatDayAwareTimestamp is the time of something today, yesterday's with the word, and any other with its date.
export function formatDayAwareTimestamp(at: string, now = new Date()): string {
  const when = new Date(at);
  if (Number.isNaN(when.getTime())) return "";
  const time = when.toLocaleTimeString(locale, { hour: "numeric", minute: "2-digit" });
  const days = Math.round((day(now) - day(when)) / 86_400_000);
  if (days === 0) return time;
  if (days === 1) return t("tl.yesterday", { time });
  return `${when.toLocaleDateString(locale, { day: "numeric", month: "short", year: when.getFullYear() === now.getFullYear() ? undefined : "numeric" })}, ${time}`;
}

export function formatChatTimestampTooltip(at: string): string {
  const when = new Date(at);
  return Number.isNaN(when.getTime()) ? "" : when.toLocaleString(locale, { dateStyle: "full", timeStyle: "short" });
}

export function TimelineRowTimestamp({ createdAt, className, alwaysVisible = false }: { createdAt?: string; className?: string; alwaysVisible?: boolean }) {
  if (!createdAt) return null;
  return (
    <Hint label={formatChatTimestampTooltip(createdAt)}>
      <span
        className={cn(
          "pointer-events-none absolute me-1 shrink-0 whitespace-nowrap rounded-md text-muted-foreground text-xs tabular-nums opacity-0 group-hover/timeline-row:pointer-events-auto group-hover/timeline-row:static group-hover/timeline-row:opacity-100 group-focus-within/timeline-row:pointer-events-auto group-focus-within/timeline-row:static group-focus-within/timeline-row:opacity-100",
          alwaysVisible && "pointer-events-auto static opacity-100",
          className,
        )}
      >
        {formatDayAwareTimestamp(createdAt)}
      </span>
    </Hint>
  );
}

export function ActivityShimmerOverlay({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <span aria-hidden className="live-activity-focus pointer-events-none absolute inset-y-0 select-none">
      <span className="live-activity-focus-counter block">
        <span className={cn("live-activity-focus-aligned block text-foreground", className)}>{children}</span>
      </span>
    </span>
  );
}
