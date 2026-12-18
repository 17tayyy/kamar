import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { oneInFlight } from "./flight";
import { locale } from "./i18n";

export type TaskState = "backlog" | "queued" | "running" | "stopping" | "waiting" | "done" | "not_done" | "needs_human" | "failed" | "cancelled";

// Stopped is who stopped a task: the user from a paired device, a Claude Code session, kamar's command line on a
// computer, or kamar on its own, by its part; when, on what computer, and why, in a person's words or in kamar's.
export interface Stopped {
  by: "user" | "session" | "cli" | "kamar";
  name?: string;
  machine?: string;
  at: string;
  reason?: string;
  // proposal is Strange's proposal the user approved to stop it.
  proposal?: string;
}

export interface TaskLine {
  id: string;
  state: TaskState;
  repo: string;
  issue?: string;
  task: string;
  pr?: string;
  pr_state?: "open" | "draft" | "merged" | "closed";
  // wants_pr says kamar opens a pull request for it once it is done.
  wants_pr?: boolean;
  // report_only says it ends with its agent's report instead of a change; proposed_issues, once it ended, is how many
  // issues of Linear the report proposes, and left_files how many files its agent changed all the same, unpublished.
  report_only?: boolean;
  proposed_issues?: number;
  left_files?: number;
  created: string;
  started?: string;
  ended?: string;
  why?: string;
  // stopped is who stopped it or left it short, when and why; a task stopped before kamar kept it has none.
  stopped?: Stopped;
  // machine is the user's computer it runs on, none for kamar's server, and "any" while any of them may take it; placed
  // says somebody, or the settings, chose it. next_machine is where its next round runs once the user moved it there,
  // and moving says it is being stopped for that.
  machine?: string;
  placed?: boolean;
  next_machine?: string;
  // worked_on is the computer that has what it did so far, "server" for kamar's server; none while it did nothing.
  worked_on?: string;
  moving?: boolean;
  // publishing says its pull request waits for the computer that ran it, which opens it once it is on.
  publishing?: boolean;
  // question is what the agent of a waiting task asks the user.
  question?: string;
  // secret is the name of a secret it asks for, which the user stores in kamar for it to go on.
  secret?: string;
  // decision is what a task waiting for the user or needing a person waits on as a choice, when it has one.
  decision?: Decision;
  // gates_passed and review say how the gates and the reviewer judged its last round, once it ended.
  gates_passed?: boolean;
  review?: { approved: boolean; summary?: string };
  // round is the round it runs or last ran, and phase, while it runs, what that round does now.
  round?: number;
  phase?: "setup" | "work" | "gates" | "try" | "review";
  // plan_until, while it runs, says one of its runs hit the plan's usage limit and it waits for the plan until then.
  plan_until?: string;
  // start is how it starts from the backlog, after the tasks it goes after, position its place in the backlog, and
  // demoted why an automatic task went back to manual.
  start?: StartMode;
  after?: string[];
  position?: number;
  demoted?: { after: string; state: TaskState | ""; at: string };
  // scheduled is the scheduled task that made it, when one did.
  scheduled?: { id: string; name?: string };
  // guard is the guard that made it, when one did.
  guard?: { id: string; name?: string };
}

// StartMode is how a task of the backlog starts; ask is one a scheduled task made that waits for the user's OK.
export type StartMode = "manual" | "auto" | "ask";

// When is how often a scheduled task comes due, in the time zone of the settings.
export interface When {
  kind: "week" | "month" | "every";
  days?: string[];
  day?: number;
  at?: string;
  every?: string;
}

// ScheduleRun is one time a scheduled task ran: the task it made and where it stands, or why it made none.
export interface ScheduleRun {
  at: string;
  by: "time" | "hand";
  task?: string;
  state?: TaskState | "removed";
  pr?: string;
  pr_state?: "open" | "draft" | "merged" | "closed";
  skipped?: string;
}

// Schedule is work kamar makes a task of on its own each time it comes due; machine "" is the one of the settings.
export interface Schedule {
  id: string;
  name: string;
  repo: string;
  task: string;
  when: When;
  when_text: string;
  zone: string;
  start: "auto" | "ask";
  machine: string;
  // report says each task it makes ends with its agent's report, without gates nor a pull request.
  report: boolean;
  on: boolean;
  next?: string;
  last?: ScheduleRun;
  runs?: ScheduleRun[];
  created: string;
}

// GuardKind is what sets a guard off: the CI of main going red, a new error in an error tracker, or someone else's pull
// request sitting idle.
export type GuardKind = "ci" | "errors" | "stale_pulls";

// GuardRun is one time a guard went off: about what, in which repository, and what it did.
export interface GuardRun {
  seq: number;
  at: string;
  repo?: string;
  outcome: "task" | "flaky" | "billing" | "told" | "capped" | "waiting" | "added";
  subject?: string;
  detail?: string;
  who?: string;
  url?: string;
  task?: string;
  state?: TaskState | "removed";
  pr?: string;
  pr_state?: "open" | "draft" | "merged" | "closed";
  // incident, for an errors guard, is the key of the first run of its incident: the runs that share it are the errors one
  // investigation looks into. cause is what set it off, and tasked_at when the task of a run that waited for the cap was made.
  incident?: string;
  cause?: "new" | "regression" | "burst";
  tasked_at?: string;
}

// Guard is what kamar does on its own when something happens; no repos is every repository of kamar's.
export interface Guard {
  id: string;
  name: string;
  kind: GuardKind;
  repos: string[];
  start: "auto" | "ask" | "notify";
  cap?: number;
  machine: string;
  on: boolean;
  source?: string;
  days?: number;
  plan_percent?: number;
  problem?: string;
  // stopped is the alert that stops it after it failed again and again, until the user sees to it.
  stopped?: Alert;
  last?: GuardRun;
  runs?: GuardRun[];
  // waiting are the errors an errors guard keeps for when its cap allows, in the order it investigates them.
  waiting?: GuardRun[];
  created: string;
}

