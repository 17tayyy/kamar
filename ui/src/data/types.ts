// What the sidebar reads of kamar's API: each type has only the fields it uses.

export interface Task {
  id: string;
  state: string;
  repo: string;
  task: string;
  machine?: string;
  ended?: string;
  question?: string;
  secret?: string;
}

export interface Plan {
  // account is whose plan it is, told only while the chats have an account of their own.
  account?: string;
  five_hour_used_percent: number;
  week_used_percent: number;
  five_hour_pause_percent?: number;
  week_pause_percent?: number;
  stale?: boolean;
  // no_data says kamar could not read how much of it is used, so that its percents say nothing.
  no_data?: boolean;
}

export interface Repo {
  repo: string;
  // source is where it is, a path or a URL: what a chat names its repository by.
  source?: string;
  project?: string;
}

export interface Status {
  running: Task[];
  waiting_for_user: Task[];
  asking_ok?: Task[];
  ended_last_day: Task[];
  proposals_waiting?: { id: string; items: { kind: string }[] }[];
  plan?: Plan;
  // chat_plans are the plans of the accounts the chats run with, when they are not that of the tasks.
  chat_plans?: Plan[];
  repos: Repo[];
}

export interface Chat {
  id: string;
  title: string;
  // repo is the source of its repository, not its name, or empty.
  repo: string;
  // state is missing from a kamar that does not tell it yet, and may be one this app does not know.
  state?: string;
  pinned?: boolean;
  tool?: string;
  asks?: { request?: string };
  updated: string;
  // settled is when it last ended a turn or asked the user, missing from a kamar that does not tell it.
  settled?: string;
}

export interface Machine {
  name: string;
  online: boolean;
  worker?: boolean;
}

// Switched is a scheduled task or a guard, which the user turns on and off.
export interface Switched {
  id: string;
  on: boolean;
}

export interface Pull {
  // pull is its repository and its number, as in owner/name#number.
  pull: string;
  // state is open, draft, merged or closed.
  state: string;
  // waits_turn is there while kamar has yet to have its task bring it up to date with its base.
  waits_turn?: unknown;
}

export interface PullQuestions {
  pull: string;
  repo: string;
  questions: { id: string }[];
}

export interface Suggestion {
  source: string;
  repo: string;
  state: string;
  blocked?: unknown;
  at: string;
}

export interface Marks {
  gone?: string[];
}
