import { settingsOver } from "./settingsAt";
import type { BoardIssue, Column, Placed } from "./board";
import type { Stayed } from "./prs";
import type { ApiKind } from "./brainPage";
import type { LearnedNote, Part, PullQuestions, PullView, TaskView } from "./work";

// Work is a piece of work as GET /work answers it whole: a task with its pull request, or someone else's pull request.
// internal/api/work.go says what each field is.
export interface Work {
  task?: TaskView;
  pull?: PullView;
  decisions?: PullQuestions;
  notes?: WorkNotes;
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

// WorkNotes are the notes of the brain in a task: those its agent was given, the ones that helped it first, and those it
// wrote. so_far says that it goes on, and may be given more. internal/api/worknotes.go says what each field is.
export interface WorkNotes {
  knew?: WorkNote[];
  so_far?: boolean;
  learned?: WroteNote[];
}

export interface WorkNote {
  // path is not there for one that is no longer in the brain.
  path?: string;
  title: string;
  kind?: ApiKind;
  said?: "helped" | "confused";
  why?: string;
}

export interface WroteNote extends Omit<WorkNote, "said"> {
  outcome: LearnedNote["outcome"];
  reason?: string;
  changed?: boolean;
  for_user?: boolean;
}

// The board opens beside it what is no work yet by an id of its own: idea:<id>, issue:<source>:<reference>, or wait:<key>
// for a proposal, and for a setup, which is decided in the settings of its project.
export type Item = { is: "idea"; id: string } | { is: "issue"; kind: IssueKind; ref: string } | { is: "wait"; key: string };
export type IssueKind = NonNullable<BoardIssue["kind"]>;

export const ideaWork = (id: string) => "idea:" + id;
export const issueWork = (kind: IssueKind, ref: string) => `issue:${kind}:${ref}`;

export function itemOf(work: string): Item | undefined {
  const [, is, rest = ""] = /^(idea|issue|wait):(.+)$/s.exec(work) || [];
  if (is === "idea") return { is, id: rest };
  if (is === "wait") return { is, key: rest };
  const [, kind, ref] = /^(kamar|github|linear):(.+)$/.exec(rest) || [];
  return is === "issue" && kind ? { is, kind: kind as IssueKind, ref } : undefined;
}

export const pullWork = (pull: string) => pull.replace("#", "/");

// workOf is what a card opens: a task's id, a pull request as owner/name/number, or the id of an Item; none for an idea or
// an issue kamar has not taken yet.
export function workOf(p: Placed): string | undefined {
  if (p.card.task) return p.card.task;
  if (p.column === "ideas") return p.card.id ? ideaWork(p.card.id) : undefined;
  if (p.column === "issues") return p.card.kind && p.card.issue ? issueWork(p.card.kind, p.card.issue) : undefined;
  if (p.column === "waiting") return p.card.pull ? pullWork(p.card.pull.pull) : p.card.decisions ? pullWork(p.card.decisions.pull) : "wait:" + p.card.key;
  return p.column === "ended" && p.card.pull ? pullWork(p.card.pull) : undefined;
}

// setupOf is the repository of the key of a setup, setup:<repository>:<when>.
export const setupOf = (key: string) => /^setup:(.+?):\d{4}-\d\d-\d\dT/.exec(key)?.[1];

// setupAddress opens the settings of the project a setup is of, over the board; nothing for the id of anything else.
export function setupAddress(work: string): string | undefined {
  const source = work.startsWith("wait:") ? setupOf(work.slice("wait:".length)) : undefined;
  return source && settingsOver("/", "projects", "", { repo: source });
}

// workPath is the one request that has all of a work; none for what the board already says whole.
export function workPath(id: string): string | null {
  const item = itemOf(id);
  if (!item) return "/work/" + id;
  if (item.is === "wait") return item.key.startsWith("proposal:") ? "/proposals/" + item.key.slice("proposal:".length) : null;
  return item.is === "idea" ? "/ideas/" + item.id : `/issues/one?ref=${encodeURIComponent(item.ref)}&kind=${item.kind}`;
}

const inAddress = (id: string) => id.replace(/[^\w./:-]/g, encodeURIComponent);

// workAddress opens a work beside the board. The column says which others are next to it.
export const workAddress = (id: string, column?: Column, review?: boolean) => `/?work=${inAddress(id)}${column ? "&in=" + column : ""}${review ? "&review=1" : ""}`;

// pageOf is the page of before that has what an address of the new app opens.
export function pageOf(address: string): string | undefined {
  const id = /^\/(pulls|tasks|schedules|brain|settings\/performance)?\?/.test(address) && new URLSearchParams(address.slice(address.indexOf("?"))).get("work");
  if (!id) return undefined;
  if (id.startsWith("note:")) return "/brain?work=" + inAddress(id);
  if (id.startsWith("page:")) return "/pages/" + id.slice(5);
  if (/^(schedule|watch):/.test(id)) return id.replace(/^(\w+):/, (_, is) => (is === "schedule" ? "/schedules" : "/guards") + "?open=");
  if (/^(release|guard|brain):/.test(id)) return "/tasks";
  const item = itemOf(id);
  if (item) return item.is === "wait" ? "/inbox?open=" + inAddress(item.key) : "/tasks";
  return id.includes("/") ? "/pulls/" + id : "/tasks/" + id;
}

export const logPath = (task: string) => `/tasks/${task}/log?events=1`;
export const codePath = ({ task, pull }: Work) => (task ? `/tasks/${task.id}/changes` : pull && `/pulls/${pullWork(pull.pull)}/changes`);
