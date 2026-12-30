import type { ReactElement } from "react";
import { repoApart, type FrameData } from "~/data/frame";
import { cn } from "~/lib/utils";

// WithRepo is a line a row says of a pull request, after the name of its repository where the project has several. The
// line is cut first, but for the number it starts with, and then the name: whole, it is in its title and in what the row
// opens.
export function WithRepo({ projects, repo, children }: { projects: FrameData["projects"]; repo?: string; children: ReactElement }) {
  const name = repoApart(projects, repo);
  return (
    <span className={cn("grid min-w-0", name && "grid-cols-[fit-content(7rem)_auto_minmax(2rem,1fr)] @min-[600px]:grid-cols-[fit-content(15rem)_auto_minmax(2rem,1fr)]")}>
      {name && (
        <>
          <span className="truncate" data-repo="" title={repo}>
            {name}
          </span>
          <span className="whitespace-pre"> · </span>
        </>
      )}
      {children}
    </span>
  );
}
