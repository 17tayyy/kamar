import { Bell, Hand } from "lucide-react";
import { barColor, barsSay, shownBars } from "./autoView";
import type { AutoGuard, AutoRun } from "~/data/auto";
import type { FrameData } from "~/data/frame";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { shortRepo } from "~/work/format";
import { focus } from "./look";
import { ProjectMark } from "./ProjectMark";

export function Switch({ on, label, set }: { on: boolean; label: string; set: (on: boolean) => void }) {
  return (
    <button
      aria-checked={on}
      aria-label={label}
      className={cn(
        "relative h-4.5 w-7.5 shrink-0 cursor-pointer rounded-full transition-colors after:absolute after:-inset-2 motion-reduce:transition-none phone:h-5.75 phone:w-9.5 phone:after:-inset-3",
        on ? "bg-app-chart-green" : "bg-app-line2",
        focus,
      )}
      data-switch=""
      onClick={() => set(!on)}
      role="switch"
      type="button"
    >
      <span
        className={cn(
          "absolute start-0.5 top-0.5 size-3.5 rounded-full bg-white shadow-sm transition-transform motion-reduce:transition-none phone:size-4.75",
          on && "translate-x-3 phone:translate-x-3.75",
        )}
      />
    </button>
  );
}

export const Dot = ({ run }: { run: AutoRun }) => <i aria-hidden="true" className={cn("size-1.5 shrink-0 rounded-full", barColor[run.bar])} data-bar={run.bar} />;

// Bars are the last times, the latest at the right, and say how many went each way.
export function Bars({ runs }: { runs: AutoRun[] }) {
  if (!runs.length) return null;
  const says = barsSay(runs);
  return (
    <span aria-label={says.replaceAll("\n", ", ")} className="inline-flex justify-end gap-[2.5px]" data-bars="" role="img" title={says}>
      {runs
        .slice(0, shownBars)
        .reverse()
        .map((r) => (
          <i className={cn("h-3.5 w-1 rounded-[2px]", barColor[r.bar])} data-bar={r.bar} key={r.key} />
        ))}
    </span>
  );
}

// Projects are those one works on. One of a repository with no project has the repository in their place.
export function Projects({ names, repos, frame }: { names: string[]; repos: string[]; frame: FrameData }) {
  if (!names.length) return <span className="min-w-0 truncate text-app-mut text-app-sm">{repos.length ? repos.map(shortRepo).join(", ") : t("auto.all")}</span>;
  return (
    <span className="flex shrink-0 gap-0.75">
      {names.map((name) => (
        <span key={name} title={name}>
          <ProjectMark
            at={Math.max(
              0,
              frame.projects.findIndex((p) => p.name === name),
            )}
            name={name}
          />
          <span className="sr-only">{name}</span>
        </span>
      ))}
    </span>
  );
}

// StartChip says of one that does not start on its own what it does instead.
export function StartChip({ start }: { start: AutoGuard["start"] }) {
  if (start === "auto") return null;
  const Icon = start === "ask" ? Hand : Bell;
  return (
    <span
      className={cn(
        "inline-flex h-5 shrink-0 items-center gap-1 rounded-app-badge px-1.5 font-medium text-app-xs",
        start === "ask" ? "bg-app-amber-soft text-app-amber" : "bg-app-blue-soft text-app-blue",
      )}
      data-start={start}
    >
      <Icon aria-hidden="true" className="size-3" />
      {t(start === "ask" ? "auto.asks" : "auto.tells")}
    </span>
  );
}