// AlertFix is what the user can do about something kamar stopped trying: add the error tracker, the secret with its
// token, a token the tracker takes, a new GitHub token, a search the tracker takes, change the guard, look at the
// error and try again, or connect again the computer a check waits for.
export type AlertFix = "tracker" | "secret" | "token" | "github" | "search" | "guard" | "retry" | "computer";

// Alert is something of kamar's that runs on its own, such as a guard, that failed again and again, and that kamar
// stopped trying until the user sees to it: what to do, the last error, and how many times in a row since when. A
// merge_check is the check of a pull request on its moved base, named owner/repo#n, and a no_computer one that waits for
// machine, a computer kamar does not know.
export interface Alert {
  key: string;
  kind: "guard" | "merge_check" | "no_computer";
  ref?: string;
  name?: string;
  repo?: string;
  machine?: string;
  fix: AlertFix;
  why: string;
  times: number;
  since: string;
  at: string;
}

// retryAlert has kamar try again what it stopped.
export function retryAlert(key: string): Promise<unknown> {
  return api("/alerts/retry", { key });
}

// GuardNotice is a time a guard went off in the last week, as the Inbox tells it.
export interface GuardNotice extends GuardRun {
  guard: string;
  name: string;
  kind: GuardKind;
  days?: number;
}

// ErrorTracker is where the guards of new errors read them; token is the name of a secret of the repository.
export interface ErrorTracker {
  name: string;
  kind?: string;
  url: string;
  token: string;
  project?: string;
  environment?: string;
  query?: string;
  every?: string;
}

// Autostart is whether the factory works alone, which tasks it starts on its own, and where while their computer is off.
export interface Autostart {
  on: boolean;
  manual: boolean;
  linear: boolean;
  fallback: string;
}

// Outlook is where a task of the backlog stands to start: on which computer, "" for the server, and whether it
// starts now or what it waits for.
export interface Outlook {
  task: string;
  auto: boolean;
  now: boolean;
  machine: string;
  waits?: "manual" | "after" | "after_failed" | "off" | "paused" | "plan" | "machine_off" | "machine_updating" | "machine_repo" | "slot" | "ok";
  after?: string[];
  until?: string;
}

// AutostartLook is where the backlog stands to start: each task's outlook, in the backlog's order, and the slots of
// each computer, "" for the server.
export interface AutostartLook {
  settings: Autostart;
  tasks: Outlook[];
  slots: { machine: string; slots: number; taken: number; online: boolean; updating?: boolean }[];
  held_until?: string;
  held_why?: string;
}

// Decision is a short question with 2 to 4 options numbered from 1, of which recommended is the one its asker would
// ClosingDoes are what an option of the decision that closes an error's investigation does, which kamar does itself.
export type ClosingDoes = "fix" | "comment" | "resolve" | "resolve_next" | "silence" | "nothing";

// pick. does says what kamar does with an option of its own stops; only one that does nothing or go_on takes a note.
export interface Decision {
  question: string;
  context?: string;
  options: { option: number; label: string; effect?: string; does?: "go_on" | "publish" | "look" | "cancel" | ClosingDoes }[];
  recommended: number;
  // no_agent says the task's agent cannot go on, so only the options that do not reach it can be picked.
  no_agent?: boolean;
}

// Machine is one of the user's computers that runs tasks for kamar.
export interface Machine {
  name: string;
  slots: number;
  online: boolean;
  // updating says it takes no new tasks until it updates kamar; worker that it runs a kamar worker, unlike a computer
  // connected only for Claude Code's sessions.
  updating?: boolean;
  worker?: boolean;
  seen?: string;
  running: number;
  waiting: number;
  this?: boolean;
  // last is the task it ended last.
  last?: { id: string; task: string; state: TaskState; ended: string };
  // memory is how it holds its tasks to a memory limit, as it last said; an older kamar does not say.
  memory?: MemoryState;
  // settings are how many tasks it runs at once and the most memory they take, as Settings say over its worker.yaml.
  settings?: { slots: number; memory: string };
  // chats is the Claude account its conversations run with; an older kamar does not say.
  chats?: ChatAccount;
}

// ChatAccount is the Claude account the conversations and Remote Control of a computer, or of kamar's server, run with:
// named is the folder Settings name, and folder the one in use, none while it is that of the tasks. takes says kamar
// there can be told to use or sign in to another.
export interface ChatAccount {
  named?: string;
  folder?: string;
  signed_in: boolean;
  email?: string;
  plan?: string;
  problem?: string;
  takes: boolean;
  login?: { stage: "opening" | "code" | "checking" | "failed"; url?: string; error?: string };
}

// Place is kamar's server, "server", or one of the user's computers, in the order they take the tasks of any computer:
// repos are the sources of the repositories whose tasks it takes and names what the apps call them, null for every one,
// and any says it takes those of any computer too.
export interface Place {
  name: string;
  repos: string[] | null;
  names: string[] | null;
  any: boolean;
  // stays says its kamar is too old to go on with a task another computer worked on.
  stays?: boolean;
}

// MemoryState is how a computer, or kamar's server, holds the processes of its tasks to a memory limit: limit is the
// one asked, such as 10G, none when empty, and problem, when set, why they run with no limit, all or some.
export interface MemoryState {
  limit?: string;
  problem?: { kind: "os" | "manager" | "systemd" | "size"; detail?: string; user?: string };
}

