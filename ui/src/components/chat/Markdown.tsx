// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
import { Check, Copy, WrapText } from "lucide-react";
import { memo, useEffect, useRef, useState, type ReactNode } from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkBreaks from "remark-breaks";
import remarkGfm from "remark-gfm";
import { Button } from "~/components/ui/button";
import { Hint } from "~/components/ui/tooltip";
import { codeOf } from "~/chat/code";
import { useHighlighted } from "~/chat/highlight";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";

// useCopied copies a text and says so for a moment.
export function useCopied(timeout = 1200) {
  const [copied, setCopied] = useState(false);
  const timer = useRef<number>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const copy = (text: string) =>
    navigator.clipboard?.writeText(text).then(() => {
      setCopied(true);
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => setCopied(false), timeout);
    });
  return { copied, copy };
}

export function CopyButton({ text, className }: { text: string; className?: string }) {
  const { copied, copy } = useCopied();
  const label = copied ? t("chat.copied") : t("chat.copy");
  return (
    <Hint label={label}>
      <Button aria-label={label} className={className} onClick={() => copy(text)} size="icon-xs" variant="ghost-muted">
        {copied ? <Check /> : <Copy />}
      </Button>
    </Hint>
  );
}

// CodeBlock is a block of code with its language or its file on top, and buttons to wrap its lines and copy it.
export function CodeBlock({ code, language, title, live = false }: { code: string; language: string; title?: string; live?: boolean }) {
  const [wrapped, setWrapped] = useState(true);
  const { copied, copy } = useCopied();
  const body = code.replace(/\n$/, "");
  const html = useHighlighted(body, language, live);
  const wrapLabel = wrapped ? t("tl.noWrap") : t("tl.wrapLines");
  const copyLabel = copied ? t("chat.copied") : t("tl.copyCode");
  return (
    <div
      className="chat-markdown-codeblock my-[0.65rem] overflow-hidden rounded-lg border border-border/70 bg-secondary text-start leading-snug dark:border-transparent dark:bg-input/32"
      data-code={language}
      data-language={language}
      data-wrap={wrapped ? "true" : "false"}
      dir="ltr"
    >
      <div className="chat-markdown-codeblock-header flex select-none items-center justify-between gap-2 pt-1.5 pr-1.5 pb-0 pl-3">
        <span className="inline-flex min-w-0 items-center gap-1.5 font-mono text-2xs">
          <span className="truncate">{title || language}</span>
        </span>
        <span aria-label={t("tl.codeActions")} className="flex items-center gap-0.5" role="toolbar">
          <Hint label={wrapLabel}>
            <Button aria-label={wrapLabel} aria-pressed={wrapped} onClick={() => setWrapped(!wrapped)} size="icon-xs" variant={wrapped ? "secondary" : "ghost-muted"}>
              <WrapText className="size-3" />
            </Button>
          </Hint>
          <Hint label={copyLabel}>
            <Button aria-label={copyLabel} onClick={() => copy(body)} size="icon-xs" variant="ghost-muted">
              {copied ? <Check className="size-3" /> : <Copy className="size-3" />}
            </Button>
          </Hint>
        </span>
      </div>
      {html ? (
        <div className="chat-markdown-shiki shiki-block" dangerouslySetInnerHTML={{ __html: html }} />
      ) : (
        <pre>
          <code>{body}</code>
        </pre>
      )}
    </div>
  );
}

function parts(live: boolean): Components {
  return {
    pre: ({ children }: { children?: ReactNode }) => {
      const block = codeOf(children);
      return block ? <CodeBlock {...block} live={live} /> : <pre>{children}</pre>;
    },
    a: ({ children, href }) => (
      <a href={href} rel="noreferrer" target="_blank">
        {children}
      </a>
    ),
    // The policy of kamar loads no image from outside: it is a link to it.
    img: ({ alt, src }) => (
      <a href={typeof src === "string" ? src : undefined} rel="noreferrer" target="_blank">
        {alt || t("chat.image")}
      </a>
    ),
    table: ({ children }) => (
      <div className="chat-markdown-table-container overflow-x-auto">
        <table>{children}</table>
      </div>
    ),
  };
}
const whole = parts(false);
const written = parts(true);
const plain = [remarkGfm];
const broken = [remarkGfm, remarkBreaks];

// Markdown is what Claude wrote; live says it still writes it, and lineBreaks keeps each line where it was written.
export const Markdown = memo(function Markdown({ text, live = false, lineBreaks = true, className }: { text: string; live?: boolean; lineBreaks?: boolean; className?: string }) {
  return (
    <div
      className={cn("chat-markdown w-full min-w-0 text-foreground/90 text-sm leading-relaxed [overflow-wrap:anywhere] [word-break:break-word]", className)}
      data-streaming={live ? "" : undefined}
    >
      <ReactMarkdown components={live ? written : whole} remarkPlugins={lineBreaks ? broken : plain}>
        {text}
      </ReactMarkdown>
    </div>
  );
});
