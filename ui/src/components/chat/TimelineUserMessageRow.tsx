// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { BellIcon, FileTextIcon } from "lucide-react";
import { memo, useLayoutEffect, useRef, useState } from "react";
import { noticeOf, pageCommentOf } from "~/chat/cards";
import { sizeText } from "~/chat/files";
import { mentionName, mentionRef, splitMentions } from "~/chat/mention";
import type { Row } from "~/chat/thread";
import type { ChatFile } from "~/chat/types";
import { Button } from "~/components/ui/button";
import { Hint } from "~/components/ui/tooltip";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { Markdown } from "./Markdown";
import { MessageCopyButton } from "./MessageCopyButton";
import { ForkButton } from "./TimelineAssistantRows";
import { formatChatTimestampTooltip, formatDayAwareTimestamp, MessageAuthorHeading } from "./TimelineRowParts";

type UserRow = Extract<Row, { type: "user" }>;

const ACTIONS_REVEAL_CLASS_NAME =
  "items-center text-xs tabular-nums opacity-0 transition-opacity duration-200 pointer-coarse:opacity-100 focus-within:opacity-100 group-hover:opacity-100";

const COLLAPSED_USER_MESSAGE_FADE_MASK = "linear-gradient(to bottom, black calc(100% - 1.75rem), transparent)";

const FOLDED_HEIGHT_REM = 11;

function useTallEnoughToFold() {
  const ref = useRef<HTMLDivElement>(null);
  const [tallEnough, setTallEnough] = useState(false);
  useLayoutEffect(() => {
    const content = ref.current;
    if (!content || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => {
      const remPx = Number.parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
      setTallEnough(content.offsetHeight >= FOLDED_HEIGHT_REM * 2 * remPx);
    });
    observer.observe(content);
    return () => observer.disconnect();
  }, []);
  return { ref, tallEnough };
}

const CollapsibleUserMessageBody = memo(function CollapsibleUserMessageBody({ text }: { text: string }) {
  const [expanded, setExpanded] = useState(false);
  const { ref: contentRef, tallEnough: canCollapse } = useTallEnoughToFold();
  const isCollapsed = canCollapse && !expanded;
  return (
    <div>
      <div
        className={cn("relative", isCollapsed && "max-h-44 overflow-hidden")}
        data-user-message-body="true"
        data-user-message-collapsed={isCollapsed ? "true" : "false"}
        style={isCollapsed ? { WebkitMaskImage: COLLAPSED_USER_MESSAGE_FADE_MASK, maskImage: COLLAPSED_USER_MESSAGE_FADE_MASK } : undefined}
      >
        <div ref={contentRef}>
          <Markdown className="user-message-markdown text-message-foreground" text={text} />
        </div>
      </div>
      {canCollapse ? (
        <div className="mt-1.5 flex items-center justify-end gap-2" data-user-message-footer="true">
          <Button aria-expanded={expanded} className="-ml-1" data-scroll-anchor-ignore onClick={() => setExpanded((value) => !value)} size="xs" type="button" variant="ghost-muted">
            {expanded ? t("tl.showLess") : t("tl.showFull")}
          </Button>
        </div>
      ) : null}
    </div>
  );
});

function UserFile({ chat, file }: { chat: string; file: ChatFile }) {
  const src = `/api/chats/${chat}/files/${encodeURIComponent(file.id || "")}`;
  return (
    <a
      className="flex min-w-0 cursor-pointer items-center gap-2 rounded-md py-1 text-left text-sm hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/70 focus-visible:ring-inset"
      data-file={file.name}
      download={file.name}
      href={file.id ? src : undefined}
    >
      <FileTextIcon className="size-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1">
        <span className="block truncate">{file.name}</span>
        <span className="block text-muted-foreground text-xs tabular-nums">{sizeText(file.size)}</span>
      </span>
    </a>
  );
}