export interface Finding {
  file: string;
  line?: number;
  severity: string;
  problem: string;
  fix?: string;
}

export interface EvidenceFile {
  name: string;
  kind: "image" | "video" | "log";
  size: number;
  url: string;
}

export interface Proof {
  point: string;
  files?: string[];
  not_done?: string;
}

export interface WorkPoint {
  point: string;
  where?: string[];
  not_done?: string;
}

export interface Round {
  number: number;
  // machine is the computer that ran it, "server" for kamar's server; none in the rounds of before kamar kept it.
  machine?: string;
  agent_said?: string;
  agent_stopped?: string;
  turns: number;
  committed_by_kamar?: boolean;
  user_said?: string;
  agent_asked?: string;
  verified?: string;
  tried?: boolean;
  evidence?: EvidenceFile[];
  evidence_dropped?: string[];
  evidence_flattened?: string[];
  cut?: boolean;
  proofs?: Proof[];
  unproven?: string[];
  // work is the agent's work map over what the task says to do, removes what it says its change removes, each with why,
  // removes_nothing that it says it removes nothing, and undone what kamar found they lack.
  work?: WorkPoint[];
  removes?: string[];
  removes_nothing?: boolean;
  undone?: string[];
  // skipped, with paths, says the gate did not run because the change touched none of its paths.
  gates?: { name: string; passed: boolean; timed_out?: boolean; output?: string; flaky?: boolean; skipped?: string; paths?: string[] }[];
  review?: { approved: boolean; summary: string; findings?: Finding[]; problem?: string; at?: string };
  // started, worked, tried_at and ended are when the round started, its agent finished, its trial did and it ended.
  started?: string;
  worked?: string;
  tried_at?: string;
  ended?: string;
}

export interface TaskView extends TaskLine {
  source: string;
  base?: string;
  asked: string;
  gates?: string[];
  wants_pr: boolean;
  rounds?: Round[];
  commits?: string[];
  changes?: string;
  worktree?: string;
  branch?: string;
  resume?: string;
  resume_on?: string;
  can_go_on?: boolean;
  setup?: { name: string; passed: boolean; timed_out?: boolean; output?: string };
  cost?: Cost;
  cost_note?: string;
  notes?: LearnedNote[];
  // report_only says the task ends with its agent's report instead of a change: report is that report, issues the
  // issues of Linear it proposes, and unpublished the files its agent changed all the same, which kamar does not publish.
  report_only?: boolean;
  report?: string;
  issues?: IssueDraft[];
  unpublished?: string[];
  // closed is what kamar did with the error the report investigated once the user picked an option of its decision, and
  // closed_failed what of it failed.
  closed?: string;
  closed_failed?: string;
  // unpushed says the task needs a person because kamar could not push its branch: publishing it pushes it again.
  unpushed?: boolean;
}

export interface IssueDraft {
  title: string;
  body?: string;
  team?: string;
  labels?: string[];
}

// LearnedNote is a note a task learned for the brain and what came of it: kept by kamar on its own once the reviewer
// of the notes approved it, dropped by that reviewer for a reason, waiting for the user, or, before kamar settled it,
// approved or proposed.
export interface LearnedNote {
  task?: string;
  name: string;
  description?: string;
  shelf?: string;
  outcome: "kept" | "dropped" | "waiting" | "accepted" | "rejected" | "approved" | "proposed";
  reason?: string;
  why?: string;
  path?: string;
  proposal?: string;
  stale?: boolean;
}

// Tokens are the tokens runs used: read anew, written, and written to and read from the prompt cache.
export interface Tokens {
  input: number;
  output: number;
  cache_write: number;
  cache_read: number;
}

export type CostPart = RoundReason | "plan" | "trial" | "reviewer" | "learn" | "notes";

// Cost is what the runs of a task cost, as Claude Code estimates it at API prices, and how long they took, in all and
// by part; tokens are missing for the tasks of before kamar kept them.
export interface Cost {
  usd: number;
  tokens?: Tokens;
  seconds?: number;
  parts: { part: CostPart; runs: number; usd: number; tokens?: Tokens; seconds?: number }[];
}

export interface Item {
  kind: "task" | "stop" | "publish" | "note" | "issue";
  shelf?: string;
  path?: string;
  note?: string;
  repo?: string;
  task?: string;
  base?: string;
  pr?: boolean;
  target?: string;
  kept?: boolean;
  outcome?: string;
  task_id?: string;
  // assumed is what Strange filled in for a task that neither its issue nor the user said.
  assumed?: string;
  // archive, on a note, moves it into its shelf's archive instead of writing it.
  archive?: boolean;
  // title, body, team and labels are an issue of Linear's, which kamar creates at url once approved.
  title?: string;
  body?: string;
  team?: string;
  labels?: string[];
  url?: string;
}

export interface Proposal {
  id: string;
  conversation?: string;
  why: string;
  state?: "pending" | "approved" | "rejected";
  items: Item[];
  created: string;
  decided?: string;
}

export interface BriefLine {
  summary: string;
  why: string;
  high_risks?: string[];
  new_risks?: number;
  beyond?: string;
  mixed?: string;
}

export interface PullLine {
  pull: string;
  title: string;
  author: string;
  state: "open" | "draft" | "merged" | "closed";
  created: string;
  merged?: string;
  url: string;
  head_sha: string;
  task?: string;
  files: number;
  additions: number;
  deletions: number;
  overlaps_with?: number[];
  brief_status: "fresh" | "stale" | "none" | "failed" | "ask";
  brief_asked?: boolean;
  brief?: BriefLine;
  // automerge, on an open pull request of one of kamar's tasks, says whether kamar merges it by itself.
  automerge?: AutoMerge;
  // merged_alone, on a merged one, says kamar merged it by itself, with nobody asking.
  merged_alone?: boolean;
  // reverted_by, on one kamar merged by itself, is the number of the pull request that undoes it; reverts, on that
  // one, the number of the one it undoes.
  reverted_by?: number;
  reverts?: number;
}

