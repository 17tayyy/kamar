import { isRow, type HistoryRow } from "./history";

// The performance page as GET /performance answers it. internal/api/performance.go says what each field is.
export interface Performance {
  // week is the one shown, now that of today, and first the earliest with something, each by its Monday.
  week: string;
  now: string;
  first: string;
  repo?: string;
  // weeks are the eight of the charts, the oldest first, and before the one before that shown.
  weeks: Week[];
  before: Week;
  alone_off?: boolean;
  by?: "project" | "repo";
  rows: ShareRow[];
  cost: { usd?: number; works: number; median_usd?: number; parts: { part: CostPart; usd: number }[]; reads?: number; reads_usd?: number };
  top: HistoryRow[];
  // slow is what kept works from going without the user, the row with most first, each with all its works. An answer kept
  // from before kamar gave it has none.
  slow?: SlowRow[];
}

// The rows of what slows kamar down: another round, the user stepping in, pull requests that did not go in alone and what
// did not make it.
export const slowNames = ["rounds", "user", "pulls", "failed"] as const;
export type SlowName = (typeof slowNames)[number];

export interface SlowRow {
  row: SlowName;
  works: SlowWork[];
}

export type Cause = "review" | "minors" | "checks" | "proofs" | "ci" | "base" | "cut";
export type Way = "answered" | "after" | "resumed" | "said";

export interface SlowWork extends HistoryRow {
  causes?: { of: Cause; n: number }[];
  ways?: { of: Way; n: number }[];
  said?: string;
  // lacked is what its pull request lacked as it merged: with no code, nothing. None when kamar did not keep it.
  lacked?: { code: string; detail?: string };
  why_code?: string;
}

export interface Share {
  n: number;
  of: number;
}

interface Shares {
  untouched: Share;
  first: Share;
  alone: Share;
  cost_usd?: number;
}

export type Stretch = "queue" | "work" | "enter" | "release";
export type CostPart = "build" | "review" | "try" | "fix" | "checks" | "pull" | "asked" | "learn";

export interface Week extends Shares {
  week: string;
  lead: { n: number; seconds?: number; stretch?: Stretch; stretch_seconds?: number };
}

export interface ShareRow extends Shares {
  name?: string;
  gone?: boolean;
  off?: boolean;
}

// Under so many works a share says little: it is told as "3 of 4", with no goal.
export const few = 5;

export const percent = (s: Share) => Math.round((s.n / s.of) * 100);

export const measures = ["untouched", "first", "alone", "lead"] as const;
export type Measure = (typeof measures)[number];

// The goals, in percent, and in hours for what an issue takes to production, where less is better.
export const goals: Record<Measure, number> = { untouched: 85, first: 70, alone: 80, lead: 24 };

// Figure is a measure of a week as its tile and its line show it: value is in the unit of its goal, and none when the week
// has nothing of it.
export interface Figure {
  value?: number;
  n: number;
  of: number;
  small: boolean;
  met: boolean;
}

export function figureOf(w: Week, m: Measure): Figure {
  if (m === "lead") {
    const { n, seconds = 0 } = w.lead;
    const value = n ? seconds / 3600 : undefined;
    return { value, n, of: n, small: n > 0 && n < few, met: value !== undefined && n >= few && Math.round(value) <= goals.lead };
  }
  const s = w[m];
  const value = s.of ? percent(s) : undefined;
  return { value, ...s, small: s.of > 0 && s.of < few, met: value !== undefined && s.of >= few && value >= goals[m] };
}

const path = "/settings/performance";
const queryOf = (address: string) => new URLSearchParams(address.split("?")[1] ?? "");

// View is what the address says of the page: its week, its repository and the row of what slows it down that is unfolded.
export interface View {
  week?: string;
  repo?: string;
  slow?: SlowName;
}

const slowIn = (name: string | null) => slowNames.find((n) => n === name);

export function viewOf(address: string): View {
  const all = queryOf(address);
  const [week, repo] = [all.get("week") || "", all.get("repo")];
  const slow = slowIn(all.get("slow"));
  return { ...(/^\d{4}-\d{2}-\d{2}$/.test(week) && { week }), ...(repo && { repo }), ...(slow && { slow }) };
}

// fromOf is the row of what slows it down the open work was opened from; none for the costliest.
export const fromOf = (address: string) => slowIn(queryOf(address).get("in"));

export function performanceAddress({ week, repo, slow }: View = {}, work?: string, from?: SlowName) {
  const all = new URLSearchParams(Object.entries({ week, repo, slow, work, in: work && from }).filter(([, v]) => v) as [string, string][]);
  const text = all.toString().replaceAll("%2F", "/").replaceAll("%3A", ":");
  return path + (text && "?" + text);
}

export function performancePath(address: string, project: string) {
  const { week, repo } = viewOf(address);
  const all = new URLSearchParams({ ...(week && { week }), ...(project && repo && { repo }), ...(project && { project }) }).toString();
  return "/performance" + (all && "?" + all);
}

// performanceLeft is where the page goes as another project is chosen: a repository only filters within its own.
export function performanceLeft(address: string) {
  const { repo, ...view } = viewOf(address);
  return repo && performanceAddress(view, queryOf(address).get("work") || undefined, fromOf(address));
}

// followed is the list the open work goes on in: the one it was opened from or, when that no longer has it, the first that
// does. from is none for the costliest.
export function followed(data: Performance, address: string): { from?: SlowName; rows: HistoryRow[] } {
  const work = queryOf(address).get("work") || "";
  const lists = [fromOf(address), undefined, viewOf(address).slow, ...slowNames].map((from) => ({
    from,
    rows: from ? (data.slow?.find((r) => r.row === from)?.works ?? []) : data.top,
  }));
  return lists.find((l) => l.rows.some((r) => isRow(r, work))) ?? lists[0];
}

// mondayOf is the Monday of the week of a day, or none for one that no month has.
export function mondayOf(date: string) {
  const day = new Date(date + "T00:00:00Z");
  if (Number.isNaN(day.getTime())) return undefined;
  day.setUTCDate(day.getUTCDate() - ((day.getUTCDay() + 6) % 7));
  return day.toISOString().slice(0, 10);
}

// weekFrom is the Monday so many weeks after another.
export function weekFrom(week: string, weeks: number) {
  const day = new Date(week + "T00:00:00Z");
  day.setUTCDate(day.getUTCDate() + 7 * weeks);
  return day.toISOString().slice(0, 10);
}

const tabOf = (address: string) => (address.split("?")[0] === path && !queryOf(address).get("work") ? queryOf(address).get("tab") : null);

// performanceMoved is where the tabs of the page of before open: their name is also that of a tab of what opens beside.
export const performanceMoved = (address: string) => (["summary", "weeks", "tasks"].includes(tabOf(address) ?? "") ? performanceAddress(viewOf(address)) : undefined);

// How the notes of the brain serve is a tab of the page of before, and lists of the page of the brain in the new app.
export const notesAddress = path + "?tab=notes";
export const isNotes = (address: string) => tabOf(address) === "notes";
