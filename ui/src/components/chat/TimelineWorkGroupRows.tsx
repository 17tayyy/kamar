// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { ChevronDownIcon, ChevronRightIcon, XIcon } from "lucide-react";
import { createContext, memo, use, useEffect, useState, type KeyboardEvent, type ReactNode } from "react";
import { changesOf } from "~/chat/thread";
import { action, entryLabel, failed as failedEntry, workingTimer, type Entry, type TimelineRow, type ToolItem } from "~/chat/timeline";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { Markdown } from "./Markdown";
import { ActivityShimmerOverlay, TimelineRowTimestamp } from "./TimelineRowParts";
import { failedToolIconClassName, toolGroupSummaryIconName, ToolActivityIconView, type WorkEntryIconName } from "./TimelineToolActivityIcon";
import { WorkLogButton, WorkLogDetails, WorkLogList, WorkLogRow } from "./WorkLog";

// TimelineRowCtx is what the rows of a conversation share: which one it is, and how a turn opens its groups.
export const TimelineRowCtx = createContext<{ chat: string; agent: string; onToggleWorkGroup: (groupId: string) => void; onToggleTurnFold: () => void }>({
  chat: "",
  agent: "Claude",
  onToggleWorkGroup: () => {},
  onToggleTurnFold: () => {},
});

const toolCallExpandedBodyClassName =
  "max-h-64 cursor-text overflow-auto whitespace-pre-wrap break-words font-mono text-secondary-label text-(length:--font-size-code,var(--text-2xs)) leading-relaxed select-text";

export function workEntryIconName(entry: Entry): WorkEntryIconName {
  if (entry.type === "tool" && entry.tool === "Skill") return "zap";
  if (entry.type === "tool" && action(entry) === "other") return "wrench";
  return toolGroupSummaryIconName(action(entry));
}

export const WorkGroupSection = memo(function WorkGroupSection({ entries, expandedGroup }: { entries: Entry[]; expandedGroup: boolean }) {
  const { chat } = use(TimelineRowCtx);
  if (entries.length === 0) return null;
  if (expandedGroup && entries.every((entry) => entry.type === "thinking")) return <ReasoningTraceContent entries={entries} />;
  if (expandedGroup) return <ExpandedWorkGroupEntries entries={entries} />;
  return (
    <section aria-label={t("tl.activity")}>
      {entries.map((entry) => (
        <WorkEntryRow chat={chat} entry={entry} key={entry.key} />
      ))}
    </section>
  );
});

function ExpandedWorkGroupEntries({ entries }: { entries: Entry[] }) {
  const { chat } = use(TimelineRowCtx);
  const [opened, setOpened] = useState(0);
  return (
    <WorkLogList>
      <div
        aria-label={t("tl.toolCalls")}
        className={cn(
          "scrollbar-gutter-stable scroll-py-6 overflow-x-hidden overflow-y-auto rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring/70",
          opened === 0 && "max-h-[min(18rem,50dvh)]",
        )}
        data-tool-group-scroll
        role="region"
        tabIndex={0}
      >
        {entries.map((entry) => (
          <WorkEntryRow chat={chat} entry={entry} key={entry.key} onToggle={(open) => setOpened((n) => n + (open ? 1 : -1))} />
        ))}
      </div>
    </WorkLogList>
  );
}

export function ReasoningTraceContent({ entries }: { entries: Entry[] }) {
  return (
    <WorkLogDetails followLive={entries.some((e) => e.type === "thinking" && e.live)}>
      {entries.map((entry) => (entry.type === "thinking" ? <Markdown className="text-foreground" key={entry.key} live={entry.live} text={entry.text} /> : null))}
    </WorkLogDetails>
  );
}

// toolBody is what a call that opens shows: what it was given, when the row does not say it already, and what it gave.
function ToolBody({ item, label, chat }: { item: ToolItem; label: string; chat: string }) {
  const changes = item.kind === "edit" ? changesOf(item.input) : [];
  const command = typeof item.input.command === "string" ? item.input.command.trim() : "";
  const input = changes.length
    ? null
    : command
      ? command === label
        ? ""
        : command
      : Object.keys(item.input).length > 0
        ? `${t("tl.input")}\n${JSON.stringify(item.input, null, 2)}`
        : "";
  const result = item.result;
  return (
    <WorkLogDetails kind={item.kind === "edit" ? "compact-panel" : "panel"}>
      <pre className={toolCallExpandedBodyClassName} data-chat={chat}>
        {changes.length > 0 &&
          changes.map((c, i) => (
            <span className={cn("block", c.sign === "+" ? "text-success-foreground" : "text-destructive-foreground")} key={i}>
              {c.sign} {c.text}
            </span>
          ))}
        {input}
        {input && result ? "\n\n" : ""}
        {result !== undefined && (
          <span className={cn(item.failed && "text-destructive-foreground")} data-slot="tool-result">
            {result || t("chat.noOutput")}
          </span>
        )}
        {item.answered?.text ? `\n\n${t("chat.youSaid", { text: item.answered.text })}` : ""}
      </pre>
    </WorkLogDetails>
  );
}