export interface Risk {
  level: string;
  area?: string;
  what: string;
  new?: boolean;
}

export interface PullView extends Omit<PullLine, "brief"> {
  body: string;
  head: string;
  base: string;
  files_touched: { path: string; status: string; additions: number; deletions: number }[];
  brief?: {
    summary: string;
    why: string;
    changes?: { area: string; what: string; files?: string[] }[];
    decisions?: BriefDecision[];
    risks?: Risk[];
    check?: string[];
    beyond?: string;
    mixed?: string;
    compared_with?: string;
    since?: string;
    resolved?: (Risk & { how?: string })[];
    read_commit: string;
    error?: string;
  };
  released_in?: string;
  released_at?: string;
}

// BriefDecision is a choice a pull request made that nobody asked for: what, the alternative it did not take, and
// whether it is about the product, the design or only technical. A brief from before has only what.
export interface BriefDecision {
  what: string;
  instead?: string;
  kind?: "product" | "design" | "technical" | "";
  files?: string[];
  against?: string;
  follows?: string;
}

export interface PullAnswer {
  repo: string;
  number: number;
  id: string;
  what: string;
  choice: "keep" | "change" | "talk";
  note?: string;
  proposal?: string;
  task?: string;
  draft?: string;
  posted?: string;
  dropped?: boolean;
  // by_kamar says kamar answered it alone with the recommended option.
  by_kamar?: boolean;
  at: string;
}

// PullQuestion is a decision of a pull request put to the user: leave it (1), change it (2) or talk it over (3), the
// recommended one by the decisions of their brain, which cites names when one bears on it.
export interface PullQuestion {
  id: string;
  decision: BriefDecision;
  ask: { question: string; context?: string; options: { label: string; effect?: string; do: "keep" | "change" | "talk" }[]; recommended: number };
  cites?: { path: string; name: string; description: string; applies_to?: string[] };
  against?: boolean;
  answer?: PullAnswer;
  // stuck is why the task cannot change it, when no waiting fixes it: changing it takes a new task.
  stuck?: "closed" | "lost" | "no_worktree" | "no_session";
}

export interface PullQuestions {
  pull: string;
  repo: string;
  number: number;
  title: string;
  author: string;
  task?: string;
  public: boolean;
  updated: string;
  questions: PullQuestion[];
}

// drafted says whether an answer has a review comment that waits for the user's OK to go to GitHub.
export const drafted = (a?: PullAnswer) => !!a?.draft && !a.posted && !a.dropped;

export interface AutoMerge {
  mode: "off" | "safe";
  ready: boolean;
  missing: { code: string; detail?: string }[];
  marked?: boolean;
  declined?: boolean;
}

export interface Release {
  repo: string;
  name: string;
  at: string;
  sha: string;
  pulls: { number: number; title: string; author: string; task?: string; summary?: string; why?: string }[];
  next_release_held_by?: ReleaseHolder;
}

export interface Actor {
  session?: string;
  machine?: string;
  user?: boolean;
}

export interface ReleaseHolder {
  who: string;
  by: Actor;
  since: string;
  after?: string;
  you?: boolean;
}

export interface ReleaseCheck {
  item: string;
  by: Actor;
  at: string;
}

// BranchCI is how GitHub Actions went on the latest pushes to a repository's main branch, as kamar last read them.
export interface BranchCI {
  branch: string;
  state: "passing" | "failing" | "running";
  workflow?: string;
  url?: string;
  since: string;
  read: string;
  // green is the newest commit of the branch whose runs all passed, and green_at when its last run ended.
  green?: string;
  green_at?: string;
}

// Running is what runs in production of a repository that ships on each merge: what kamar's update of itself
// installed, or the newest commit of the main branch whose CI passed; workers are computers on another version.
export interface Running {
  commit?: string;
  since?: string;
  from: "update" | "ci";
  installed?: boolean;
  workers?: { machine: string; version: string }[];
}

export interface NextRelease {
  repo: string;
  after?: string;
  after_at?: string;
  branch?: string;
  deploys: "tag" | "merge";
  ci?: BranchCI;
  holder?: ReleaseHolder;
  pulls: {
    number: number;
    title: string;
    author: string;
    url?: string;
    task?: string;
    issue?: string;
    merged: string;
    summary?: string;
    why?: string;
    risks?: Risk[];
    areas?: string[];
    check?: string[];
    sections?: { item: string; heading: string; text: string; done?: ReleaseCheck }[];
    files?: { item: string; path: string; status?: string; done?: ReleaseCheck }[];
  }[];
  notes: { item: string; path: string; name: string; description: string; done?: ReleaseCheck }[];
  sections?: string[];
  files?: string[];
  checklist: { item: string; what: string; done?: ReleaseCheck }[];
  left_to_do: number;
  // on_merge says each merge reaches production on its own: there is no next release, and running says what runs.
  on_merge?: boolean;
  running?: Running;
  says?: string;
}

