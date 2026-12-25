import type { TaskState } from "./work";

// The brain's page and a note as GET /brain and GET /brain/note answer them. internal/api/brainpage.go and brainnote.go
// say what each field is.
export interface BrainPage {
  today: string;
  learns?: boolean;
  notes: number;
  used: number;
  since?: string;
  cards: BrainCard[];
  kinds: Record<ApiKind, number>;
  days?: BrainDay[];
  rows?: BrainRow[];
  next?: string;
  // by is the list the rows are of, and weeks how many without a piece of work that had it leave a note unused.
  by?: By;
  weeks?: number;
  archived?: { notes: number; rows: BrainRow[]; next?: string };
}

export type ApiKind = "pitfall" | "decision" | "preference" | "other";

interface BrainPlace {
  place: "me" | "project" | "others";
  project?: string;
}

export interface BrainCard extends BrainPlace {
  notes: number;
  kinds: Record<ApiKind, number>;
  about?: string[];
}

export interface BrainDay {
  day?: string;
  before?: boolean;
  notes: number;
  rows: BrainRow[];
}

export interface BrainRow extends BrainPlace {
  path: string;
  shelf: string;
  title: string;
  says?: string;
  kind: ApiKind;
  day?: string;
  at?: string;
  before?: boolean;
  used: number;
  archived?: boolean;
  // Why it is in the list asked for.
  helped?: number;
  unused?: "not_given" | "ignored";
  read?: number;
  fails?: NoteFail;
}

export interface NoteFail {
  how: "confused" | "repeated";
  why?: string;
  task: string;
  title?: string;
  gone?: boolean;
  at: string;
}

export interface NoteTask {
  task: string;
  title?: string;
  state?: TaskState;
  running?: boolean;
  gone?: boolean;
  at?: string;
  said?: "helped" | "unused" | "confused";
  why?: string;
  repeated?: boolean;
  repeated_why?: string;
}

export interface NoteChange {
  seq: number;
  at: string;
  day: string;
  what: "created" | "edited" | "retouched" | "relinked" | "verified" | "renamed" | "moved" | "archived" | "unarchived" | "restored" | "undone" | "deleted";
  by?: string;
  by_kamar?: boolean;
  path: string;
  from?: string;
}

export interface NoteOrigin {
  from: "task" | "pull" | "computer" | "user";
  task?: string;
  title?: string;
  state?: TaskState;
  gone?: boolean;
  pull?: string;
  url?: string;
  by?: "user" | "kamar";
  machine?: string;
  day?: string;
}

// NoteWords is what the user said of a note, correcting it or, with taught, teaching it, and how writing it into the note
// goes: an agent is at it, it waits for the plan, it could not be done, what it wrote was undone, or it is done.
export interface NoteWords {
  said: string;
  at: string;
  day: string;
  taught?: boolean;
  state: "rewriting" | "plan" | "failed" | "undone" | "done";
}

export interface NoteWhole extends BrainRow {
  gone?: undefined;
  words?: NoteWords;
  name: string;
  file: string;
  type?: string;
  description?: string;
  tags?: string[];
  sources?: string[];
  verified?: string;
  body: string;
  content: string;
  error?: string;
  given: { to: "all" | "repos" | "nobody"; repos?: { repo: string; project: string; start: boolean }[]; start: boolean; files?: string[]; sessions?: boolean };
  origin?: NoteOrigin;
  tasks: NoteTask[];
  said: Record<"helped" | "unused" | "confused" | "repeated", number>;
  reads: Record<string, number>;
  changes: NoteChange[];
  checked?: string;
  findings?: { severity: "stale" | "review"; ref: string; message: string }[];
  around: { path: string; title: string; kind: ApiKind; how: "superseded_by" | "supersedes" | "links" | "mentions" | "related"; archived?: boolean }[];
}

export interface NoteGone extends BrainPlace {
  gone: true;
  path: string;
  title: string;
  at: string;
  day: string;
  by?: string;
  changes: NoteChange[];
}

export const kinds = ["pitfall", "decision", "preference", "how"] as const;
export type Kind = (typeof kinds)[number];

// kindOf is the type of a note as the address and the words name it.
export const kindOf = (kind: ApiKind): Kind => (kind === "other" ? "how" : kind);
export const countOf = (of: Record<ApiKind, number>, kind: Kind) => of[kind === "how" ? "other" : kind];

// lists are what the notes may be looked at by, besides the latest first.
export const lists = ["useful", "unused", "failing"] as const;
export type By = (typeof lists)[number];

