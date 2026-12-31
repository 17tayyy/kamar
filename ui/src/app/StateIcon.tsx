import type { ReactNode } from "react";
import type { Kind } from "~/data/history";
import type { PullLine, TaskLine } from "~/data/work";
import { t, type Key } from "~/i18n";
import { cn } from "~/lib/utils";

type State = "idea" | "issue" | "queued" | "running" | "asks" | "key" | "review" | "other" | "done" | "merged" | "production" | "failed" | "cancelled" | "report";
type Place = "ideas" | "issues" | "running" | "waiting" | "done";

// Standing is where a piece of work stands: its state, which is its icon, and the column of the board it is in.
export interface Standing {
  state: State;
  place: Place;
  phase?: Phase;
}

const phases = ["setup", "work", "gates", "try", "review"] as const;
type Phase = (typeof phases)[number];

// taskStanding says how a task stands. went_in says that it went in with its pull request, however it ended.
export function taskStanding(task: Pick<TaskLine, "state" | "start" | "secret" | "phase" | "report_only" | "pr_state"> & { unopened?: boolean }, went_in?: boolean): Standing {
  if (went_in) return { state: "merged", place: "done" };
  switch (task.state) {
    case "backlog":
      return task.start === "ask" ? { state: "asks", place: "waiting" } : { state: "issue", place: "issues" };
    case "queued":
      return { state: "queued", place: "running" };
    case "running":
    case "stopping":
      return { state: "running", place: "running", phase: task.phase || "setup" };
    case "waiting":
      return { state: task.secret ? "key" : "asks", place: "waiting" };
    case "done":
      if (task.unopened) return { state: "failed", place: "done" };
      if (task.report_only) return { state: "report", place: "done" };
      if (task.pr_state === "merged") return { state: "merged", place: "done" };
      if (task.pr_state === "closed") return { state: "failed", place: "done" };
      return task.pr_state ? { state: "review", place: "waiting" } : { state: "done", place: "done" };
    case "not_done":
    case "needs_human":
    case "failed":
    case "cancelled":
      return { state: "failed", place: "done" };
  }
}

// pullStanding says how a pull request stands. The user's own, and one that undoes another, are theirs to review as those of
// kamar are.
export function pullStanding(pull: Pick<PullLine, "state" | "task" | "reverts"> & { own?: boolean }): Standing {
  if (pull.state === "merged") return { state: "merged", place: "done" };
  if (pull.state === "closed") return { state: "failed", place: "done" };
  return { state: pull.task || pull.own || pull.reverts ? "review" : "other", place: "waiting" };
}

// standingOfKind is how what ended stands, by how the history says it did.
const standings: Record<Kind, State> = {
  production: "production",
  to_release: "merged",
  merged: "merged",
  failed: "failed",
  report: "report",
  cancelled: "cancelled",
  done: "done",
};
export const standingOfKind = (kind: Kind): Standing => ({ state: standings[kind], place: "done" });

const ring = (dashes?: string) => <circle cx="7" cy="7" fill="none" r="6" stroke="currentColor" strokeDasharray={dashes} strokeWidth="1.6" />;
const disc = (sign: string) => (
  <>
    <circle cx="7" cy="7" fill="currentColor" r="7" />
    <path className="stroke-app-bg" d={sign} fill="none" strokeLinecap="round" strokeLinejoin="round" strokeWidth="1.7" />
  </>
);
const pie = (share: number) => (
  <>
    {ring()}
    <circle cx="7" cy="7" fill="none" r="2" stroke="currentColor" strokeDasharray={`${(12.57 * share).toFixed(2)} 13`} strokeWidth="4" transform="rotate(-90 7 7)" />
  </>
);
const tick = <path d="M4.5 7.1 6.3 8.9 9.6 5.4" fill="none" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round" strokeWidth="1.6" />;

const drawn: Record<Exclude<State, "running">, [string, ReactNode]> = {
  idea: ["text-app-mut", ring("2.1 1.67")],
  issue: ["text-app-mut", ring()],
  queued: ["text-app-on", ring("1.2 1.9")],
  asks: ["text-app-blue", disc("M5.1 5.5a1.95 1.95 0 1 1 2.7 1.8c-.6.25-.8.55-.8 1.1M7 10.3v.05")],
  key: ["text-app-blue", disc("M4 7.9a1.6 1.6 0 1 0 2.6-1.6L10.2 6.3v1.8")],
  review: ["text-app-green", pie(0.98)],
  other: [
    "text-app-green",
    <>
      {ring()}
      <circle cx="7" cy="7" fill="currentColor" r="2.6" />
    </>,
  ],
  done: [
    "text-app-green",
    <>
      {ring()}
      {tick}
    </>,
  ],
  merged: [
    "text-app-done",
    <>
      {ring()}
      {tick}
    </>,
  ],
  production: ["text-app-done", disc("M4.2 7.2 6.2 9.2 9.9 5.2")],
  failed: ["text-app-red", disc("M4.9 4.9l4.2 4.2M9.1 4.9 4.9 9.1")],
  cancelled: ["text-app-mut", disc("M4.4 7h5.2")],
  report: ["text-app-mut", disc("M4.6 5h4.8M4.6 7.1h4.8M4.6 9.2h2.6")],
};

// StateIcon draws where a piece of work stands, as DESIGN.md has it: a ring for what is to come or halfway, which fills
// with the phases gone, and a disc for what is settled or asks for something.
export function StateIcon({ standing: { state, phase = "setup" } }: { standing: Standing }) {
  const [color, drawing] = state === "running" ? ["text-app-on", pie((phases.indexOf(phase) + 0.6) / phases.length)] : drawn[state];
  const says: Key = state === "running" ? `frame.phase.${phase}` : `frame.state.${state}`;
  return (
    <svg aria-label={t(says)} className={cn("size-3.5 shrink-0", color)} data-state={state} role="img" viewBox="0 0 14 14">
      {drawing}
    </svg>
  );
}