export interface Plan {
  five_hour_used_percent: number;
  five_hour_resets?: string;
  week_used_percent: number;
  week_resets?: string;
  as_of: string;
  // A window whose reset passed after as_of started over: its percent is 0 and its reset unknown until the next reading.
  five_hour_started_over?: boolean;
  week_started_over?: boolean;
  // as_of is over an hour old.
  stale?: boolean;
  // The percent of each window at which kamar starts no new task, when it stops at one.
  five_hour_pause_percent?: number;
  week_pause_percent?: number;
  // Until when, and why, the plan holds the queue, by the usage of as_of, and when kamar reads the usage again.
  held_until?: string;
  held_why?: string;
  next_read?: string;
  // account is whose plan it is, when the conversations have an account of their own; no_data says kamar could not read
  // how much of it is used.
  account?: string;
  no_data?: boolean;
}

export interface Status {
  now: string;
  running: TaskLine[];
  // chat_plans are the plans of the accounts the conversations run with, where they are not that of the tasks.
  chat_plans?: Plan[];
  queued: TaskLine[];
  waiting_for_user: TaskLine[];
  backlog: number;
  // demoted are the automatic tasks of the backlog that went back to manual in the last week.
  demoted?: TaskLine[];
  // asking_ok are the tasks scheduled tasks and guards made that wait for the user's OK to start.
  asking_ok?: TaskLine[];
  // guard_notices are the times the guards went off in the last week, newest first.
  guard_notices?: GuardNotice[];
  // alerts are what kamar stopped trying on its own after it failed again and again, until the user sees to it.
  alerts?: Alert[];
  // librarian_runs are the times the librarian kept the brain in the last week, newest first.
  librarian_runs?: LibrarianRun[];
  ended_last_day: TaskLine[];
  proposals_waiting?: Proposal[];
  pending_merge: { open: number; without_fresh_brief: number; overlapping: number; newest: PullLine[] };
  latest_releases: { repo: string; name: string; at: string; pulls: number[] }[];
  releases_held?: { repo: string; holder: ReleaseHolder }[];
  plan?: Plan;
  repos: { repo: string; source: string; project?: string; last_read_from_github?: string; ci?: BranchCI; on_merge?: boolean }[];
  queue_paused_since?: string;
  queue_paused_why?: string;
  // update is a new version of kamar that waits for what runs on kamar's server to end, by kind, and since when that
  // holds what would start there.
  update?: { version: string; since?: string; here?: Record<string, number>; waits_for: string; holding_since?: string; max_hold?: string };
}

export interface RepoSetting {
  source: string;
  project: string;
  shown: string;
  name: string;
  github?: string;
  local: boolean;
  missing?: boolean;
  branch?: string;
  suggest?: string[];
  base: string;
  gates: string[];
  setup?: string;
  // ready, when false, has no computer keep a worktree of the repository ready; deps, when set, are the files whose
  // change has a ready worktree run the setup again.
  ready?: boolean;
  deps?: string[] | null;
  verify?: string;
  // fixes, when false, keeps "Fixes <issue>" out of the pull requests of the repository's tasks.
  fixes?: boolean;
  // public marks the repository public for what kamar writes on GitHub in it, whatever GitHub says.
  public?: boolean;
  suggestion?: import("./components/SetupSuggestion").Suggestion;
  linear: { team: string; project: string; started: string; review: string };
  // release.notify, when false, keeps kamar from telling about the repository's next release on its own.
  release: { tags: string; branch: string; sections?: string[] | null; files?: string[] | null; on_merge?: boolean | null; notify?: boolean | null };
  // ships_on_merge says each merge reaches production on its own, as release.on_merge says or by default.
  ships_on_merge: boolean;
  briefs: "" | "auto" | "ask";
  visibility?: "public" | "private";
  // automerge is "safe" when kamar merges on its own the pull requests of its tasks that meet every safe condition.
  automerge: "" | "off" | "safe";
  automerge_protected?: string[] | null;
  automerge_lines: number;
  // last is how each of its checks went, by name, the last time a task of the repository ran it.
  last?: Record<string, { ok: boolean; flaky?: boolean; at: string; task: string }>;
  // mcp_servers are the MCP servers the agents of its tasks may use.
  mcp_servers?: import("./mcp").McpServer[] | null;
}

export interface KeyState {
  state: "missing" | "saved" | "open" | "broken";
  who?: string;
  problem?: string;
}

export interface ProjectSetting {
  name: string;
  author: string;
  repos: string[];
}

// AgentRun is the Claude model and effort one of kamar's agents runs with.
export interface AgentRun {
  model: string;
  effort: string;
}

