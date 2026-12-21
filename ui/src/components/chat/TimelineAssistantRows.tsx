// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { GitForkIcon } from "lucide-react";
import { use } from "react";
import type { Meta, TimelineRow } from "~/chat/timeline";
import { forkChat } from "~/components/ChatMenu";
import { Button } from "~/components/ui/button";
import { Hint } from "~/components/ui/tooltip";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { Markdown } from "./Markdown";
import { MessageCopyButton } from "./MessageCopyButton";
import { formatChatTimestampTooltip, formatDayAwareTimestamp, MessageAuthorHeading } from "./TimelineRowParts";
import { TimelineRowCtx } from "./TimelineWorkGroupRows";

export function costText(usd: number): string {
  return usd > 0 && usd < 0.01 ? "< $0.01" : "$" + usd.toFixed(2);
}

export function tokensText(n: number): string {
  if (n < 1000) return String(n);
  return n < 1_000_000 ? Math.round(n / 1000) + "k" : (n / 1_000_000).toFixed(1) + "M";
}

export function AssistantTimelineRow({ row }: { row: Extract<TimelineRow, { kind: "assistant" }> }) {
  const { agent } = use(TimelineRowCtx);
  const text = !row.streaming && row.text.trim().length === 0 ? t("tl.empty") : row.text;
  return (
    <div className="relative min-w-0 px-1 py-0.5">
      <MessageAuthorHeading>{agent}</MessageAuthorHeading>
      <Markdown live={row.streaming} text={text} />
      {row.meta ? <AssistantMessageMeta className="mt-1.5" meta={row.meta} /> : null}
    </div>
  );
}

// ForkButton starts a conversation that goes on from this one as it stood after the event seq.
export function ForkButton({ seq, label = t("chats.forkHere") }: { seq: number; label?: string }) {
  const { chat } = use(TimelineRowCtx);
  if (!seq) return null;
  return (
    <Hint label={label}>
      <Button aria-label={label} data-fork={seq} onClick={() => forkChat(chat, seq)} size="xs" type="button" variant="ghost">
        <GitForkIcon className="size-3" />
      </Button>
    </Hint>
  );
}

export function AssistantMetaTimelineRow({ row }: { row: Extract<TimelineRow, { kind: "assistant-meta" }> }) {
  return (
    <div className="px-1">
      <AssistantMessageMeta alwaysVisible className="mt-0.5" meta={row.meta} />
    </div>
  );
}

function AssistantMessageMeta({ className, meta, alwaysVisible = false }: { className?: string; meta: Meta; alwaysVisible?: boolean }) {
  const facts = [meta.cost ? costText(meta.cost) : "", meta.tokens ? t("chat.tokens", { n: tokensText(meta.tokens) }) : ""].filter(Boolean);
  return (
    <div
      className={cn(
        "flex items-center gap-2 text-xs tabular-nums transition-opacity duration-200",
        alwaysVisible ? "opacity-100" : "pointer-coarse:opacity-100 opacity-0 focus-within:opacity-100 group-hover/assistant:opacity-100",
        className,
      )}
    >
      {meta.text.trim() ? <MessageCopyButton text={meta.text} variant="ghost" /> : null}
      <ForkButton seq={meta.seq} />
      {facts.length > 0 ? (
        <p className="text-muted-foreground text-xs tabular-nums" data-slot="cost">
          {facts.join(" · ")}
        </p>
      ) : null}
      {meta.at ? (
        <Hint label={formatChatTimestampTooltip(meta.at)}>
          <p className="text-muted-foreground text-xs tabular-nums">{formatDayAwareTimestamp(meta.at)}</p>
        </Hint>
      ) : null}
    </div>
  );
}
