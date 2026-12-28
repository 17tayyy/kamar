import { KamarMark } from "~/components/KamarMark";
import { GitHubMark } from "~/components/work/RepoChooser";

type Source = "kamar" | "github" | "linear";

// sourceOf is where an issue lives, by what kamar says of it or else by how its reference reads.
export const sourceOf = (issue: string, kind?: Source): Source => kind ?? (issue.includes("#") ? "github" : "linear");

// SourceMark says where an issue lives: kamar, GitHub or Linear.
export function SourceMark({ kind }: { kind: Source }) {
  if (kind === "kamar") return <KamarMark className="size-3" />;
  if (kind === "github") return <GitHubMark />;
  return (
    <svg aria-hidden="true" className="fill-app-linear" data-source="linear" viewBox="0 0 100 100">
      <path d="M1.2 61.5c-.2-.9.9-1.5 1.6-.8l36.5 36.5c.7.7.1 1.8-.8 1.6C20 94.5 5.5 80 1.2 61.5ZM0 46.9c0 .3.1.6.3.8l52 52c.2.2.5.3.8.3 2.4-.1 4.7-.5 7-.9.7-.2 1-1.1.4-1.7L2.6 39.4c-.6-.5-1.5-.3-1.7.5-.4 2.3-.8 4.6-.9 7ZM4.2 29.7c-.2.4-.1.8.2 1.1l64.8 64.8c.3.3.7.4 1.1.2 1.8-.8 3.5-1.7 5.2-2.7.5-.3.6-1.1.2-1.5L8.4 24.3c-.4-.4-1.2-.3-1.5.2-1 1.7-1.9 3.4-2.7 5.2ZM12.7 18.1c-.4-.4-.4-1 0-1.4C21.8 6.5 35.1 0 50 0c27.6 0 50 22.4 50 50 0 14.9-6.5 28.2-16.7 37.4-.4.3-1 .3-1.4 0L12.7 18.1Z" />
    </svg>
  );
}
