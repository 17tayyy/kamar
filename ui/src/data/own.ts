import type { After } from "./board";
import type { IssueKind } from "./whole";

// The ideas and the issues whole, as GET /ideas/{id} and GET /issues/one answer them. internal/api/ownissues.go says what
// each field is.
export interface Capture {
  id: string;
  name: string;
  type: string;
  size: number;
  // preview shows one that kamar does not have yet.
  preview?: string;
}

export const captureURL = (c: Capture) => c.preview ?? "/api/captures/" + encodeURIComponent(c.id);

export interface IdeaView {
  id: string;
  text: string;
  files: Capture[];
  project?: string;
  from: "app" | "session";
  session?: string;
  state: "open" | "issue" | "dropped";
  issue?: string;
  created: string;
}

export interface Point {
  point: string;
  proof: string;
}

export interface Decided {
  what: string;
  by: "person" | "agent";
}

// Definition is what an issue asks; kamar gives null for a list with nothing.
export interface Definition {
  why: string;
  what: string[] | null;
  done_when: Point[] | null;
  out: string[] | null;
  decided: Decided[] | null;
}

export interface OwnIssue {
  text: string;
  files: Capture[];
  definition: Definition;
  idea?: IdeaView;
  start_mode: "manual" | "auto";
  after: After[];
  // machine is where its task runs, "server" for kamar's server, or empty for where the settings say.
  machine: string;
  created: string;
  project_labels?: string[];
}

export interface IssueView {
  kind: IssueKind;
  ref: string;
  title: string;
  body?: string;
  state: string;
  url?: string;
  project?: string;
  creator?: string;
  assignee?: string;
  labels?: string[];
  priority?: number;
  updated?: string;
  repo?: string;
  task?: { id: string; state: string };
  comments?: { author?: string; body: string; at: string }[];
  // own is what kamar keeps of one of its own.
  own?: OwnIssue;
}

// taskOf is the task that carries an issue out, which its issue is by now; none when it was cancelled, or has yet to start.
export const taskOf = ({ own, state, task }: IssueView) => ((own ? state === "running" : task?.state !== "cancelled") && task ? task : undefined);

export const isDefined = (d: Definition) => !!d.why || [d.what, d.done_when, d.out, d.decided].some((list) => list?.length);

// firstLine is what an idea or an issue is called until somebody says, as kamar takes it from its text.
export function firstLine(text: string, most = 120): string {
  const line = text.trim().split("\n")[0].trim();
  return line.length > most ? line.slice(0, most - 1).trimEnd() + "…" : line;
}
