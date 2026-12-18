// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import {
  Bell,
  Brain,
  ChevronRight,
  FileDiff,
  FilePen,
  FileText,
  GitFork,
  Globe,
  Hammer,
  LoaderCircle,
  MessageCircleQuestionMark,
  Search,
  SquareTerminal,
  TriangleAlert,
  Users,
  type LucideIcon,
} from "lucide-react";
import { memo, useState, type ReactNode } from "react";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "~/components/ui/collapsible";
import { sizeText } from "~/chat/files";
import { mentionName, mentionRef, splitMentions } from "~/chat/mention";
import { answerText, askTool, changesOf, folded, questionsOf, subjectOf, toolName, type Changed, type Item, type Row, type Work } from "~/chat/thread";
import type { ChatFile } from "~/chat/types";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { cardOf, noticeOf, pageCommentOf, repeated } from "~/chat/cards";
import { forkChat } from "~/components/ChatMenu";
import { Button } from "~/components/ui/button";
import { Hint } from "~/components/ui/tooltip";
import { openPanel } from "./DiffPanel";
import { CardChat, KamarCard } from "./KamarCard";
import { CopyButton, Markdown } from "./Markdown";

const shown = "opacity-0 focus-visible:opacity-100 pointer-coarse:opacity-100";

// ForkButton starts a conversation that goes on from this one as it stood after the event seq.
function ForkButton({ chat, seq, className }: { chat: string; seq: number; className?: string }) {
  if (!seq) return null;
  return (
    <Hint label={t("chats.forkHere")}>
      <Button aria-label={t("chats.forkHere")} className={className} data-fork={seq} onClick={() => forkChat(chat, seq)} size="icon-xs" variant="ghost-muted">
        <GitFork />
      </Button>
    </Hint>
  );
}

const seqs = (items: Item[]) => items.map((i) => Number(i.key)).filter((n) => Number.isFinite(n) && n > 0);

// firstSeq is the earliest kept event of a turn.
function firstSeq(items: Item[]): number {
  return Math.min(...seqs(items), Number.MAX_SAFE_INTEGER);
}

// lastSeq is the latest kept event of a turn.
function lastSeq(items: Item[]): number {
  return Math.max(0, ...seqs(items));
}

const icons: Record<string, LucideIcon> = { read: FileText, edit: FilePen, search: Search, execute: SquareTerminal, fetch: Globe, think: Users };

export function timeText(seconds: number): string {
  if (seconds < 60) return t("time.s", { n: seconds });
  return t("time.ms", { m: Math.floor(seconds / 60), s: seconds % 60 });
}

function costText(usd: number): string {
  return usd > 0 && usd < 0.01 ? "< $0.01" : "$" + usd.toFixed(2);
}

function tokensText(n: number): string {
  if (n < 1000) return String(n);
  return n < 1_000_000 ? Math.round(n / 1000) + "k" : (n / 1_000_000).toFixed(1) + "M";
}