// WorkEntryRow is one step of the work log, which opens to show what it was given and what it gave.
export function WorkEntryRow({ entry, chat, onToggle }: { entry: Entry; chat: string; onToggle?: (open: boolean) => void }) {
  const [expanded, setExpanded] = useState(false);
  const isReasoning = entry.type === "thinking";
  const live = entry.type === "tool" ? !!entry.open : !!entry.live;
  const previewText = isReasoning && expanded ? t(live ? "tl.thinking" : "tl.thought") : entryLabel(entry, chat);
  const showFailedIndicator = failedEntry(entry);
  const canExpand = isReasoning ? entry.text.trim().length > 0 : true;
  const toggleExpanded = () => {
    onToggle?.(!expanded);
    setExpanded(!expanded);
  };
  const accessibleDisplayText = showFailedIndicator ? t("tl.failedLabel", { label: previewText }) : previewText;
  const rowToggleProps = canExpand
    ? {
        role: "button" as const,
        tabIndex: 0 as const,
        "aria-label": accessibleDisplayText,
        "aria-expanded": expanded,
        onKeyDown: (e: KeyboardEvent<HTMLDivElement>) => {
          if (e.target === e.currentTarget && (e.key === "Enter" || e.key === " ")) {
            e.preventDefault();
            toggleExpanded();
          }
        },
      }
    : undefined;
  return (
    <WorkLogRow
      data-slot={isReasoning ? "thinking" : undefined}
      data-tool={entry.type === "tool" ? entry.tool : undefined}
      data-work-entry-id={entry.key}
      icon={
        <span
          aria-label={showFailedIndicator ? t("tl.failedCall") : undefined}
          className={cn("flex size-4 items-center justify-center", showFailedIndicator ? failedToolIconClassName : "text-icon-muted")}
          role={showFailedIndicator ? "img" : undefined}
        >
          <ToolActivityIconView className="block size-4 shrink-0 stroke-2" fallbackName={workEntryIconName(entry)} muted />
        </span>
      }
      label={
        <div className="min-w-0 flex-1 overflow-hidden">
          <p className="flex w-full min-w-0 items-baseline gap-1.5 text-sm leading-relaxed">
            <span className={cn("min-w-0 flex-1 truncate", "text-secondary-label")}>{previewText}</span>
          </p>
        </div>
      }
      onClick={canExpand ? toggleExpanded : undefined}
      toggle={rowToggleProps}
      trailing={
        <>
          <TimelineRowTimestamp createdAt={entry.type === "tool" ? entry.at : undefined} />
          {showFailedIndicator ? <XIcon aria-hidden className={cn("size-3 shrink-0", failedToolIconClassName)} /> : null}
          {canExpand ? (
            <span
              aria-hidden
              className={cn(
                "flex size-4 shrink-0 items-center justify-center",
                !expanded && "pointer-coarse:opacity-100 opacity-0 transition-opacity group-focus-within/timeline-row:opacity-100 group-hover/timeline-row:opacity-100",
              )}
            >
              <ChevronRightIcon className={cn("size-3 shrink-0 text-icon-muted opacity-70 transition-transform duration-200", expanded && "rotate-90")} />
            </span>
          ) : null}
        </>
      }
    >
      {expanded && isReasoning ? <ReasoningTraceContent entries={[entry]} /> : null}
      {expanded && entry.type === "tool" ? <ToolBody chat={chat} item={entry} label={previewText} /> : null}
    </WorkLogRow>
  );
}

function useNow(active: boolean) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1_000);
    return () => window.clearInterval(timer);
  }, [active]);
  return now;
}

function WorkingLabel({ since }: { since: string }) {
  const now = useNow(true);
  return <>{t("tl.workingFor", { time: workingTimer(since, now) })}</>;
}

export function WorkDisclosure({ expanded, onToggle, label }: { expanded: boolean; onToggle: () => void; label: ReactNode }) {
  const Chevron = expanded ? ChevronDownIcon : ChevronRightIcon;
  return (
    <button
      aria-expanded={expanded}
      className="flex min-w-0 cursor-pointer select-none items-center gap-1 rounded-md px-1 text-muted-foreground text-sm tabular-nums leading-relaxed transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/70 focus-visible:ring-inset"
      data-scroll-anchor-ignore
      onClick={onToggle}
      type="button"
    >
      <span>{label}</span>
      <Chevron className="size-3.5 shrink-0" />
    </button>
  );
}

