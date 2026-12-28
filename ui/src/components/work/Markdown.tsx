import { memo } from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { cn } from "~/lib/utils";
import { link } from "~/router";

const plugins = [remarkGfm];

// Markdown shows a text whole, as its writer laid it out; a wide table or a long line of code scrolls inside itself.
export const Markdown = memo(function Markdown({ text, className }: { text: string; className?: string }) {
  return (
    <div
      className={cn(
        "min-w-0 text-app leading-relaxed wrap-anywhere [&_a]:underline [&_a]:decoration-app-line2 [&_a]:underline-offset-3 [&_code]:rounded-app-mark [&_code]:bg-app-gray-soft [&_code]:px-1 [&_code]:py-px [&_code]:font-mono [&_code]:text-[0.9em] [&_h1]:mt-4 [&_h1]:font-semibold [&_h1]:text-[1.1em] [&_h2]:mt-4 [&_h2]:font-semibold [&_h2]:text-[1.1em] [&_h3]:mt-3 [&_h3]:font-medium [&_hr]:my-4 [&_hr]:border-app-line [&_li]:my-1 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:ps-5 [&_p]:my-2 [&_pre]:my-2 [&_pre]:overflow-x-auto [&_pre]:rounded-app-row [&_pre]:bg-app-soft [&_pre]:p-3 [&_pre]:text-app-xs [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_strong]:font-medium [&_table]:my-2 [&_table]:block [&_table]:max-w-full [&_table]:overflow-x-auto [&_td]:border-app-line [&_td]:border-t [&_td]:px-2 [&_td]:py-1.5 [&_td]:align-top [&_th]:px-2 [&_th]:py-1.5 [&_th]:text-start [&_th]:font-medium [&_ul]:my-2 [&_ul]:list-disc [&_ul]:ps-5 [&>*:first-child]:mt-0 [&>*:last-child]:mb-0",
        className,
      )}
    >
      <ReactMarkdown
        components={{
          a: ({ href, children }) =>
            href?.startsWith("/") ? (
              <a {...link(href)}>{children}</a>
            ) : (
              <a href={href} rel="noreferrer noopener" target="_blank">
                {children}
              </a>
            ),
          // An image from elsewhere would tell its server that the user reads this.
          img: ({ alt }) => <span>{alt}</span>,
        }}
        remarkPlugins={plugins}
      >
        {text}
      </ReactMarkdown>
    </div>
  );
});
