// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import {
  CircleAlertIcon,
  CloudUploadIcon,
  FileDiffIcon,
  GitCommitIcon,
  GitMergeIcon,
  GitPullRequestIcon,
  MessageCircleIcon,
  SquareArrowOutUpRightIcon,
  ZapIcon,
} from "lucide-react";
import { memo, use, useState } from "react";
import { cardOf } from "~/chat/cards";
import { answerText, questionsOf, type Changed, type Item, type Row } from "~/chat/thread";
import { firstSeq, lastSeq, turnRows, type TimelineRow, type Turn } from "~/chat/timeline";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { Hint } from "~/components/ui/tooltip";
import { openPanel } from "./DiffPanel";
import { EditorLinkCtx } from "./GitActionsControl";
import { CardChat, KamarCard } from "./KamarCard";
import { AssistantMetaTimelineRow, AssistantTimelineRow } from "./TimelineAssistantRows";
import { TimelineRowTimestamp } from "./TimelineRowParts";
import { UserMessageRow } from "./TimelineUserMessageRow";
import {
  LiveWorkEntryTimelineRow,
  ThinkingTimelineRow,
  TimelineRowCtx,
  WorkDisclosure,
  WorkGroupSection,
  WorkGroupToggleTimelineRow,
  WorkingTimelineRow,
} from "./TimelineWorkGroupRows";
import { WorkLogBlock, WorkLogDetails, WorkLogRow } from "./WorkLog";

const isWorkLogRow = (row: TimelineRow) => row.kind === "work" || row.kind === "work-live" || row.kind === "work-toggle" || row.kind === "thinking";

const TimelineRowContent = memo(function TimelineRowContent({ row }: { row: TimelineRow }) {
  const workLog = isWorkLogRow(row);
  const expandedHeader = (row.kind === "work-toggle" || row.kind === "work-live") && row.expanded;
  return (
    <div
      className={cn(
        workLog
          ? undefined
          : row.kind === "turn-fold" || row.kind === "working"
            ? "pb-1.5"
            : (row.kind === "assistant" && !row.meta) || row.kind === "notice" || row.kind === "stop" || row.kind === "answered" || row.kind === "card" || row.kind === "changes"
              ? "pb-2"
              : "pb-4",
        row.kind === "assistant" || row.kind === "assistant-meta" ? "group/assistant" : null,
      )}
      data-message-role={row.kind === "assistant" ? "assistant" : undefined}
      data-timeline-row-id={row.id}
      data-timeline-row-kind={row.kind}
    >
      {workLog ? (
        <WorkLogBlock continues={row.continues} layout={row.kind === "work" && row.expandedGroup ? "group-content" : expandedHeader ? "group-header" : "standalone"}>
          {row.kind === "work" ? <WorkGroupSection entries={row.entries} expandedGroup={row.expandedGroup} /> : null}
          {row.kind === "work-live" ? <LiveWorkEntryTimelineRow row={row} /> : null}
          {row.kind === "work-toggle" ? <WorkGroupToggleTimelineRow row={row} /> : null}
          {row.kind === "thinking" ? <ThinkingTimelineRow /> : null}
        </WorkLogBlock>
      ) : null}
      {row.kind === "turn-fold" ? <TurnFoldTimelineRow row={row} /> : null}
      {row.kind === "working" ? <WorkingTimelineRow row={row} /> : null}
      {row.kind === "assistant" ? <AssistantTimelineRow row={row} /> : null}
      {row.kind === "assistant-meta" ? <AssistantMetaTimelineRow row={row} /> : null}
      {row.kind === "card" ? <KamarCardRow row={row} /> : null}
      {row.kind === "answered" ? <QuestionAnswerRow row={row} /> : null}
      {row.kind === "notice" ? <NoticeRow row={row} /> : null}
      {row.kind === "stop" ? <StopRow row={row} /> : null}
      {row.kind === "changes" ? <TurnChangesRow changed={row.changed} /> : null}
    </div>
  );
});