export interface Settings {
  file: string;
  problem?: string;
  projects: ProjectSetting[];
  repos: RepoSetting[];
  // linear.plan says whether a planner makes the task of each issue before its first round.
  linear: { label: string; every: string; plan: boolean };
  notify: NotifySettings;
  // strange.zone is the user's time zone, such as Europe/Madrid, the server's when empty, and language the one kamar
  // writes in; model and effort are what kamar.yaml said of the brain's agents before agents chose them.
  strange: { zone: string; language: string; model: string; effort: string };
  // agents are the model and effort each of kamar's agents runs with, by its key, defaults filled in.
  agents: Record<string, AgentRun>;
  keys: Record<string, KeyState>;
  machine: string;
  learn: boolean;
  // learn_notes is the most notes a task proposes from what it learned.
  learn_notes: number;
  review_notes: boolean;
  ci_fix: boolean;
  // rounds is the most rounds of a task before it needs a person.
  rounds: number;
  // brief_wait is how many minutes a pull request of someone else's goes without a push before kamar briefs it.
  brief_wait: number;
  // briefs_per_day is how many briefs of each pull request of someone else's kamar writes on its own a day.
  briefs_per_day: number;
  // live_changes is how the Changes of a running task follow it: every so many seconds, with so many MB of diffs.
  live_changes: LiveChanges;
  // prompt_notes is how many notes of the brain each message of the user brings to a Claude Code session, and from what score.
  prompt_notes: PromptNotes;
  // note_use is how Trust measures whether the notes of the brain serve.
  note_use: NoteUseSettings;
  autostart: Autostart;
  error_trackers: ErrorTracker[];
  tracker_kinds: string[];
  inbox_review: ReviewSettings;
  // pull_decisions is what kamar does with the decisions of pull requests, of modes: asks, answers them alone with the
  // recommended option or nothing; and of which kinds, of all.
  pull_decisions: { on: boolean; kinds: string[]; all?: string[]; mode?: string; modes?: string[] };
  // brain is whether kamar keeps the brain true on its own, with how many fixes a day, and how many KB each shelf's
  // MEMORY.md, which kamar writes from the notes, may take.
  brain: { on: boolean; index_kb: number; most_read: number };
  // librarian is how the librarian keeps the brain each day: at what time, how many notes an agent looks at on each
  // shelf, and after how many weeks unused it archives a note.
  librarian: LibrarianSettings;
  // fold_lines is how many lines a file's diff may have before the Changes tab folds it, 0 for no limit.
  fold_lines: number;
  // generated are the globs of the files the Changes tab closes by default.
  generated: string[];
  update?: ServerUpdate;
  // automerge is what a repository's automerge keeps to when it says nothing else.
  automerge: { protected: string[]; lines: number };
  // deps are the dependency files a repository's ready worktree runs its setup again for, when it says none.
  deps: string[];
  // ready_every is how often, in minutes, a free computer brings up to date the worktrees it keeps ready.
  ready_every: number;
  // chat is how the conversations with Claude Code run, defaults filled in.
  chat: ChatSettings;
  // oom_score_adj is how soon Linux kills the agents kamar starts when memory runs out, from 0 to 1000.
  oom_score_adj: number;
  // memory, such as 4G, is the most memory the tasks kamar's server runs take together; empty for no limit.
  memory: string;
}

// SettingText is a setting in one language: its name, what changes when it is touched, its unit, and its default in
// words where its value alone says little.
export interface SettingText {
  label: string;
  desc: string;
  unit?: string;
  default?: string;
}

// SettingOption is one of kamar's own settings: its path in Settings, such as prompt_notes.max, the page it is on,
// whether it goes under Advanced, whether its value is a share shown in percent, its texts and its default.
export interface SettingOption {
  key: string;
  page: string;
  advanced?: boolean;
  percent?: boolean;
  en: SettingText;
  es: SettingText;
  default: unknown;
}

export interface ChatSettings {
  server_slots: number;
  permission: string;
  idle: string;
  attach_mb: number;
  dictation: boolean;
  claude_config: string;
  modes: string[];
}

// ReviewSettings are how the review of the inbox puts alike things together and how much of it it reads.
export interface ReviewSettings {
  batch: number;
  small_lines: number;
  max: number;
  notices: number;
}

// NoteUseSettings are the weeks without a task that received it that leave a note unused, the score from which a
// finding of the reviewer repeats a note its task had received, the weeks after which a note's marks weigh half, how
// much of its score the search moves a note by for its utility (none when search_off), and after how many tasks a note
// nobody used counts as ignored.
export interface NoteUseSettings {
  unused_weeks: number;
  repeat_score: number;
  half_life_weeks: number;
  search_weight: number;
  search_off: boolean;
  ignored_after: number;
}

// NoteUtility is what tasks and sessions did with a note, the older the less: how many tasks were given it, how many
// times sessions read it, and how many tasks it helped, went unused in, confused or whose reviewer repeated it; score
// sums it up from -1 to 1, and confused_why is what the latest task it confused said.
export interface NoteUtility {
  shown: number;
  read: number;
  helped: number;
  unused: number;
  confused: number;
  repeated: number;
  score: number;
  confused_why?: string;
  confused_task?: string;
}

export interface PromptNotes {
  on: boolean;
  max: number;
  min_score: number;
  best_share: number;
}

export interface LiveChanges {
  on: boolean;
  every: number;
  max_mb: number;
}

// ServerUpdate is the version kamar's server runs, and how its updates of itself went.
export interface ServerUpdate {
  version: string;
  on: boolean;
  repo: string;
  branch: string;
  installed?: string;
  from?: string;
  installed_at?: string;
  trying?: string;
  waiting?: string;
  waiting_since?: string;
  // here is what runs on kamar's server, by kind, which the waiting version waits for.
  here?: Record<string, number>;
  holding_since?: string;
  max_hold: string;
  // machine_hold is the longest one of the user's computers with an older kamar takes no new tasks, to update first.
  machine_hold?: string;
  problem?: string;
  problem_at?: string;
  failed?: string[];
}

export interface LibrarianSettings {
  on: boolean;
  at: string;
  idle_weeks: number;
}

// ShelfKept is what the librarian did on a shelf: the notes it gave keys, rewrote the description of and archived, by
// path, how many subjects its map has, how many preferences the core of its index has and how many notes it lists as
// the most read when it wrote them, the operations it wrote, and the card with what it proposes.
export interface ShelfKept {
  shelf: string;
  keys?: string[];
  described?: string[];
  archived?: string[];
  topics?: number;
  core?: number;
  read?: number;
  ops?: string[];
  proposal?: string;
  merges?: number;
  fixes?: number;
  states?: number;
  failed?: string[];
}

// LibrarianRun is one time the librarian kept the brain: by its time or by the user, why the plan held its agents,
// and when the user undid what it wrote.
export interface LibrarianRun {
  at: string;
  by: "time" | "hand";
  held?: string;
  shelves: ShelfKept[];
  undone?: string;
}

export interface Librarian {
  on: boolean;
  at: string;
  next?: string;
  working: boolean;
  runs: LibrarianRun[];
}

