import type { LibrarianRun } from "./work";

// What the pages of the brain show: its notes, what changed in them and how they stand.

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
  fixes_left: number;
  fixes_per_day: number;
  off: boolean;
}

export interface UpkeepNote {
  path: string;
  name: string;
  shelf: string;
  stale: boolean;
  findings: { severity: "stale" | "review"; ref: string; message: string; deploy?: boolean }[];
  fix?: { at: string; outcome: "proposed" | "holds" | "unclear" | "failed"; proposal?: string; why?: string };
  // waiting says the card with the note's fix still waits for the user.
  waiting?: boolean;
}

// BrainChange is a change of a file of the brain, signed by the computer that made it.
export interface BrainChange {
  seq: number;
  path: string;
  name: string;
  shelf: string;
  action: string;
  machine: string;
  at: string;
  plus?: number;
  minus?: number;
  // also is how many more files the same change touched.
  also?: number;
  // latest says nothing changed the file after it, so that it can be undone.
  latest: boolean;
  deleted?: boolean;
}

export interface DiffLine {
  op: "same" | "added" | "removed";
  text: string;
}

export interface ChangeView {
  change: BrainChange;
  files: { path: string; from?: string; deleted?: boolean; created?: boolean; lines: DiffLine[] }[];
  base?: string;
}

export interface BrainNote {
  path: string;
  shelf: string;
  name: string;
  description: string;
  kind?: string;
  tags?: string[];
  verified?: string;
  written: string;
  archived?: boolean;
  status?: "stale" | "review" | "verified";
  learned?: { task: string; issue?: string; outcome: "kept" | "accepted"; why?: string; at: string };
  utility?: NoteUtility;
}

export interface Library {
  notes: BrainNote[];
  checked?: string;
}

interface NoteLink {
  path: string;
  name: string;
}

export interface NoteView {
  note: BrainNote;
  content: string;
  body?: string;
  scope?: string;
  sources?: string[];
  applies_to?: string[];
  // audience is "sessions" for a note only for the user's sessions, which kamar gives no task.
  audience?: string;
  links?: NoteLink[];
  mentions?: NoteLink[];
  related?: NoteLink[];
  history?: BrainChange[];
}

export interface BrainWeek {
  since: string;
  changed: BrainChange[];
  fixed: { path: string; name: string; shelf: string; message: string; ref: string; at: string }[];
}

export interface BrainSkill {
  name: string;
  description?: string;
  source: string;
  path?: string;
}