export function WorkingTimelineRow({ row }: { row: Extract<TimelineRow, { kind: "working" }> }) {
  const label = row.since ? <WorkingLabel since={row.since} /> : t("tl.working");
  return (
    <div className="border-border/60 border-b pt-1 pb-2" role="status">
      <div className="flex h-6 min-w-0 items-baseline gap-2 px-1 text-muted-foreground text-sm tabular-nums leading-relaxed">
        <span className="relative shrink-0 overflow-hidden whitespace-nowrap">{label}</span>
      </div>
    </div>
  );
}

export function ThinkingTimelineRow() {
  return <LiveActivityRow active iconName="brain" label={t("tl.thinking")} shimmer />;
}

function LiveActivityRow({
  label,
  iconName,
  failed = false,
  active = false,
  shimmer = false,
}: {
  label: ReactNode;
  iconName?: WorkEntryIconName;
  failed?: boolean;
  active?: boolean;
  shimmer?: boolean;
}) {
  const animated = active && !failed;
  const showShimmer = animated && shimmer;
  return (
    <div className="relative min-h-6 w-fit min-w-0 max-w-full overflow-hidden rounded-md text-sm leading-relaxed" data-slot="live-activity">
      <LiveActivityContent active={animated && !shimmer} announceFailure={failed} failed={failed} iconName={iconName} label={label} />
      {showShimmer ? (
        <ActivityShimmerOverlay>
          <LiveActivityContent highlighted iconName={iconName} label={label} />
        </ActivityShimmerOverlay>
      ) : null}
    </div>
  );
}

function LiveActivityContent({
  label,
  iconName,
  failed = false,
  announceFailure = false,
  active = false,
  highlighted = false,
}: {
  label: ReactNode;
  iconName: WorkEntryIconName | undefined;
  failed?: boolean;
  announceFailure?: boolean;
  active?: boolean;
  highlighted?: boolean;
}) {
  return (
    <WorkLogRow
      icon={
        iconName ? (
          <span
            aria-label={announceFailure ? t("tl.failedCall") : undefined}
            className={cn("flex size-4 items-center justify-center", failed ? failedToolIconClassName : highlighted ? "text-foreground" : "text-icon-muted")}
            role={announceFailure ? "img" : undefined}
          >
            <ToolActivityIconView className="block size-4 shrink-0 stroke-2" fallbackName={iconName} muted={!highlighted} />
          </span>
        ) : null
      }
      label={<span className={cn("block truncate", highlighted && "text-foreground", active && "live-tool-shine")}>{label}</span>}
      trailing={failed && iconName !== undefined ? <XIcon aria-hidden className={cn("size-3 shrink-0", failedToolIconClassName)} /> : null}
    />
  );
}

export function LiveWorkEntryTimelineRow({ row }: { row: Extract<TimelineRow, { kind: "work-live" }> }) {
  const { chat, onToggleWorkGroup } = use(TimelineRowCtx);
  const failed = failedEntry(row.entry);
  const label = entryLabel(row.entry, chat, true);
  return (
    <button
      aria-expanded={row.expanded}
      aria-label={failed ? t("tl.failedLabel", { label }) : undefined}
      className="group/live-work flex min-h-6 w-full max-w-full cursor-pointer items-center rounded-md text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/70 focus-visible:ring-inset"
      data-slot={row.entry.type === "thinking" ? "thinking" : undefined}
      data-tool={row.entry.type === "tool" ? row.entry.tool : undefined}
      onClick={() => onToggleWorkGroup(row.groupId)}
      type="button"
    >
      <LiveActivityRow active failed={failed} iconName={workEntryIconName(row.entry)} label={label} />
    </button>
  );
}

export function WorkGroupToggleTimelineRow({ row }: { row: Extract<TimelineRow, { kind: "work-toggle" }> }) {
  const { onToggleWorkGroup } = use(TimelineRowCtx);
  return (
    <WorkLogButton
      aria-expanded={row.expanded}
      aria-label={row.failed ? t("tl.failedLabel", { label: row.summary }) : row.summary}
      data-slot="work"
      icon={<ToolActivityIconView className="size-4 shrink-0 stroke-2 text-icon-muted" fallbackName={toolGroupSummaryIconName(row.action)} muted />}
      label={<span className="block truncate">{row.summary}</span>}
      onClick={() => onToggleWorkGroup(row.groupId)}
      trailing={<TimelineRowTimestamp createdAt={row.at} />}
    />
  );
}