// Upkeep is how the brain stood when kamar last checked its notes against what they cite.
export interface Upkeep {
  at?: string;
  notes: number;
  skipped?: string[];
  items: UpkeepNote[];
  off: boolean;
}

export interface UpkeepNote {
  path: string;
  name: string;
  shelf: string;
  stale: boolean;
  findings: { severity: "stale" | "review"; ref: string; message: string; deploy?: boolean }[];
  fix?: { at: string; outcome: "proposed" | "kept" | "dropped" | "holds" | "unclear" | "failed"; proposal?: string; why?: string };
  // waiting says the card with the note's fix still waits for the user.
  waiting?: boolean;
}

export interface FoundRepo {
  source: string;
  shown: string;
  name: string;
  kind: "folder" | "github";
  github?: string;
  private?: boolean;
  about?: string;
  last?: string;
  added: boolean;
}

export interface Found {
  root: string;
  repos: FoundRepo[];
  github: { state: "ok" | "none" | "error"; problem?: string };
}

export interface Device {
  id: string;
  name: string;
  paired: string;
  seen: string;
  this: boolean;
  notified: boolean;
}

export interface NotifySettings {
  off: string[];
  contact: string;
  // summary is the time of day, such as 09:00, of the daily summary; off when the user turned it off, empty for 09:00.
  summary: string;
  // release is when kamar tells about each repository's next release: each week on day (off for never) at at, and
  // once past pulls pull requests or days days without deploying, never when 0.
  release: { day: string; at: string; pulls: number; days: number };
  // webhook and desktop are the channels kamar tells the same things on besides the devices: a URL it posts JSON to,
  // signed when it has a secret, and the system's notifications on kamar's computer.
  // secret is always empty, as kamar never sends it back, and saved empty keeps the one there is; signed says whether
  // there is one, and remove_secret takes it away.
  webhook: { url: string; secret: string; signed?: boolean; remove_secret?: boolean };
  desktop: { on: boolean; command: string };
  kinds: string[];
  default_contact: string;
  ready: boolean;
}

export interface PushState {
  ready: boolean;
  key?: string;
  subscriptions: { endpoint: string; service: string; created: string; sent?: string; error?: string }[];
}

export interface Part {
  task?: string;
  kind: "text" | "tool" | "delta" | "user";
  text?: string;
  tool?: string;
  detail?: string;
  input?: Record<string, unknown>;
}

export interface Step {
  name: string;
  parts: Part[];
}

export interface LiveEvent {
  // chat says the tool a conversation's Claude Code uses now, in data, without anything else changing; inbox-review
  // that the review of the inbox with the key in data is kept.
  type: "hello" | "changed" | "agent" | "notify" | "chat" | "inbox-review";
  data?: any;
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
    public data?: Record<string, unknown>,
  ) {
    super(message);
  }
}

// signedOut reloads the page when Cloudflare Access, in front of kamar, wants the user to sign in again: kamar never
// redirects its API, so a redirect can only be Access's, and the reload takes the user to its sign-in.
export function signedOut(res: Response): boolean {
  if (res.type !== "opaqueredirect") return false;
  location.reload();
  return true;
}

// zone is the user's time zone, which kamar tells times in until they set another.
const zone = (() => {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "";
  } catch {
    return "";
  }
})();

export async function api<T>(path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = zone ? { "X-Kamar-Zone": zone } : {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const res = await fetch("/api" + path, {
    method: body === undefined ? "GET" : "POST",
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: "same-origin",
    redirect: "manual",
  });
  if (signedOut(res)) throw new ApiError(401, res.statusText);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new ApiError(res.status, data.error || res.statusText, data);
  }
  return data as T;
}

type Listener = (e: LiveEvent) => void;

// live keeps one stream of events for the whole page, and tells everyone who listens.
const live = {
  source: null as EventSource | null,
  listeners: new Set<Listener>(),
  connected: false,
  watchers: new Set<() => void>(),
  start() {
    if (this.source) return;
    const source = new EventSource("/api/events?lang=" + encodeURIComponent(locale));
    this.source = source;
    source.onopen = () => this.set(true);
    source.onerror = () => {
      this.set(false);
      if (source.readyState === EventSource.CLOSED) {
        this.source = null;
        window.setTimeout(
          () =>
            api("/me").then(
              () => this.start(),
              () => window.setTimeout(() => this.start(), 5000),
            ),
          1000,
        );
      }
    };
    source.onmessage = (m) => {
      let e: LiveEvent;
      try {
        e = JSON.parse(m.data);
      } catch {
        return;
      }
      if (e.type === "hello") this.listeners.forEach((l) => l({ type: "changed" }));
      this.listeners.forEach((l) => l(e));
    };
  },
  stop() {
    this.source?.close();
    this.source = null;
    this.set(false);
  },
  set(c: boolean) {
    if (this.connected !== c) {
      this.connected = c;
      this.watchers.forEach((w) => w());
    }
  },
};

export function startLive() {
  live.start();
}

export function stopLive() {
  live.stop();
}

export function useLive(listener: Listener) {
  const ref = useRef(listener);
  ref.current = listener;
  useEffect(() => {
    const l: Listener = (e) => ref.current(e);
    live.listeners.add(l);
    return () => {
      live.listeners.delete(l);
    };
  }, []);
}

export function useConnected(): boolean {
  return useSyncExternalStore(
    (cb) => {
      live.watchers.add(cb);
      return () => live.watchers.delete(cb);
    },
    () => live.connected,
  );
}

// changed has every page load its data again at once, as after the user did something it shows.
export function changed() {
  live.listeners.forEach((l) => l({ type: "changed" }));
}

