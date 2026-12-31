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

// WaitsTurn is how a pull request that conflicts with its base, or that its base breaks without conflicting, waits for
// its turn to catch up: turn is the one whose turn it is, and behind the one just before it. computer is the one its task
// goes on on, when it is off: the others go before it until it is back.
export interface WaitsTurn {
  base: string;
  breaks?: boolean;
  behind: number;
  turn?: number;
  computer?: string;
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
export type AlertFix = "tracker" | "secret" | "token" | "github" | "search" | "guard" | "retry" | "computer" | "setup" | "claude" | "renew" | "leak" | "room";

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
  kind: "guard" | "merge_check" | "no_computer" | "notes_reviewer" | "setup" | "plan_usage" | "github_token" | "secret_leak" | "no_room";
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
  // also are, for a disk with no room, the other computers on it, and disk how much is left.
  also?: string[];
  disk?: { total: number; free: number; enough: number };
}

// GuardNotice is a time a guard went off in the last week, as the Inbox tells it.
export interface GuardNotice extends GuardRun {
  guard: string;
  name: string;
  kind: GuardKind;
  days?: number;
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
  waits?:
    "manual" | "after" | "after_failed" | "off" | "paused" | "plan" | "machine_off" | "machine_updating" | "machine_paused" | "machine_no_room" | "machine_repo" | "slot" | "ok";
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
  // disk is the disk its kamar keeps its data on, as it last said; an older kamar does not say.
  disk?: DiskNow;
  // settings are how many tasks it runs at once and the most memory they take, as Settings say over its worker.yaml.
  // own_slots and own_memory say that they say nothing of that one, which goes as its file does.
  settings?: { slots: number; memory: string; own_slots?: boolean; own_memory?: boolean };
  // going_back says that what Settings said was forgotten and it has yet to say how it runs by its own file.
  going_back?: boolean;
  // chats is the Claude account the sessions the user opens on it from the Claude app run with; folder is empty while it is that of its tasks.
  chats?: { folder?: string; signed_in: boolean; email?: string; problem?: string; takes: boolean };
  // accounts are the Claude accounts it has signed in to, and which its tasks and those sessions run with.
  accounts?: Accounts;
}

// DiskNow is a disk's size and the room left on it, in bytes; low says little is left, and none that it has no room for new
// work, which its computer gets again with enough free.
export interface DiskNow {
  total: number;
  free: number;
  low?: boolean;
  none?: boolean;
  enough?: number;
}

// Accounts are the Claude accounts of a computer, or of kamar's server: tasks is what Settings name for its tasks, a
// folder or "auto" for the one with the most room, none when they leave them to the computer; chats the folder they
// name for the sessions the user opens there from the Claude app, empty while they go with the account of the tasks; next the folder its tasks go to from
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

// HarnessRun is what one agent of a round ran with: its model and effort, its tools, the uses denied it, the MCP
// servers it reached and, in missing_mcp, the user's chosen for it that its computer does not have. user_settings is the folder whose
// Claude Code settings, skills and plugins it loaded, and other_settings says they are not those of the user's sessions.
export interface HarnessRun {
  agent: string;
  model?: string;
  effort?: string;
  tools?: string[];
  denied?: string[];
  mcp?: string[];
  missing_mcp?: string[];
  user_settings?: string;
  other_settings?: boolean;
}

export interface Round {
  number: number;
  // harness is what each agent of the round ran with; none in the rounds of before kamar kept it.
  harness?: HarnessRun[];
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
  // trial_stands says nothing that may run changed since the commit in review's since, so that the trial of then stands.
  trial_stands?: boolean;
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
  review?: { approved: boolean; summary: string; findings?: Finding[]; problem?: string; at?: string; since?: string };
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
  // after_deploy is what its reviewer left to do once it is deployed, until it is marked as done, and none when it will not
  // go in. repo and item, which mark it, come once its pull request merged.
  after_deploy?: { what: string; why?: string; repo?: string; item?: string }[];
  resume?: string;
  resume_on?: string;
  can_go_on?: boolean;
  // unheard is what the user told it to go on with that no agent got, as it could no longer go on where it ran.
  unheard?: string;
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
  // title, body, team and labels are an issue of Linear's, which kamar creates at url once approved; its note, if any,
  // works around the defect the issue fixes, and is kept only with it.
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
  // waits_turn, on an open one of a task, says it waits for its turn to catch up with its base.
  waits_turn?: WaitsTurn;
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
  // no_risks says nobody looks for risks in it, as kamar's reviewer approved its latest commit.
  no_risks?: boolean;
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
    // approved says kamar's reviewer had approved the commit it read, so it looked for no risks.
    approved?: boolean;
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
  // url is where it is on GitHub. A kamar of before does not say it.
  url?: string;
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

export interface Part {
  task?: string;
  kind: "text" | "tool" | "delta" | "user";
  text?: string;
  tool?: string;
  detail?: string;
  input?: Record<string, unknown>;
}

export interface LiveEvent {
  type: "hello" | "changed" | "board" | "agent" | "notify";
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