// KamarSaid is what kamar told the conversation of a task it follows, which woke its agent.
function KamarSaid({ notice }: { notice: NonNullable<ReturnType<typeof noticeOf>> }) {
  return (
    <a
      className="group/timeline-row flex min-h-6 min-w-0 items-center gap-1.5 rounded-md px-0.5 py-0.5 text-secondary-label text-sm leading-relaxed hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/70 focus-visible:ring-inset"
      data-kind={notice.kind}
      data-slot="kamar-notice"
      {...link("/tasks/" + encodeURIComponent(notice.task))}
    >
      <span className="flex h-6 min-w-6 shrink-0 items-center justify-center">
        <BellIcon className="block size-4 shrink-0 stroke-2 opacity-70 light:brightness-60" />
      </span>
      <span className="min-w-0 flex-1 truncate">{notice.text.split("\n")[0]}</span>
    </a>
  );
}

export function UserMessageRow({ chat, row }: { chat: string; row: UserRow }) {
  const notice = noticeOf(row.text);
  if (notice) return <KamarSaid notice={notice} />;
  const comment = pageCommentOf(row.text);
  const { text, mentions } = comment ? { text: comment.text, mentions: [] } : splitMentions(row.text);
  const images = row.files.filter((f) => f.id && f.type?.startsWith("image/"));
  const others = row.files.filter((f) => !images.includes(f));
  const seq = Number(row.key.slice(1));
  return (
    <div className="group @container flex scroll-mt-6 flex-col items-end gap-1" data-seq={seq} data-slot={comment ? "page-comment" : "said"}>
      {comment ? (
        <a className="me-1 max-w-[80%] truncate text-2xs text-muted-foreground/70 hover:text-foreground" {...link("/pages/" + encodeURIComponent(comment.page))}>
          {t("pages.commentOn", { title: comment.title })} · {t("pages.version", { n: comment.version })} · {comment.spot || t("pages.onAll")}
        </a>
      ) : null}
      {images.length > 0 ? (
        <div className="flex max-w-[80%] flex-wrap justify-end gap-1">
          {images.map((f, i) => {
            const src = `/api/chats/${chat}/files/${encodeURIComponent(f.id || "")}`;
            return (
              <a data-file={f.name} href={src} key={f.id || i} rel="noreferrer" target="_blank" title={f.name}>
                <img alt={f.name} className="max-h-48 max-w-60 rounded-2xl object-contain" src={src} />
              </a>
            );
          })}
        </div>
      ) : null}
      {text || others.length > 0 ? (
        <div className={cn("relative min-w-0 max-w-[80%] rounded-2xl bg-message p-3 text-message-foreground", images.length > 0 && "rounded-tr-md")} data-user-message-bubble="">
          <MessageAuthorHeading>{t("chat.you")}</MessageAuthorHeading>
          {others.length > 0 ? (
            <div className={cn("flex flex-col gap-1", text && "mb-2")}>
              {others.map((f, i) => (
                <UserFile chat={chat} file={f} key={f.id || i} />
              ))}
            </div>
          ) : null}
          {text ? <CollapsibleUserMessageBody text={text} /> : null}
        </div>
      ) : null}
      {mentions.length > 0 ? (
        <div className="flex max-w-[80%] flex-wrap justify-end gap-1.5">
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
      ) : null}
      <div className={cn("flex w-full max-w-[80%] justify-end pe-1", ACTIONS_REVEAL_CLASS_NAME)}>
        <div className="flex shrink-0 items-center justify-end gap-x-2 gap-y-0.5">
          <Hint label={formatChatTimestampTooltip(row.at)}>
            <p className="text-muted-foreground text-xs tabular-nums">{formatDayAwareTimestamp(row.at)}</p>
          </Hint>
          <div className="flex items-center gap-0.5">
            <ForkButton seq={seq} />
            {text ? <MessageCopyButton text={text} variant="ghost" /> : null}
          </div>
        </div>
      </div>
    </div>
  );
}
