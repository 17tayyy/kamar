import { healthAsks } from "./brainHealth";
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
  // matches are the paths of all the notes that answer the words, also those still to bring.
  matches?: string[];
  next?: string;
  // by is the list the rows are of, and weeks how many without a piece of work that had it leave a note unused.
  by?: By;
  weeks?: number;
  archived?: { notes: number; rows: BrainRow[]; next?: string };
  // past is what changed in the notes, in the place of the rows, with view=changes.
  past?: PastDay[];
  // changes are how many of those are of one note, also the ones still to bring.
  changes?: number;
}

// BrainVault is all the brain, for the folders and the graph: every live note, the latest first, with the places in cards of
// the folders it is in, and links, the pairs of items that are tied. internal/api/brainvault.go says what each field is.
export interface BrainVault extends Pick<BrainPage, "today" | "learns" | "notes" | "used" | "since" | "cards" | "kinds"> {
  vault: true;
  items: VaultNote[];
  links: [number, number][];
}

export interface VaultNote {
  path: string;
  title: string;
  short?: string;
  kind: ApiKind;
  used?: number;
  in: number[];
}

export const isVault = (data: unknown): data is BrainVault => !!data && typeof data === "object" && "vault" in data;

export interface PastDay {
  day: string;
  rows: PastRow[];
}

// PastNote is a note that changed: path is what it opens by, and seq the change.
export interface PastNote extends BrainPlace {
  seq?: number;
  path?: string;
  title?: string;
  kind?: ApiKind;
  gone?: boolean;
}

type PastWhat =
  "learned" | "noted" | "taught" | "corrected" | "forgotten" | "recovered" | "changed" | "restored" | "archived" | "unarchived" | "moved" | "renamed" | "deleted" | "undone";

// PastBy is who made a change: machine is the computer of a session, and task the piece of work, with no title once deleted.
export interface PastBy {
  by?: "user" | "kamar" | "reviewer" | "task" | "session" | "night";
  machine?: string;
  task?: string;
  task_title?: string;
}

// PastRow is a line of what changed: a note, or, with count, several at once. history is the night in the history, of the
// day history_day, while that still has it, and notes are those it is of once it does not.
export interface PastRow extends PastNote, PastBy {
  key: string;
  what: PastWhat | "night" | "upload" | "undone_all";
  at: string;
  day: string;
  into?: PastNote;
  count?: number;
  notes?: PastNote[];
  history?: string;
  history_day?: string;
}

// ChangeLines is what a change of a note took out and put in, and what may be done with it: undo it, as the last one, or
// go back to what it left, over the version base and no other.
export interface ChangeLines {
  seq: number;
  can?: "undo" | "back";
  base?: string;
  lines: { op: "same" | "added" | "removed"; text: string }[];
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
  // short is the name Claude gave it, in a few words, once it has one.
  short?: string;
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
  // is and who say it as the list of what changed does: by is only the name of a device.
  is?: PastWhat;
  who?: PastBy["by"];
  machine?: string;
  task?: string;
  task_title?: string;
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
  around: { path: string; title: string; short?: string; kind: ApiKind; how: "superseded_by" | "supersedes" | "links" | "mentions" | "related"; archived?: boolean }[];
}

export interface NoteGone extends BrainPlace {
  gone: true;
  path: string;
  title: string;
  // short is the name it had, while kamar still has it.
  short?: string;
  at: string;
  day: string;
  by?: string;
  changes: NoteChange[];
  // body is what it said, and recovers the change to undo for it to come back.
  body?: string;
  kind?: ApiKind;
  recovers?: number;
}

export const kinds = ["pitfall", "decision", "preference", "how"] as const;
export type Kind = (typeof kinds)[number];

// kindOf is the type of a note as the address and the words name it.
export const kindOf = (kind: ApiKind): Kind => (kind === "other" ? "how" : kind);
export const countOf = (of: Record<ApiKind, number>, kind: Kind) => of[kind === "how" ? "other" : kind];

// nameWords is how many words a short name has at most, and so what stands for it.
export const nameWords = 6;

