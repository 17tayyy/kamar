// What the pages of the work read of kamar's API.
import { api } from "./api";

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
  // issue_kind is the source of issue: kamar, github or linear.
  issue_kind?: "kamar" | "github" | "linear";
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
  // why_code is the code of the reason why gives, when kamar wrote it.
  why_code?: string;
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
  // chat is the conversation whose agent made it, if one did.
  chat?: string;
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
  // start is how its task starts, while it is in the backlog.
  start?: StartMode;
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

// AnyRun is a run of a scheduled task or of a guard, with which one it was; kind and cap are the guard's.
export interface AnyRun {
  cursor: string;
  at: string;
  id: string;
  name: string;
  zone: string;
  schedule?: ScheduleRun;
  guard?: GuardRun;
  kind?: GuardKind;
  cap?: number;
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
  // start is how its task starts, while it is in the backlog.
  start?: StartMode;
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
// error and try again, connect again the computer a check waits for, fix the setup of a repository, update Claude Code,
// renew a GitHub token about to expire, or look at a task that sent a secret elsewhere.
export type AlertFix = "tracker" | "secret" | "token" | "github" | "search" | "guard" | "retry" | "computer" | "setup" | "claude" | "renew" | "leak";

// Alert is something of kamar's that runs on its own, such as a guard, that failed again and again, and that kamar
// stopped trying until the user sees to it: what to do, the last error, and how many times in a row since when. A
// merge_check is the check of a pull request on its moved base, named owner/repo#n, a no_computer one that waits for
// machine, a computer kamar does not know, and notes_reviewer the reviewer of the notes. A setup one is the setup of the
// worktree machine, kamar's server without one, keeps ready for source; plan_usage, the /usage of the account in the
// folder name there; github_token, a token, of the owner name when there is one, that expires at ref; and secret_leak a
// task, its ref, or without one the setup of the repository name, whose requests with a secret for a host that is not
// the secret's kamar cut.
export interface Alert {
  key: string;
  kind: "guard" | "merge_check" | "no_computer" | "notes_reviewer" | "setup" | "plan_usage" | "github_token" | "secret_leak";
  ref?: string;
  name?: string;
  repo?: string;
  // source is the repository a guard works on, when it is only one.
  source?: string;
  machine?: string;
  fix: AlertFix;
  why: string;
  times: number;
  since: string;
  at: string;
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

// Outlook is where a task of the backlog stands to start: on which computer, "" for the server, and whether it
// starts now or what it waits for.
export interface Outlook {
  task: string;
  auto: boolean;
  now: boolean;
  machine: string;
  waits?: "manual" | "after" | "after_failed" | "off" | "paused" | "plan" | "machine_off" | "machine_updating" | "machine_paused" | "machine_repo" | "slot" | "ok";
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
  // paused is its pause: it starts no task until until, or until it is resumed; stop says its tasks were stopped then.
  paused?: { since: string; until?: string; stop?: boolean };
  seen?: string;
  running: number;
  waiting: number;
  this?: boolean;
  // last is the task it ended last.
  last?: { id: string; task: string; state: TaskState; ended: string };
  // memory is how it holds its tasks to a memory limit, as it last said; an older kamar does not say.
  memory?: MemoryState;
  // settings are how many tasks it runs at once and the most memory they take, as Settings say over its worker.yaml.
  // own_slots and own_memory say that they say nothing of that one, which goes as its file does.
  settings?: { slots: number; memory: string; own_slots?: boolean; own_memory?: boolean };
  // going_back says that what Settings said was forgotten and it has yet to say how it runs by its own file.
  going_back?: boolean;
  // chats is the Claude account its conversations run with; folder is empty while it is that of its tasks.
  chats?: { folder?: string; signed_in: boolean; email?: string; problem?: string; takes: boolean };
  // accounts are the Claude accounts it has signed in to, and which its tasks and conversations run with.
  accounts?: Accounts;
}

// Accounts are the Claude accounts of a computer, or of kamar's server: tasks is what Settings name for its tasks, a
// folder or "auto" for the one with the most room, none when they leave them to the computer; chats the folder they
// name for its conversations, empty while they go with the account of the tasks; next the folder its tasks go to from
// their next step, and in_use the one they run with now. takes says kamar there can be told to move them, and login
// is how signing in to another account goes there.
export interface Accounts {
  tasks?: string;
  chats?: string;
  next?: string;
  in_use?: string;
  known: KnownAccount[];
  problem?: string;
  takes: boolean;
  login?: AccountLogin;
  // signed_in_at is when the last signing in to another account there ended well.
  signed_in_at?: string;
  told?: string;
}

// KnownAccount is one Claude account a computer has, kept in folder, with its plan's usage by kamar's latest reading.
export interface KnownAccount {
  folder: string;
  signed_in: boolean;
  email?: string;
  plan?: string;
  problem?: string;
  usage?: Plan;
}

// AccountLogin is how signing in to an account goes: kamar asks Claude Code for its page, waits for the code that page
// gives, checks it, and ends done or failed, with why.
export interface AccountLogin {
  stage: "opening" | "code" | "checking" | "done" | "failed";
  folder?: string;
  url?: string;
  error?: string;
  at: string;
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
  // unconfirmed is why a second reading made minor a finding that blocked, and was the severity it had.
  unconfirmed?: string;
  was?: string;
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
  // kamar_said is what kamar itself told its agent to start it, which goes before what the user did.
  kamar_said?: string;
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
  // judged_round is the round whose review stands, when the last one changed nothing and the task stopped there.
  judged_round?: number;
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
  // secrets_read are the names of the secrets whose value its agent could read, secrets_hosted those it only had a marker
  // of, and secret_leaks the requests that carried such a marker to a host that is not the secret's, which kamar cut.
  secrets_read?: string[];
  secrets_hosted?: string[];
  secret_leaks?: { name: string; host: string; at: string }[];
  // unpushed says the task needs a person because kamar could not push its branch: publishing it pushes it again.
  unpushed?: boolean;
  // unopened says GitHub failed as kamar opened its pull request, which it lacks: publishing it opens it.
  unopened?: boolean;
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
  undoing?: boolean;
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
}

export interface Status {
  now: string;
  running: TaskLine[];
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
  suggestion?: import("~/components/work/SetupSuggestion").Suggestion;
  // issues is where its issues come from; empty, from Linear when it has a team there and from GitHub when it does not.
  issues?: "" | "github" | "linear";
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
  mcp_servers?: import("~/work/mcp").McpServer[] | null;
  // last is how each of its checks went, by name, the last time a task of the repository ran it.
  last?: Record<string, { ok: boolean; flaky?: boolean; at: string; task: string }>;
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
  // github is where GitHub is, its web, and its API when it is not where the web says; and how kamar takes its issues.
  github: { web: string; api: string; label: string; every: string; plan: boolean };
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
  // github_token_notice is how many days before a GitHub token of kamar's expires kamar says so in Now.
  github_token_notice: number;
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
  brain: { on: boolean; fixes_per_day: number; index_kb: number; most_read: number };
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
  // says is the short phrase of one that is not folded in the window of the new app.
  says?: string;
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
  // channel is what it updates itself from: the signed releases, or the builds of main.
  channel?: "releases" | "main";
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
  notes_per_day: number;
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

export interface NotifySettings {
  // off are the kinds with every type of notice off, and on whether each type is, with a switch of its own.
  off: string[];
  on?: Record<string, boolean>;
  contact: string;
  // summary is the time of day, such as 09:00, of the daily summary, and off when there is none, as by default.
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

export interface Part {
  task?: string;
  kind: "text" | "tool" | "delta" | "user";
  text?: string;
  tool?: string;
  detail?: string;
  input?: Record<string, unknown>;
}

export interface LiveEvent {
  // chat says the tool a conversation's Claude Code uses now, in data, without anything else changing; inbox-review
  // that the review of the inbox with the key in data is kept.
  type: "hello" | "changed" | "board" | "agent" | "notify" | "chat" | "inbox-review";
  data?: any;
}

export type RoundReason = "task" | "gates" | "review" | "minors" | "person" | "kamar" | "base" | "evidence" | "unfinished";

// drafted says whether an answer has a review comment that waits for the user's OK to go to GitHub.
export const drafted = (a?: PullAnswer) => !!a?.draft && !a.posted && !a.dropped;

// retryAlert has kamar try again what it stopped.
export function retryAlert(key: string): Promise<unknown> {
  return api("/alerts/retry", { key });
}

// Device is a browser or a phone paired with kamar; notified says it takes kamar's notices.
export interface Device {
  id: string;
  name: string;
  paired: string;
  seen: string;
  this: boolean;
  notified: boolean;
}