function TurnFoldTimelineRow({ row }: { row: Extract<TimelineRow, { kind: "turn-fold" }> }) {
  const ctx = use(TimelineRowCtx);
  return (
    <div className="group/timeline-row border-border/60 border-b pt-1 pe-0.5 pb-2" data-slot="turn-fold">
      <div className="relative flex items-center gap-1">
        <WorkDisclosure expanded={row.expanded} label={row.label} onToggle={ctx.onToggleTurnFold} />
        <TimelineRowTimestamp className="ms-auto" createdAt={row.at} />
      </div>
    </div>
  );
}

function KamarCardRow({ row }: { row: Extract<TimelineRow, { kind: "card" }> }) {
  const ctx = use(TimelineRowCtx);
  const card = kamarCardOf(row.item);
  if (!card) return null;
  return (
    <CardChat.Provider value={ctx.chat}>
      <KamarCard at={row.item.at} call={row.item.id} card={card} live={row.live} />
    </CardChat.Provider>
  );
}

// The questions Claude asked, with what the user answered, as a line of the work log that opens to all of them.
function QuestionAnswerRow({ row }: { row: Extract<TimelineRow, { kind: "answered" }> }) {
  const [expanded, setExpanded] = useState(false);
  const questions = questionsOf(row.item.input);
  const answers = row.item.answered?.answers || {};
  const first = questions[0];
  const preview = first ? answerText(answers[first.question] || "") || t("chat.unanswered") : row.item.answered?.text || "";
  return (
    <WorkLogBlock>
      <WorkLogRow
        data-slot="answered"
        icon={
          <span className="flex size-4 items-center justify-center text-icon-muted">
            <MessageCircleIcon aria-hidden className="block size-4 shrink-0 stroke-2 opacity-70 light:brightness-60" />
          </span>
        }
        label={
          <p className="flex w-full min-w-0 items-baseline gap-1.5 text-sm leading-relaxed">
            <span className="min-w-0 truncate text-secondary-label">{first?.question || t("chat.youSaid", { text: "" })}</span>
            <span className={cn("min-w-0 truncate", expanded ? "text-muted-foreground" : "text-foreground")}>{preview}</span>
          </p>
        }
        onClick={() => setExpanded(!expanded)}
        toggle={{ role: "button", tabIndex: 0, "aria-expanded": expanded }}
      >
        {expanded ? (
          <WorkLogDetails>
            {questions.map((q) => (
              <div className="text-sm" key={q.question}>
                <p className="text-muted-foreground">{q.question}</p>
                <p className="text-foreground">{answerText(answers[q.question] || "") || t("chat.unanswered")}</p>
              </div>
            ))}
            {row.item.answered?.text ? <p className="text-foreground text-sm">{row.item.answered.text}</p> : null}
          </WorkLogDetails>
        ) : null}
      </WorkLogRow>
    </WorkLogBlock>
  );
}

const notices = ["ended", "restarted", "not_started", "lost", "interrupted", "no_files", "worktree_kept", "model_kept", "mode_kept", "not_resumed", "model_refused"] as const;

const gitNotices = ["committed", "pushed", "pr_opened", "ready", "merged", "commit_failed", "push_failed", "pr_failed", "merge_failed"] as const;
const gitIcons = { committed: GitCommitIcon, pushed: CloudUploadIcon, pr_opened: GitPullRequestIcon, ready: GitPullRequestIcon, merged: GitMergeIcon };

// GitNoticeRow is what a commit, a push, a pull request or a merge the user asked for did, as a line of the work log.
function GitNoticeRow({ item }: { item: Extract<TimelineRow, { kind: "notice" }>["item"] }) {
  const code = gitNotices.find((c) => "git." + c === item.code);
  if (!code) return null;
  const git = item.git || {};
  const failed = code.endsWith("_failed");
  const Icon = failed ? CircleAlertIcon : gitIcons[code as keyof typeof gitIcons];
  const label = t(`git.ev.${code}`, { sha: (git.sha || "").slice(0, 7), subject: git.subject || "", branch: git.branch || "", n: git.number || "" });
  return (
    <WorkLogRow
      data-git={code}
      icon={
        <span className={cn("flex size-4 items-center justify-center", failed ? "text-destructive" : "text-icon-muted")}>
          <Icon aria-hidden className="block size-4 shrink-0 stroke-2 opacity-70 light:brightness-60" />
        </span>
      }
      label={
        <span className={cn("text-sm", failed ? "font-medium text-destructive-foreground" : "text-secondary-label")} role={failed ? "alert" : "note"}>
          {git.url ? (
            <a className="hover:text-foreground hover:underline" href={git.url} rel="noreferrer" target="_blank">
              {label}
            </a>
          ) : (
            label
          )}
        </span>
      }
      wrapLabel
    >
      {failed && item.text ? <p className="ms-7.5 whitespace-pre-wrap break-words py-1 text-foreground/80 text-sm leading-relaxed">{item.text}</p> : null}
    </WorkLogRow>
  );
}