// useData fetches a path, and again whenever kamar says something changed.
// seen keeps what each address last answered, for a page to show at once when it opens again while it asks anew.
const seen = new Map<string, unknown>();

function remember(path: string, value: unknown) {
  seen.delete(path);
  seen.set(path, value);
  if (seen.size > 300) seen.delete(seen.keys().next().value as string);
}

// fetched asks for an address with one request in flight at a time, so that a slow kamar does not pile them up.
const fetched = oneInFlight((path) => api<unknown>(path));

// prefetch asks for an address ahead of the page that shows it, so that the page opens with it at once.
export function prefetch(path: string) {
  if (seen.has(path)) return;
  (fetched(path, false) as Promise<unknown>).then((d) => remember(path, d)).catch(() => {});
}

// prefetchPaged asks for the first page of a list ahead, as usePaged keeps it.
export function prefetchPaged(path: string, pageSize: number) {
  const key = "paged:" + path;
  if (seen.has(key)) return;
  (fetched(path + (path.includes("?") ? "&" : "?") + "limit=" + pageSize, false) as Promise<unknown>).then((d) => remember(key, d)).catch(() => {});
}

export function useData<T>(path: string | null): { data: T | undefined; error: string | undefined; reload: () => void } {
  const [data, setData] = useState<T | undefined>(() => (path ? (seen.get(path) as T | undefined) : undefined));
  const [error, setError] = useState<string>();
  const current = useRef(path);
  current.current = path;
  const ask = useCallback(
    (fresh: boolean) => {
      if (!path) return;
      (fetched(path, fresh) as Promise<T>)
        .then((d) => {
          remember(path, d);
          if (current.current === path) {
            setData(d);
            setError(undefined);
          }
        })
        .catch((e: Error) => {
          if (current.current === path) setError(e.message);
        });
    },
    [path],
  );
  const load = useCallback(() => ask(true), [ask]);
  useEffect(() => {
    setData(path ? (seen.get(path) as T | undefined) : undefined);
    setError(undefined);
    ask(false);
  }, [ask]);
  const timer = useRef<number | undefined>(undefined);
  useLive((e) => {
    if (e.type !== "changed") return;
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(load, 150);
  });
  return { data, error, reload: load };
}

// usePaged fetches a list a page at a time, the next page when more is asked for, and again, as far as it got,
// whenever kamar says something changed. after says where a page ended, as the server takes it.
export function usePaged<T>(path: string | null, after: (last: T) => string, pageSize = 40) {
  const [items, setItems] = useState<T[] | undefined>(() => (path ? (seen.get("paged:" + path) as T[] | undefined) : undefined));
  const [more, setMore] = useState(false);
  const [error, setError] = useState<string>();
  const [loading, setLoading] = useState(false);
  const current = useRef(path);
  current.current = path;
  const shown = useRef(pageSize);
  const join = (p: string, q: string) => p + (p.includes("?") ? "&" : "?") + q;
  const ask = useCallback(
    (fresh: boolean) => {
      if (!path) return;
      const want = Math.min(Math.max(shown.current, pageSize), 200);
      (fetched(join(path, "limit=" + want), fresh) as Promise<T[]>)
        .then((got) => {
          remember("paged:" + path, got);
          if (current.current !== path) return;
          setItems(got);
          setMore(got.length === want);
          setError(undefined);
        })
        .catch((e: Error) => current.current === path && setError(e.message));
    },
    [path, pageSize],
  );
  const load = useCallback(() => ask(true), [ask]);
  useEffect(() => {
    shown.current = pageSize;
    const kept = path ? (seen.get("paged:" + path) as T[] | undefined) : undefined;
    setItems(kept);
    setMore(!!kept && kept.length >= pageSize);
    setError(undefined);
    ask(false);
  }, [ask, pageSize]);
  const timer = useRef<number | undefined>(undefined);
  useLive((e) => {
    if (e.type !== "changed") return;
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(load, 200);
  });
  const loadMore = useCallback(() => {
    if (!path || !items?.length || !more || loading) return;
    setLoading(true);
    api<T[]>(join(path, "limit=" + pageSize + "&after=" + encodeURIComponent(after(items[items.length - 1]))))
      .then((got) => {
        if (current.current !== path) return;
        setItems((prev) => [...(prev || []), ...got]);
        shown.current = (items?.length || 0) + got.length;
        setMore(got.length === pageSize);
      })
      .catch((e: Error) => setError(e.message))
      .finally(() => setLoading(false));
  }, [path, items, more, loading, pageSize, after]);
  return { items, more, loading, error, loadMore, reload: load };
}

// Interventions are the times a person stepped in on tasks, by how; by_kamar the times kamar had one go on itself.
export interface Interventions {
  answered: number;
  after_end: number;
  after_stop: number;
  while_working: number;
  total: number;
  by_kamar?: number;
}

export type RoundReason = "task" | "gates" | "review" | "minors" | "person" | "kamar" | "base" | "evidence" | "unfinished";

export interface MetricsTask {
  id: string;
  repo: string;
  task: string;
  created: string;
  week: string;
  state: TaskState;
  why?: string;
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
  whys: { state: TaskState; why: string; n: number }[];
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

export interface NoteRef {
  path: string;
  name: string;
}

// NoteReadVia is how a note a session read had reached it: the hook of the user's messages, the hook on files, a
// search, the shelf's index, or none of these.
export type NoteReadVia = "prompt" | "file" | "search" | "index" | "other";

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
  // given to ignored_after tasks or more that nobody read or used.
  serving?: (NoteRef & NoteUtility)[];
  confusing?: (NoteRef & NoteUtility)[];
  ignored_after?: number;
  ignored?: (NoteRef & NoteUtility)[];
}
