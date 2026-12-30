import { ChevronRight } from "lucide-react";
import { Component, memo, type ReactNode } from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { focus } from "~/app/look";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { asWritten, cleaned, folded } from "./markup";

const plugins = [remarkGfm, asWritten];

// The notes at the foot of a text go under a line, with no heading, and with no way back: a text has no places to go to.
const notes = { footnoteLabel: " ", footnoteLabelTagName: "hr", footnoteBackContent: () => [] };

const parts: Components = {
  a: ({ href = "", children }) =>
    /^\/(?![/\\])/.test(href) ? (
      <a {...link(href)}>{children}</a>
    ) : /^(https?:|mailto:|\/\/)/i.test(href) ? (
      <a href={href} rel="noreferrer noopener" target="_blank">
        {children}
      </a>
    ) : (
      // A place in the text itself, or a file beside it, is nowhere to go from here.
      <span>{children}</span>
    ),
  // The line over the notes comes with the text of a heading.
  hr: () => <hr />,
  // An image from elsewhere would tell its server that the user reads this.
  img: ({ alt }) => <span>{alt}</span>,
  summary: ({ children }) => (
    <summary
      className={cn(
        "flex cursor-pointer list-none items-start gap-1 rounded-app-badge font-medium text-app-fg phone:min-h-app-touch phone:items-center [&::-webkit-details-marker]:hidden [&_:is(h1,h2,h3,h4,h5,h6,p)]:m-0 [&_:is(h1,h2,h3,h4,h5,h6,p)]:text-[length:inherit]",
        focus,
      )}
    >
      {/* A title is often all a link, so on a phone the arrow takes the finger around it too. */}
      <ChevronRight className="mt-[0.3em] size-3.5 shrink-0 text-app-mut transition-transform motion-reduce:transition-none phone:-m-3.5 phone:box-content phone:p-3.5 [details[open]>summary>&]:rotate-90" />
      <span className="min-w-0">{children}</span>
    </summary>
  ),
};

// A text too tangled to be read, as thousands of tags one inside another, shows as it was written and takes no page with it.
class Readable extends Component<{ text: string; children: ReactNode }, { text?: string; failed?: boolean }> {
  state: { text?: string; failed?: boolean } = {};

  static getDerivedStateFromProps({ text }: { text: string }, was: { text?: string }) {
    return text === was.text ? null : { text, failed: false };
  }

  static getDerivedStateFromError() {
    return { failed: true };
  }

  render() {
    return this.state.failed ? <p className="whitespace-pre-wrap">{this.props.text}</p> : this.props.children;
  }
}

// Markdown shows a text whole, as its writer laid it out, also with HTML as GitHub takes it; a wide table or a long line of
// code scrolls inside itself.
export const Markdown = memo(function Markdown({ text, className }: { text: string; className?: string }) {
  const whole = folded(text);
  return (
    <div
      className={cn(
        "min-w-0 text-app leading-relaxed wrap-anywhere [&_a]:underline [&_a]:decoration-app-line2 [&_a]:underline-offset-3 [&_blockquote]:my-2 [&_blockquote]:border-app-line2 [&_blockquote]:border-s [&_blockquote]:ps-3 [&_code]:rounded-app-mark [&_code]:bg-app-gray-soft [&_code]:px-1 [&_code]:py-px [&_code]:font-mono [&_code]:text-[0.9em] [&_details]:my-2 [&_summary+br]:hidden [&>br]:hidden [&_details>:not(summary)]:ms-4.5 [&_h1]:mt-4 [&_h1]:font-semibold [&_h1]:text-[1.1em] [&_h2]:mt-4 [&_h2]:font-semibold [&_h2]:text-[1.1em] [&_h3]:mt-3 [&_h3]:font-medium [&_:is(h4,h5,h6)]:mt-3 [&_:is(h4,h5,h6)]:font-medium [&_hr]:my-4 [&_hr]:border-app-line [&_kbd]:rounded-app-mark [&_kbd]:border [&_kbd]:border-app-line [&_kbd]:px-1 [&_kbd]:font-mono [&_kbd]:text-[0.85em] [&_li]:my-1 [&_li:has(>input,>p>input)]:list-none [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:ps-5 [&_p]:my-2 [&_p:empty]:hidden [&_pre]:my-2 [&_pre]:overflow-x-auto [&_pre]:rounded-app-row [&_pre]:bg-app-soft [&_pre]:p-3 [&_pre]:text-app-xs [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_strong]:font-medium [&_table]:my-2 [&_table]:block [&_table]:max-w-full [&_table]:overflow-x-auto [&_td]:border-app-line [&_td]:border-t [&_td]:px-2 [&_td]:py-1.5 [&_td]:align-top [&_th]:px-2 [&_th]:py-1.5 [&_th]:text-start [&_th]:font-medium [&_ul]:my-2 [&_ul]:list-disc [&_ul]:ps-5 [&>*:first-child]:mt-0 [&>*:last-child]:mb-0",
        className,
      )}
    >
      <Readable text={text}>
        <ReactMarkdown components={parts} rehypePlugins={cleaned(whole)} remarkPlugins={plugins} remarkRehypeOptions={notes}>
          {whole}
        </ReactMarkdown>
      </Readable>
    </div>
  );
});