function NoticeRow({ row }: { row: Extract<TimelineRow, { kind: "notice" }> }) {
  const item = row.item;
  if (item.code.startsWith("git.")) return <GitNoticeRow item={item} />;
  const code = notices.find((n) => n === item.code);
  return (
    <WorkLogRow
      data-notice={item.code}
      icon={
        <span className="flex size-4 items-center justify-center text-icon-muted">
          <ZapIcon aria-hidden className="block size-4 shrink-0 stroke-2 opacity-70 light:brightness-60" />
        </span>
      }
      label={
        <span className="whitespace-pre-wrap text-foreground/80" role="note">
          {code ? t(`notice.${code}`, { branch: item.branch || "" }) : item.text}
          {code && item.text ? <span className="block font-mono text-muted-foreground text-xs">{item.text}</span> : null}
        </span>
      }
      wrapLabel
    />
  );
}

function StopRow({ row }: { row: Extract<TimelineRow, { kind: "stop" }> }) {
  const warning = row.stop !== "failed";
  const label = warning ? t(row.stop === "refusal" ? "chat.refused" : "chat.cut") : t("chat.turnFailed");
  return (
    <WorkLogRow
      icon={<CircleAlertIcon className={cn("size-4", warning ? "text-warning" : "text-destructive")} />}
      label={
        <span className={cn("font-medium text-sm", warning ? "text-warning-foreground" : "text-destructive-foreground")} role={warning ? undefined : "alert"}>
          {label}
        </span>
      }
      wrapLabel
    >
      {!warning && row.error ? <p className="ms-7.5 whitespace-pre-wrap break-words py-1 text-foreground/80 text-sm leading-relaxed">{row.error}</p> : null}
    </WorkLogRow>
  );
}

// TurnChangesRow are the files a turn changed, at its end, which open the turn's diffs in the panel beside the thread.
function TurnChangesRow({ changed }: { changed: Changed }) {
  const ctx = use(TimelineRowCtx);
  const shown = changed.files.slice(0, 6);
  const more = changed.files.length - shown.length + changed.more;
  const sum = (k: "additions" | "deletions") => changed.files.reduce((n, f) => n + f[k], 0);
  const openIn = use(EditorLinkCtx);
  const see = () => openPanel({ kind: "turn", chat: ctx.chat, seq: changed.seq });
  return (
    <div className="mx-1 rounded-xl border border-border bg-card text-sm" data-seq={changed.seq} data-slot="turn-changes">
      <button
        className={cn(
          "flex w-full cursor-pointer items-center gap-3 rounded-xl px-3 py-2.5 text-left transition-colors hover:bg-accent/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/70",
          shown.length > 0 && "rounded-b-none pb-1.5",
        )}
        onClick={see}
        type="button"
      >
        <FileDiffIcon className="size-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 flex-1">
          <span className="block font-medium">
            {changed.unread && !changed.files.length ? t("chat.changesUnread") : tn("chat.filesChanged", changed.files.length + changed.more)}
          </span>
          {changed.files.length > 0 ? <Lines add={sum("additions")} className="block text-xs" del={sum("deletions")} /> : null}
        </span>
        <span className="shrink-0 text-muted-foreground text-xs">{t("chat.seeChanges")}</span>
      </button>
      {shown.length > 0 ? (
        <div className="ms-10 me-3 pb-2.5">
          {shown.map((f) => (
            <div className="flex min-h-5 items-center gap-2 text-xs" data-file={f.path} key={f.path}>
              <button
                className="min-w-0 cursor-pointer truncate text-left font-mono text-2xs text-secondary-label hover:text-foreground"
                onClick={see}
                title={f.path}
                type="button"
              >
                {f.path}
              </button>
              <Lines add={f.additions} del={f.deletions} />
              {openIn && (
                <Hint label={t("git.inEditor")}>
                  <a
                    aria-label={t("git.openFile", { file: f.path })}
                    className="-me-1 flex size-5 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground"
                    data-editor-link
                    href={openIn(f.path)}
                  >
                    <SquareArrowOutUpRightIcon className="size-3" />
                  </a>
                </Hint>
              )}
            </div>
          ))}
          {more > 0 ? <p className="py-0.5 text-muted-foreground text-xs">{t("chat.moreFiles", { n: more })}</p> : null}
        </div>
      ) : null}
    </div>
  );
}