// What the page shows lives in its address: q, the words, kind, about, its card, by, its list, and work, what is open. The
// names view=changes and change are kept for what has changed, which do nothing yet.
export interface BrainAsk {
  q?: string;
  kind?: Kind;
  // about is me, other or a project.
  about?: string;
  // by is none for the latest first.
  by?: By;
}

const queryOf = (address: string) => new URLSearchParams(address.split("?")[1] ?? "");

export function askOf(address: string): BrainAsk {
  const all = queryOf(address);
  const [q, kind, about, by] = [all.get("q"), all.get("kind") as Kind, all.get("about"), all.get("by") as By];
  return { ...(q && { q }), ...(kinds.includes(kind) && { kind }), ...(about && { about }), ...(lists.includes(by) && { by }) };
}

const written = (all: URLSearchParams) => all.toString().replaceAll("%2F", "/").replaceAll("%3A", ":").replaceAll("%40", "@");

export const brainHome = "/brain";

export function brainAddress(ask: BrainAsk = {}, { work, of = [] }: { work?: string; of?: string[] } = {}) {
  const all = new URLSearchParams(Object.entries({ q: ask.q, kind: ask.kind, about: ask.about, by: ask.by, work }).filter(([, v]) => v) as [string, string][]);
  for (const from of of) all.append("of", from);
  const text = written(all);
  return brainHome + (text && "?" + text);
}

// cardAsked is the value about has for a card.
export const cardAsked = (c: BrainPlace) => (c.place === "others" ? "other" : (c.project ?? "me"));

// brainAsks is the one request the page is drawn from, or that of the rows after some. With a project in the bar there
// are no cards.
export function brainAsks(address: string, project: string, after = "", archived = false) {
  const { q, kind, about, by } = askOf(address);
  const card = project ? "" : about === "other" ? "others" : about;
  const all = new URLSearchParams(
    Object.entries({ q, kind: kind === "how" ? "other" : kind, card, project, by, after, archived: archived && "1" }).filter(([, v]) => v) as [string, string][],
  ).toString();
  return "/brain" + (all && "?" + all);
}

// A note is open by note: and its path, or its name when that is all a link has.
export const isNote = (id: string) => id.startsWith("note:");
export const noteWork = (ref: string) => "note:" + ref;
export const noteRef = (id: string) => id.slice(5);
export const noteAsks = (ref: string) => "/brain/note?ref=" + encodeURIComponent(ref);

// The pages something opens beside.
const besides = ["/", "/pulls", "/tasks", "/schedules", "/settings/performance", brainHome];

const fromsOf = (all: URLSearchParams) => all.getAll("of");

// placed is an address with a work open and, behind it, what closing goes back to. While something is over the work the
// user was reviewing, review has its id in place of 1, so that going back to it goes on with the review.
function placed(address: string, id: string, behind: string[]): string {
  const all = queryOf(address);
  const reviewed = all.get("review") === "1" ? all.get("work") : all.get("review");
  for (const k of ["of", "review", "tab"]) all.delete(k);
  all.set("work", id);
  if (reviewed === id) all.set("review", "1");
  else if (reviewed && behind.includes(reviewed)) all.set("review", reviewed);
  for (const f of behind) all.append("of", f);
  return address.split("?")[0] + "?" + written(all);
}

// openOver opens a note, or what a note leads to, in the place of what is open beside the page, which stays in the
// address for closing to go back to it. Anywhere else it opens beside the brain.
export function openOver(id: string, address: string): string {
  if (!besides.includes(address.split("?")[0])) return brainAddress({}, { work: id });
  const all = queryOf(address);
  const now = all.get("work");
  const from = fromsOf(all);
  // A note opened from another takes its place: what comes back is what the first was opened from.
  const over = now && now !== id && !(isNote(now) && isNote(id)) ? [now, ...from] : from;
  // Each is there once: what was behind and opens again leaves its place there, and the others stay.
  return placed(
    address,
    id,
    over.filter((f) => f !== id),
  );
}

// backFrom is where closing goes when what is open was opened from a note or is a note opened from something.
export function backFrom(address: string): string | undefined {
  const all = queryOf(address);
  const [last, ...rest] = fromsOf(all);
  if (!last || !(isNote(last) || isNote(all.get("work") || "") || rest.length)) return undefined;
  return placed(address, last, rest);
}

// tabbed is the same address with another tab of the work that is open.
export function tabbed(address: string, tab: string): string {
  const all = queryOf(address);
  if (tab === "summary") all.delete("tab");
  else all.set("tab", tab);
  return address.split("?")[0] + "?" + written(all);
}

// renamed is the same address with a note at the path it has now.
export function renamed(address: string, path: string): string {
  const all = queryOf(address);
  all.set("work", noteWork(path));
  return address.split("?")[0] + "?" + written(all);
}