// Fold is a line of what Claude did, which opens to show the rest. What it holds is drawn only once open.
function Fold({
  icon: Icon,
  label,
  subject,
  end,
  failed,
  busy,
  children,
  ...data
}: {
  icon: LucideIcon;
  label: string;
  subject?: string;
  end?: ReactNode;
  failed?: boolean;
  busy?: boolean;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  return (
    <Collapsible onOpenChange={setOpen} open={open} {...data}>
      <CollapsibleTrigger className="group -ms-1.5 flex min-h-7 w-full max-w-full items-center gap-2 rounded-md px-1.5 text-start text-muted-foreground text-xs outline-none hover:bg-accent/60 focus-visible:ring-2 focus-visible:ring-ring">
        {busy ? <LoaderCircle className="size-3.5 shrink-0 motion-safe:animate-spin" /> : <Icon className={cn("size-3.5 shrink-0", failed && "text-destructive-foreground")} />}
        <span className="shrink-0 font-medium text-foreground/80">{label}</span>
        {subject && <span className="min-w-0 truncate font-mono text-2xs">{subject}</span>}
        {end && <span className={cn("shrink-0 text-2xs tabular-nums", failed && "text-destructive-foreground")}>{end}</span>}
        <ChevronRight className="size-3.5 shrink-0 opacity-60 transition-transform group-data-panel-open:rotate-90 motion-reduce:transition-none" />
      </CollapsibleTrigger>
      <CollapsiblePanel>
        <div className="ms-5 mt-1 mb-2 min-w-0">{children}</div>
      </CollapsiblePanel>
    </Collapsible>
  );
}

const output = "max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-lg border bg-card px-3 py-2 font-mono text-2xs leading-4.5";

function Tool({ item, live }: { item: Extract<Item, { type: "tool" }>; live?: boolean }) {
  if (item.tool === askTool) return <Questions item={item} />;
  const card = cardOf(item.tool, item.input, item.result, item.failed);
  if (card) return <KamarCard at={item.at} call={item.id} card={card} live={live} />;
  const denied = item.answered?.decision === "deny";
  const changes = item.kind === "edit" ? changesOf(item.input) : [];
  const command = item.kind === "execute" && typeof item.input.command === "string" ? item.input.command : "";
  const end = denied ? t("chat.denied") : item.failed ? t("chat.failedTool") : item.seconds ? timeText(item.seconds) : "";
  return (
    <Fold busy={item.open} data-tool={item.tool} end={end} failed={item.failed} icon={icons[item.kind] || Hammer} label={toolName(item.tool)} subject={subjectOf(item.input)}>
      <div className="flex flex-col gap-2">
        {changes.length > 0 ? (
          <div className="max-h-96 overflow-auto rounded-lg border bg-card py-1 font-mono text-2xs leading-4.5">
            {changes.map((c, i) => (
              <div className={cn("whitespace-pre-wrap break-words px-3", c.sign === "+" ? "bg-success/10" : "bg-destructive/10")} key={i}>
                <span aria-hidden="true" className="me-2 select-none opacity-60">
                  {c.sign}
                </span>
                {c.text}
              </div>
            ))}
          </div>
        ) : (
          Object.keys(item.input).length > 0 && <pre className={output}>{command || JSON.stringify(item.input, null, 2)}</pre>
        )}
        {item.result !== undefined && (
          <pre className={cn(output, item.failed && "text-destructive-foreground")} data-slot="tool-result">
            {item.result || t("chat.noOutput")}
          </pre>
        )}
        {item.detail && <pre className={output}>{item.detail}</pre>}
        {item.answered?.text && <p className="text-muted-foreground text-xs">{t("chat.youSaid", { text: item.answered.text })}</p>}
      </div>
    </Fold>
  );
}

// Questions are those Claude asked, with what the user answered. While they wait, their card asks them.
function Questions({ item }: { item: Extract<Item, { type: "tool" }> }) {
  if (!item.answered) return null;
  return (
    <div className="my-2 flex flex-col gap-2 rounded-xl border bg-card px-3.5 py-3 text-sm" data-slot="answered">
      {questionsOf(item.input).map((q) => (
        <div key={q.question}>
          <p className="flex items-start gap-2 text-muted-foreground text-xs">
            <MessageCircleQuestionMark className="mt-px size-3.5 shrink-0" />
            {q.question}
          </p>
          <p className="ms-5.5 font-medium">{answerText(item.answered?.answers?.[q.question] || "") || t("chat.unanswered")}</p>
        </div>
      ))}
      {item.answered.text && <p className="ms-5.5">{item.answered.text}</p>}
    </div>
  );
}

const notices = ["ended", "restarted", "not_started", "lost", "interrupted", "no_files", "worktree_kept", "model_kept", "mode_kept", "not_resumed", "model_refused"] as const;

function Notice({ item }: { item: Extract<Item, { type: "notice" }> }) {
  const code = notices.find((n) => n === item.code);
  return (
    <div className="my-2 flex items-start gap-2 rounded-lg bg-muted px-3 py-2 text-muted-foreground text-xs" data-notice={item.code} role="note">
      <TriangleAlert className="mt-px size-3.5 shrink-0" />
      <div className="min-w-0 whitespace-pre-wrap break-words">
        {code ? t(`notice.${code}`, { branch: item.branch || "" }) : item.text}
        {code && item.text && <p className="mt-1 font-mono text-2xs">{item.text}</p>}
      </div>
    </div>
  );
}

function Piece({ item, live, hide }: { item: Item | Work; live?: boolean; hide?: Set<string> }) {
  switch (item.type) {
    case "text":
      return <Markdown className="my-2" live={item.live} text={item.text} />;
    case "thinking":
      return (
        <Fold
          busy={item.live}
          data-slot="thinking"
          icon={Brain}
          label={item.live ? t("chat.thinking") : item.seconds ? t("chat.thought", { time: timeText(item.seconds) }) : t("chat.thoughtShort")}
        >
          <Markdown className="text-muted-foreground" live={item.live} text={item.text} />
        </Fold>
      );
    case "tool":
      return hide?.has(item.key) ? null : <Tool item={item} live={live} />;
    case "notice":
      return <Notice item={item} />;
    case "work":
      return (
        <Fold data-slot="work" icon={Hammer} label={t("chat.steps", { n: item.items.length })}>
          {item.items.map((i) => (
            <Piece item={i} key={i.key} />
          ))}
        </Fold>
      );
  }
}

function Turn({ chat, row, waits, agent }: { chat: string; row: Extract<Row, { type: "turn" }>; waits: boolean; agent: string }) {
  const hidden = repeated(row.items);
  const last = row.items.at(-1);
  // Something moves while Claude has said nothing yet, or thinks what to do next.
  const idle = row.running && !waits && !(last && "live" in last) && !(last?.type === "tool" && last.open);
  const said = row.items
    .filter((i) => i.type === "text")
    .map((i) => i.text)
    .join("\n\n");
  const facts = [row.seconds ? timeText(row.seconds) : "", row.cost ? costText(row.cost) : "", row.tokens ? t("chat.tokens", { n: tokensText(row.tokens) }) : ""].filter(Boolean);
  return (
    <article
      aria-label={agent}
      className="group/turn min-w-0 scroll-mt-6"
      data-seq-from={firstSeq(row.items)}
      data-seq-to={lastSeq(row.items)}
      data-turn={row.running ? "running" : row.stop || "cut"}
    >
      {folded(row.items, row.running).map((i) => (
        <Piece item={i} key={i.key} live={row.running} hide={hidden} />
      ))}
      {idle && (
        <p className="flex items-center gap-2 py-1 text-muted-foreground text-xs" role="status">
          <span className="size-2 rounded-full bg-info motion-safe:animate-status-pulse" />
          {t("chat.working")}
        </p>
      )}
      {row.stop === "failed" && (
        <p className="my-2 whitespace-pre-wrap break-words rounded-lg bg-destructive/10 px-3 py-2 text-destructive-foreground text-xs" role="alert">
          {row.error || t("chat.turnFailed")}
        </p>
      )}
      {row.stop && !["failed", "end_turn", "cancelled"].includes(row.stop) && (
        <p className="my-2 text-warning-foreground text-xs">{t(row.stop === "refusal" ? "chat.refused" : "chat.cut")}</p>
      )}
      {row.changed && <TurnChanges chat={chat} changed={row.changed} />}
      {!row.running && (facts.length > 0 || said) && (
        <footer className="flex h-6 items-center gap-1 text-2xs text-muted-foreground tabular-nums">
          <span data-slot="cost">{facts.join(" · ")}</span>
          {said && <CopyButton className="opacity-0 focus-visible:opacity-100 group-hover/turn:opacity-100 pointer-coarse:opacity-100" text={said} />}
          <ForkButton chat={chat} className={cn(shown, "group-hover/turn:opacity-100")} seq={lastSeq(row.items)} />
        </footer>
      )}
    </article>
  );
}

// TurnChanges are the files a turn changed, at its end, which open the turn's diffs in the panel beside the thread.
function TurnChanges({ chat, changed }: { chat: string; changed: Changed }) {
  const shown = changed.files.slice(0, 6);
  const more = changed.files.length - shown.length + changed.more;
  const sum = (k: "additions" | "deletions") => changed.files.reduce((n, f) => n + f[k], 0);
  return (
    <button
      className="my-2 block w-full overflow-hidden rounded-lg border bg-card text-left text-xs hover:bg-accent/40"
      data-seq={changed.seq}
      data-slot="turn-changes"
      onClick={() => openPanel({ kind: "turn", chat, seq: changed.seq })}
      type="button"
    >
      <span className="flex items-center gap-2 px-3 py-2">
        <FileDiff className="size-3.5 shrink-0 text-muted-foreground" />
        <span className="font-medium">{changed.unread && !changed.files.length ? t("chat.changesUnread") : tn("chat.filesChanged", changed.files.length + changed.more)}</span>
        {changed.files.length > 0 && <Lines add={sum("additions")} className="" del={sum("deletions")} />}
        <span className="ms-auto text-muted-foreground">{t("chat.seeChanges")}</span>
      </span>
      {shown.length > 0 && (
        <span className="block border-t px-3 py-1.5">
          {shown.map((f) => (
            <span className="flex items-center gap-2 py-0.5" key={f.path}>
              <span className="min-w-0 truncate font-mono text-2xs" title={f.path}>
                {f.path}
              </span>
              <Lines add={f.additions} del={f.deletions} />
            </span>
          ))}
          {more > 0 && <span className="block py-0.5 text-muted-foreground">{t("chat.moreFiles", { n: more })}</span>}
        </span>
      )}
    </button>
  );
}

function Lines({ add, del, className = "ms-auto" }: { add: number; del: number; className?: string }) {
  return (
    <span className={cn("shrink-0 tabular-nums", className)}>
      <span className="text-success-foreground">+{add}</span> <span className="text-destructive-foreground">−{del}</span>
    </span>
  );
}

function FileChip({ chat, file }: { chat: string; file: ChatFile }) {
  const src = `/api/chats/${chat}/files/${encodeURIComponent(file.id || "")}`;
  if (file.id && file.type?.startsWith("image/"))
    return (
      <a data-file={file.name} href={src} rel="noreferrer" target="_blank" title={file.name}>
        <img alt={file.name} className="max-h-48 max-w-60 rounded-xl border object-contain" src={src} />
      </a>
    );
  return (
    <a
      className="flex h-8 max-w-60 items-center gap-2 rounded-lg border bg-card px-2.5 text-xs hover:bg-accent"
      data-file={file.name}
      download={file.name}
      href={file.id ? src : undefined}
    >
      <FileText className="size-3.5 shrink-0 text-muted-foreground" />
      <span className="min-w-0 truncate">{file.name}</span>
      <span className="shrink-0 text-muted-foreground">{sizeText(file.size)}</span>
    </a>
  );
}

// KamarSaid is what kamar told the conversation of a task it follows, which woke its agent.
function KamarSaid({ notice }: { notice: NonNullable<ReturnType<typeof noticeOf>> }) {
  return (
    <a
      className="mx-auto flex max-w-full items-center gap-2 rounded-full bg-muted px-3 py-1 text-muted-foreground text-xs hover:text-foreground"
      data-slot="kamar-notice"
      data-kind={notice.kind}
      {...link("/tasks/" + encodeURIComponent(notice.task))}
    >
      <Bell className="size-3.5 shrink-0" />
      <span className="min-w-0 truncate">{notice.text.split("\n")[0]}</span>
    </a>
  );
}

// CommentSaid is the user's comment on a page of the conversation's, which kamar passed on to its agent.
function CommentSaid({ comment }: { comment: NonNullable<ReturnType<typeof pageCommentOf>> }) {
  return (
    <article aria-label={t("chat.you")} className="flex flex-col items-end gap-1" data-slot="page-comment">
      <a className="flex max-w-full items-center gap-1.5 text-muted-foreground text-xs hover:text-foreground" {...link("/pages/" + encodeURIComponent(comment.page))}>
        <FileText className="size-3.5 shrink-0" />
        <span className="min-w-0 truncate">
          {t("pages.commentOn", { title: comment.title })} · {t("pages.version", { n: comment.version })} · {comment.spot || t("pages.onAll")}
        </span>
      </a>
      <p className="max-w-[85%] whitespace-pre-wrap rounded-2xl bg-muted px-4 py-2.5 text-sm">{comment.text}</p>
    </article>
  );
}

function Said({ chat, row }: { chat: string; row: Extract<Row, { type: "user" }> }) {
  const notice = noticeOf(row.text);
  if (notice) return <KamarSaid notice={notice} />;
  const comment = pageCommentOf(row.text);
  if (comment) return <CommentSaid comment={comment} />;
  const { text, mentions } = splitMentions(row.text);
  return (
    <article aria-label={t("chat.you")} className="group/said flex scroll-mt-6 flex-col items-end gap-1.5" data-seq={row.key.slice(1)} data-slot="said">
      {row.files.length > 0 && (
        <div className="flex flex-wrap justify-end gap-2">
          {row.files.map((f, i) => (
            <FileChip chat={chat} file={f} key={f.id || i} />
          ))}
        </div>
      )}
      {text && (
        <div className="flex max-w-[85%] items-end gap-1">
          <ForkButton chat={chat} className={cn(shown, "mb-2 group-hover/said:opacity-100")} seq={Number(row.key.slice(1))} />
          <CopyButton className="mb-2 opacity-0 focus-visible:opacity-100 group-hover/said:opacity-100 pointer-coarse:opacity-100" text={text} />
          <div className="min-w-0 whitespace-pre-wrap break-words rounded-2xl bg-accent px-4 py-2.5 text-sm leading-6">{text}</div>
        </div>
      )}
      {mentions.length > 0 && (
        <div className="flex flex-wrap justify-end gap-1.5">
          {mentions.map((m) => (
            <a
              className="max-w-64 truncate rounded-md bg-info/12 px-1.5 py-0.5 font-medium text-info-foreground text-xs"
              data-mention={m.kind}
              key={m.kind + m.id}
              title={m.title}
              {...link(mentionRef(m).link)}
            >
              @{mentionName(m)}
            </a>
          ))}
        </div>
      )}
    </article>
  );
}

// ThreadRow is a message of the user's or a turn of the agent's, Claude unless agent names another. A turn that ended is
// drawn again only when a call it made, as of a subagent in the background, ends after it.
export const ThreadRow = memo(
  function ThreadRow({ chat, row, waits, agent = "Claude" }: { chat: string; row: Row; waits: boolean; agent?: string }) {
    return row.type === "user" ? (
      <Said chat={chat} row={row} />
    ) : (
      <CardChat.Provider value={chat}>
        <Turn agent={agent} chat={chat} row={row} waits={waits} />
      </CardChat.Provider>
    );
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