// nameOf is what a note goes by in a list or in the graph: its short name or, until it has one, how its sentence begins.
export function nameOf({ short, title = "" }: { short?: string; title?: string }): string {
  if (short) return short;
  const words = title.trim().split(/\s+/);
  return words.length <= nameWords
    ? words.join(" ")
    : words
        .slice(0, nameWords)
        .join(" ")
        .replace(/[\s,;:.([«"“—-]+$/, "") + "…";
}

const wordsOf = (text: string) =>
  text
    .toLowerCase()
    .match(/[\p{L}\p{N}]+/gu)
    ?.join(" ");

// headOf is what an open note has at its top: its short name and, under it, its sentence whole. Until it has a name, or when
// both say the same, the sentence is the name and nothing goes under it.
export function headOf({ short, title }: { short?: string; title: string }): { name: string; sentence?: string } {
  return short && wordsOf(short) !== wordsOf(title) ? { name: short, sentence: title } : { name: title };
}

// lists are what the notes may be looked at by, besides the latest first.
export const lists = ["useful", "unused", "failing"] as const;
export type By = (typeof lists)[number];

// What the page shows lives in its address: q, the words, kind, the types that are on, about, its folder, by, its list, view, which is changes for
// what has changed in the place of the notes and health for how the brain stands, and work, what is open, with change, the one of its changes that is unfolded.
export interface BrainAsk {
  q?: string;
  // only are the types that are on, none for all of them.
  only?: Kind[];
  // about is me, other or a project.
  about?: string;
  // by is none for the latest first.
  by?: By;
  // view goes with no words nor list. How the brain stands, which is health, is of all of it: it goes with nothing else.
  view?: "changes" | "health";
}

const queryOf = (address: string) => new URLSearchParams(address.split("?")[1] ?? "");

export function askOf(address: string): BrainAsk {
  const all = queryOf(address);
  if (all.get("view") === "health") return { view: "health" };
  const only = kinds.filter((k) => all.get("kind")?.split(",").includes(k));
  const [q, about, by] = [all.get("q"), all.get("about"), all.get("by") as By];
  const filter = { ...(only.length > 0 && only.length < kinds.length && { only }), ...(about && { about }) };
  if (all.get("view") === "changes") return { ...filter, view: "changes" };
  return { ...(q && { q }), ...filter, ...(lists.includes(by) && { by }) };
}

const written = (all: URLSearchParams) => all.toString().replaceAll("%2F", "/").replaceAll("%3A", ":").replaceAll("%40", "@").replaceAll("%2C", ",");

export const brainHome = "/brain";

export function brainAddress(ask: BrainAsk = {}, { work, of = [], change }: { work?: string; of?: string[]; change?: number } = {}) {
  const all = new URLSearchParams(
    Object.entries({
      view: ask.view,
      q: ask.q,
      kind: ask.only && ask.only.length < kinds.length ? ask.only.join(",") : undefined,
      about: ask.about,
      by: ask.by,
      work,
      change: change && String(change),
    }).filter(([, v]) => v) as [string, string][],
  );
  for (const from of of) all.append("of", from);
  const text = written(all);
  return brainHome + (text && "?" + text);
}

// cardAsked is the value about has for a card.
export const cardAsked = (c: BrainPlace) => (c.place === "others" ? "other" : (c.project ?? "me"));

// vaultAsks is the request of all the brain, or of a project.
export const vaultAsks = (project: string) => "/brain/vault" + (project && "?project=" + encodeURIComponent(project));

// listsOf says whether a list takes the place of the folders: what some words find, a list or what has changed.
export const listsOf = ({ q, by, view }: BrainAsk) => !!q || !!by || view === "changes";

// brainAsks is what the page asks for: all the brain, or the list in the place of its folders, or its rows after some. With
// a project in the bar there are no cards.
export function brainAsks(address: string, project: string, after = "", archived = false) {
  const ask = askOf(address);
  const { q, only, about, by, view } = ask;
  if (view === "health") return healthAsks;
  if (!listsOf(ask)) return vaultAsks(project);
  const card = project ? "" : about === "other" ? "others" : about;
  const all = new URLSearchParams(
    Object.entries({ view, q, kind: only?.map((k) => (k === "how" ? "other" : k)).join(","), card, project, by, after, archived: archived && "1" }).filter(([, v]) => v) as [
      string,
      string,
    ][],
  ).toString();
  return "/brain" + (all && "?" + all);
}

// A note is open by note: and its path, or its name when that is all a link has.
export const isNote = (id: string) => id.startsWith("note:");
export const noteWork = (ref: string) => "note:" + ref;
export const noteRef = (id: string) => id.slice(5);
export const noteAsks = (ref: string) => "/brain/note?ref=" + encodeURIComponent(ref);
// A note is also open by one of its changes, when that is all a link has.
export const changeWork = (seq: number) => noteWork("change:" + seq);
export const isChange = (ref: string) => /^change:\d+$/.test(ref);
export const changeAsks = (seq: number) => "/brain/change/" + seq;
export const changeOf = (address: string) => Number(queryOf(address).get("change")) || undefined;

// The pages something opens beside.
const besides = ["/", "/board", "/pulls", "/tasks", "/schedules", "/settings/performance", brainHome];

const fromsOf = (all: URLSearchParams) => all.getAll("of");

// placed is an address with a work open and, behind it, what closing goes back to. While something is over the work the
// user was reviewing, review has its id in place of 1, so that going back to it goes on with the review.
function placed(address: string, id: string, behind: string[]): string {
  const all = queryOf(address);
  const reviewed = all.get("review") === "1" ? all.get("work") : all.get("review");
  for (const k of ["of", "review", "tab", "change"]) all.delete(k);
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

// noteIn is the note an address has open, also under the work opened from it.
export function noteIn(address: string): string | undefined {
  const all = queryOf(address);
  const open = [all.get("work") ?? "", ...fromsOf(all)].find(isNote);
  return open && noteRef(open);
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

// folded is the same address with none of the changes of the note open.
export function folded(address: string): string {
  const all = queryOf(address);
  all.delete("change");
  return address.split("?")[0] + "?" + written(all);
}