function Lines({ add, del, className = "ms-auto shrink-0" }: { add: number; del: number; className?: string }) {
  return (
    <span className={cn("tabular-nums", className)}>
      <span className="text-success-foreground">+{add}</span> <span className="text-destructive-foreground">−{del}</span>
    </span>
  );
}

const kamarCardOf = (item: Extract<Item, { type: "tool" }>) => cardOf(item.tool, item.input, item.result, item.failed);

function TimelineRowFrame({ row }: { row: TimelineRow }) {
  return (
    <div className="messages-timeline-row-frame">
      <div className="chat-content-lane overflow-x-clip" data-timeline-root="true">
        <TimelineRowContent row={row} />
      </div>
    </div>
  );
}

// TurnTimeline is a turn of the agent's as the rows of T3 Code's timeline, with the groups the user opened in it.
function TurnTimeline({ chat, agent, turn, waits }: { chat: string; agent: string; turn: Turn; waits: boolean }) {
  const [groups, setGroups] = useState<ReadonlySet<string>>(new Set());
  const [open, setOpen] = useState(false);
  const rows = turnRows(turn, { chat, live: turn.running, waits, groups, open });
  const ctx = {
    chat,
    agent,
    onToggleWorkGroup: (id: string) =>
      setGroups((was) => {
        const next = new Set(was);
        if (!next.delete(id)) next.add(id);
        return next;
      }),
    onToggleTurnFold: () => setOpen((was) => !was),
  };
  return (
    <TimelineRowCtx.Provider value={ctx}>
      <article
        aria-label={agent}
        className="min-w-0 scroll-mt-6"
        data-seq-from={firstSeq(turn.items)}
        data-seq-to={lastSeq(turn.items)}
        data-turn={turn.running ? "running" : turn.stop || "cut"}
      >
        {rows.map((row) => (
          <TimelineRowFrame key={row.id} row={row} />
        ))}
      </article>
    </TimelineRowCtx.Provider>
  );
}

// TimelineEntry is a message of the user's or a turn of the agent's, Claude unless agent names another. A turn that ended
// is drawn again only when a call it made, as of a subagent in the background, ends after it.
export const TimelineEntry = memo(
  function TimelineEntry({ chat, row, waits, agent = "Claude" }: { chat: string; row: Row; waits: boolean; agent?: string }) {
    if (row.type === "user")
      return (
        <TimelineRowCtx.Provider value={{ chat, agent, onToggleWorkGroup: () => {}, onToggleTurnFold: () => {} }}>
          <div className="messages-timeline-row-frame">
            <div className="chat-content-lane pb-4">
              <UserMessageRow chat={chat} row={row} />
            </div>
          </div>
        </TimelineRowCtx.Provider>
      );
    return <TurnTimeline agent={agent} chat={chat} turn={row} waits={waits} />;
  },
  (a, b) => a.chat === b.chat && a.waits === b.waits && a.agent === b.agent && same(a.row, b.row),
);

function same(a: Row, b: Row): boolean {
  if (a.key !== b.key) return false;
  if (a.type === "user" || b.type === "user") return a.type === b.type;
  return (
    !a.running &&
    !b.running &&
    a.stop === b.stop &&
    a.cost === b.cost &&
    a.changed?.seq === b.changed?.seq &&
    a.items.length === b.items.length &&
    a.items.every((item, i) => sameEnd(item, b.items[i]))
  );
}

function sameEnd(a: Item, b: Item): boolean {
  if (a.type !== "tool" || b.type !== "tool") return a.type === b.type;
  return a.result === b.result && a.detail === b.detail && a.answered?.decision === b.answered?.decision;
}
