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

export function CopyButton({ text, className }: { text: string; className?: string }) {
  const [copied, setCopied] = useState(false);
  const timer = useRef<number>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const label = copied ? t("chat.copied") : t("chat.copy");
  return (
    <Hint label={label}>
      <Button
        aria-label={label}
        className={className}
        onClick={() =>
          navigator.clipboard?.writeText(text).then(() => {
            setCopied(true);
            window.clearTimeout(timer.current);
            timer.current = window.setTimeout(() => setCopied(false), 1200);
          })
        }
        size="icon-xs"
        variant="ghost-muted"
      >
        {copied ? <Check /> : <Copy />}
      </Button>
    </Hint>
  );
}

// CodeBlock is a block of code with its language or its file on top, and buttons to wrap its lines and copy it.
export function CodeBlock({ code, language, title, live = false }: { code: string; language: string; title?: string; live?: boolean }) {
  const [wrap, setWrap] = useState(false);
  const html = useHighlighted(code.replace(/\n$/, ""), language, live);
  const body = cn("overflow-x-auto px-3.5 pt-1 pb-3 font-mono text-xs leading-5", wrap && "whitespace-pre-wrap break-words [&_pre]:whitespace-pre-wrap");
  return (
    <div className="my-3 overflow-hidden rounded-lg border bg-card" data-code={language}>
      <div className="flex h-9 items-center gap-1 ps-3.5 pe-1.5 text-muted-foreground text-xs">
        <span className="min-w-0 flex-1 truncate">{title || language}</span>
        <Hint label={t("chat.wrap")}>
          <Button
            aria-label={t("chat.wrap")}
            aria-pressed={wrap}
            className={cn(wrap && "bg-accent text-foreground")}
            onClick={() => setWrap(!wrap)}
            size="icon-xs"
            variant="ghost-muted"
          >
            <WrapText />
          </Button>
        </Hint>
        <CopyButton text={code.replace(/\n$/, "")} />
      </div>
      {html ? (
        <div className={cn(body, "shiki-block")} dangerouslySetInnerHTML={{ __html: html }} />
      ) : (
        <pre className={body}>
          <code>{code}</code>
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
    code: ({ children, className }) => <code className={cn("rounded bg-accent px-1 py-0.5 font-mono text-[0.85em]", className)}>{children}</code>,
    a: ({ children, href }) => (
      <a className="font-medium underline decoration-muted-foreground/50 underline-offset-3 hover:decoration-foreground" href={href} rel="noreferrer" target="_blank">
        {children}
      </a>
    ),
    // The policy of kamar loads no image from outside: it is a link to it.
    img: ({ alt, src }) => (
      <a className="underline" href={typeof src === "string" ? src : undefined} rel="noreferrer" target="_blank">
        {alt || t("chat.image")}
      </a>
    ),
    table: ({ children }) => (
      <div className="my-3 overflow-x-auto rounded-lg border">
        <table className="w-full border-collapse text-sm [&_td]:border-t [&_td]:px-3 [&_td]:py-1.5 [&_td]:align-top [&_th]:bg-muted [&_th]:px-3 [&_th]:py-1.5 [&_th]:text-start [&_th]:font-medium">
          {children}
        </table>
      </div>
    ),
  };
}
const whole = parts(false);
const written = parts(true);

// Markdown is what Claude wrote; live says it still writes it.
export const Markdown = memo(function Markdown({ text, live = false, className }: { text: string; live?: boolean; className?: string }) {
  return (
    <div
      className={cn(
        "min-w-0 break-words text-sm leading-6 [&>*:first-child]:mt-0 [&>*:last-child]:mb-0 [&_blockquote]:my-3 [&_blockquote]:rounded-lg [&_blockquote]:bg-muted [&_blockquote]:px-3.5 [&_blockquote]:py-2 [&_blockquote]:text-muted-foreground [&_blockquote>:first-child]:mt-0 [&_blockquote>:last-child]:mb-0 [&_h1]:mt-6 [&_h1]:mb-2 [&_h1]:font-semibold [&_h1]:text-lg [&_h2]:mt-5 [&_h2]:mb-2 [&_h2]:font-semibold [&_h2]:text-base [&_h3]:mt-4 [&_h3]:mb-1.5 [&_h3]:font-semibold [&_hr]:my-5 [&_li]:my-1 [&_ol]:my-2.5 [&_ol]:list-decimal [&_ol]:ps-6 [&_p]:my-2.5 [&_ul]:my-2.5 [&_ul]:list-disc [&_ul]:ps-5 [&_li.task-list-item]:list-none [&_.contains-task-list]:ps-0 [&_input]:me-2 [&_input]:align-middle",
        className,
      )}
    >
      <ReactMarkdown components={live ? written : whole} remarkPlugins={[remarkGfm, remarkBreaks]}>
        {text}
      </ReactMarkdown>
    </div>
  );
});
