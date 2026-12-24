import type { Column, Placed } from "./board";
import type { Stayed } from "./prs";
import type { Part, PullQuestions, PullView, TaskView } from "./work";

// Work is a piece of work as GET /work answers it whole: a task with its pull request, or someone else's pull request.
// internal/api/work.go says what each field is.
export interface Work {
  task?: TaskView;
  pull?: PullView;
  decisions?: PullQuestions;
  doing?: Part;
  lines?: { additions: number; deletions: number };
  // own says the pull request is of kamar or the user's, and auto who had it go in once its checks pass.
  own?: boolean;
  auto?: "user" | "kamar";
  // stayed and marked are those of its line in the page of the pull requests, and counts says that the bar has it while it
  // is open and does not only wait for its checks.
  stayed?: Stayed;
  marked?: boolean;
  counts?: boolean;
}

export const pullWork = (pull: string) => pull.replace("#", "/");

// workOf is the work a card opens, a task's id or a pull request as owner/name/number; none for what has no work yet.
export function workOf(p: Placed): string | undefined {
  if (p.card.task) return p.card.task;
  if (p.column === "waiting") return p.card.pull ? pullWork(p.card.pull.pull) : p.card.decisions && pullWork(p.card.decisions.pull);
  return p.column === "ended" && p.card.pull ? pullWork(p.card.pull) : undefined;
}

export const workPath = (id: string) => "/work/" + id;

// workAddress opens a work beside the board. The column says which others are next to it.
export const workAddress = (id: string, column?: Column, review?: boolean) => `/?work=${id}${column ? "&in=" + column : ""}${review ? "&review=1" : ""}`;

// pageOf is the page of before that has what an address of the new app opens.
export function pageOf(address: string): string | undefined {
  const id = /^\/(pulls|tasks)?\?/.test(address) && new URLSearchParams(address.slice(address.indexOf("?"))).get("work");
  if (!id) return undefined;
  if (id.startsWith("page:")) return "/pages/" + id.slice(5);
  if (/^(release|guard|brain):/.test(id)) return "/tasks";
  return id.includes("/") ? "/pulls/" + id : "/tasks/" + id;
}

export const logPath = (task: string) => `/tasks/${task}/log?events=1`;
export const codePath = ({ task, pull }: Work) => (task ? `/tasks/${task.id}/changes` : pull && `/pulls/${pullWork(pull.pull)}/changes`);
