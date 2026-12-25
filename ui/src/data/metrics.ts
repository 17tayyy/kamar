import type { NoteUtility } from "./brain";
import type { Cost, CostPart, RoundReason, TaskState, Tokens } from "./work";

// What kamar measures of its work: the goals of each week, its agents and the use of the brain.

// Interventions are the times a person stepped in on tasks, by how; by_kamar the times kamar had one go on itself.
export interface Interventions {
  answered: number;
  after_end: number;
  after_stop: number;
  while_working: number;
  total: number;
  by_kamar?: number;
}

export interface MetricsTask {
  id: string;
  repo: string;
  task: string;
  created: string;
  week: string;
  state: TaskState;
  why?: string;
  // why_code is what why counts as among the whys of the summary, of a task that ended short.
  why_code?: string;
  ended: boolean;
  rounds: number;
  round_reasons: RoundReason[];
  first_pass: boolean;
  autonomous: boolean;
  pr?: string;
  interventions: Interventions;
  queued_seconds?: number;
  worked_seconds?: number;
  to_merge_seconds?: number;
  merged_alone?: boolean;
  cost: Cost;
  plan?: "ready" | "waited";
  // notes_received are the notes of the brain its agent was given, by path.
  notes_received?: string[];
}

// MetricsSummary is what the tasks created in a week measure, on one repository or, without repo, on all.
export interface MetricsSummary {
  repo?: string;
  week: string;
  tasks: number;
  ended: number;
  autonomous: number;
  autonomous_rate?: number;
  first_pass: number;
  first_pass_rate?: number;
  median_rounds?: number;
  round_reasons: Partial<Record<RoundReason, number>>;
  done: number;
  needs_human: number;
  failed: number;
  cancelled: number;
  waiting: number;
  not_done: number;
  whys: { state: TaskState; code: string; why: string; n: number }[];
  interventions: Interventions;
  intervened: number;
  merged: number;
  merged_alone: number;
  notes_kept: number;
  notes_stale: number;
  planned_ready?: number;
  planned_alone?: number;
  planned_waited?: number;
  median_to_merge_seconds?: number;
  median_queued_seconds?: number;
  median_worked_seconds?: number;
  cost_usd: number;
  tokens?: Tokens;
  cost_parts: Partial<Record<CostPart, number>>;
  median_cost_usd?: number;
  cost_done_usd: number;
  median_cost_done_usd?: number;
  cost_short_usd: number;
  median_cost_short_usd?: number;
  // The times kamar read the plan's usage while the queue waited for it, and what they cost, apart from any task.
  usage_reads?: number;
  usage_reads_usd?: number;
  costliest: { id: string; repo: string; task: string; state: TaskState; usd: number }[];
}

export type AgentName = "plan" | "task" | "trial" | "reviewer" | "learn" | "notes";

// AgentWeek is what one of the agents a task goes through did in the week: what it cost, which with the others' adds up
// to the week's cost_usd, what it counts, which depends on the agent, and its latest results.
export interface AgentWeek {
  agent: AgentName;
  usd: number;
  runs: number;
  tasks: number;
  counts: Record<string, number>;
  repos: string[];
  latest: { id: string; task: string; repo: string; at: string; verdict: string; round?: number; n?: number; text?: string }[];
}

export interface Metrics {
  now: string;
  cost_note: string;
  weeks: string[];
  summaries: MetricsSummary[];
  tasks?: MetricsTask[];
  agents?: AgentWeek[];
  brain?: ShelfUse[];
}

// NoteReadVia is how a note a session read had reached it: the hook of the user's messages, the hook on files, a
// search, the shelf's index, or none of these.
export type NoteReadVia = "prompt" | "file" | "search" | "index" | "other";

export interface NoteRef {
  path: string;
  name: string;
}

// ShelfUse is how the notes of a shelf of the brain served the tasks and the user's sessions.
export interface ShelfUse {
  shelf: string;
  notes: number;
  tasks: number;
  received_notes: number;
  received: (NoteRef & { tasks: number; block: number; files: number })[];
  unused_weeks: number;
  unused: NoteRef[];
  repeated: (NoteRef & { task: string; repo: string; round: number; severity: string; file?: string; problem: string; named?: boolean })[];
  reads: { total: number; via: Partial<Record<NoteReadVia, number>>; prompted: number };
  // serving are the notes whose utility is best, confusing those a task said lately confused it, and ignored those
  // given to ignored_after tasks or more that helped none of them.
  serving?: (NoteRef & NoteUtility)[];
  confusing?: (NoteRef & NoteUtility)[];
  ignored_after?: number;
  ignored?: (NoteRef & NoteUtility)[];
}
