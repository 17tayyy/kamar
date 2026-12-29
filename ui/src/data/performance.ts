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
  // steps is how many seconds each step was at a work, on average over those kamar kept it of. None when there are none.
  steps?: { works: number } & Record<Step, number>;
  top: HistoryRow[];
  // slow is what kept works from going without the user, the row with most first, each with all its works. An answer kept
  // from before kamar gave it has none.
  slow?: SlowRow[];
  // agents are what each of kamar's agents did in the week. An answer kept from before kamar gave them has none.
  agents?: AgentRow[];
}

// The agents a work goes through, in their order, and the one that sums up the pull requests, which only the week of today
// has.
export const agentNames = ["plan", "task", "trial", "reviewer", "learn", "notes", "briefs"] as const;
export type AgentName = (typeof agentNames)[number];

// Did is what an agent did, by its counts. internal/api/performanceagents.go says what each is.
export type DidWhat =
  | ("ready" | "waited" | "invalid")
  | ("rounds" | "extra")
  | ("tried" | "not_run")
  | ("reviewed" | "approved" | "minors" | "sent_back" | "no_verdict")
  | ("described" | "asked" | "proposed" | "nothing")
  | ("kept" | "dropped" | "waiting")
  | ("open" | "fresh" | "overlap");
export type Did = Partial<Record<DidWhat, number>>;

export interface AgentRow {
  agent: AgentName;
  works: number;
  did: Did;
  cost_usd?: number;
  model: string;
  effort: string;
  latest: AgentWork[];
}

export interface AgentWork extends HistoryRow {
  did?: Did;
  brief?: "fresh" | "stale" | "failed" | "none" | "ask";
  mine?: boolean;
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

// The steps of a work, in their order.
export const steps = ["prepare", "build", "check", "try", "review"] as const;
export type Step = (typeof steps)[number];

export type Stretch = "queue" | "work" | "enter" | "release";
export type CostPart = "build" | "review" | "try" | "fix" | "checks" | "pull" | "asked" | "learn";

export interface Week extends Shares {
  week: string;
  // median_usd is what the one in the middle cost of the priced works, those kamar knows the cost of.
  median_usd?: number;
  priced?: number;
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

export const measures = ["untouched", "first", "alone", "lead", "cost"] as const;
export type Measure = (typeof measures)[number];

// The goals, in percent, and in hours for what an issue takes to production, where less is better, as in what a work costs,
// which has none.
export const goals: Partial<Record<Measure, number>> & Record<"untouched" | "first" | "alone" | "lead", number> = { untouched: 85, first: 70, alone: 80, lead: 24 };
const lessIsBetter = (m: Measure) => m === "lead" || m === "cost";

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
  if (m === "cost") {
    const n = w.median_usd === undefined ? 0 : (w.priced ?? 0);
    return { value: w.median_usd, n, of: n, small: n > 0 && n < few, met: false };
  }
  if (m === "lead") {
    const { n, seconds = 0 } = w.lead;
    const value = n ? seconds / 3600 : undefined;
    return { value, n, of: n, small: n > 0 && n < few, met: value !== undefined && n >= few && Math.round(value) <= goals.lead };
  }
  const s = w[m];
  const value = s.of ? percent(s) : undefined;
  return { value, ...s, small: s.of > 0 && s.of < few, met: value !== undefined && s.of >= few && value >= goals[m] };
}

// rounded is a number as it is written with so many decimals: one in the middle, as 1.005, goes up whatever it is in binary.
const rounded = (n: number, decimals = 0) => Math.round(+(n * 10 ** decimals).toPrecision(12)) / 10 ** decimals;

// shownOf is a value as the page says it: a cost to the cent, and what an issue takes in minutes, in hours or, from three days
// on, in tenths of a day. A share comes rounded.
function shownOf(value: number, m: Measure) {
  if (m === "cost") return rounded(value, 2);
  if (m !== "lead") return value;
  return value < 1 ? rounded(value * 60) / 60 : value < 72 ? rounded(value) : rounded(value / 24, 1) * 24;
}

// changeOf is what a measure changed since the week before, and whether for the better: none when either week has few works. It
// goes by what is shown of both, so that it is what the user would take away.
export function changeOf(now: Figure, was: Figure, m: Measure): { by: number; better: boolean } | undefined {
  if (now.value === undefined || was.value === undefined || now.small || was.small) return undefined;
  const by = shownOf(now.value, m) - shownOf(was.value, m);
  return { by, better: lessIsBetter(m) ? by < 0 : by > 0 };
}

const path = "/settings/performance";
const queryOf = (address: string) => new URLSearchParams(address.split("?")[1] ?? "");

// View is what the address says of the page: its week, its repository, and the row of what slows it down and the agent that
// are unfolded.
export interface View {
  week?: string;
  repo?: string;
  slow?: SlowName;
  agent?: AgentName;
}

// From is the list a work was opened from: a row of what slows it down or the last ones of an agent.
export type From = SlowName | AgentName;

const slowIn = (name: string | null) => slowNames.find((n) => n === name);
export const agentIn = (name: string | null) => agentNames.find((n) => n === name);
export const isAgent = (from: From): from is AgentName => !!agentIn(from);

export function viewOf(address: string): View {
  const all = queryOf(address);
  const [week, repo] = [all.get("week") || "", all.get("repo")];
  const slow = slowIn(all.get("slow"));
  const agent = agentIn(all.get("agent"));
  return { ...(/^\d{4}-\d{2}-\d{2}$/.test(week) && { week }), ...(repo && { repo }), ...(slow && { slow }), ...(agent && { agent }) };
}

// fromOf is the list the open work was opened from; none for the costliest.
export function fromOf(address: string): From | undefined {
  const name = queryOf(address).get("in");
  return slowIn(name) ?? agentIn(name);
}

export function performanceAddress({ week, repo, slow, agent }: View = {}, work?: string, from?: From) {
  const all = new URLSearchParams(Object.entries({ week, repo, slow, agent, work, in: work && from }).filter(([, v]) => v) as [string, string][]);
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
export function followed(data: Performance, address: string): { from?: From; rows: HistoryRow[] } {
  const work = queryOf(address).get("work") || "";
  const { slow, agent } = viewOf(address);
  const rowsOf = (from: From): HistoryRow[] => (isAgent(from) ? data.agents?.find((a) => a.agent === from)?.latest : data.slow?.find((r) => r.row === from)?.works) ?? [];
  const lists = [fromOf(address), undefined, slow, agent, ...slowNames, ...agentNames].map((from) => ({ from, rows: from ? rowsOf(from) : data.top }));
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
