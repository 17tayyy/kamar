import { isRow, nameOf, type DayText, type HistoryHead, type HistoryRow, type Kind } from "~/data/history";
import { locale, t, tn } from "~/i18n";
import { plain as unmarked } from "~/work/fold";
import { shortRepo } from "~/work/format";

// How the rows of a day go together, and what they add up to.

const isIn = (r: HistoryRow) => r.kind === "production" || r.kind === "to_release" || r.kind === "merged";
const isWork = (r: HistoryRow) => (r.type === "work" || (r.type === "pull" && !r.bot)) && r.kind !== "cancelled";
const isReport = (r: HistoryRow) => r.kind === "report";
const isQuiet = (r: HistoryRow) => r.type === "bots" || r.type === "brain" || r.type === "flaky" || r.type === "guard";

export const projectOf = (r: HistoryRow) => r.project || shortRepo(r.repo || "");

// Sum is what some rows add up to, counted as kamar counts a day.
export interface Sum extends Omit<HistoryHead, "day"> {
  merged: number;
  reports: number;
  reviews: number;
  versions: string[];
  worked: number;
  additions: number;
  deletions: number;
  unpriced: number;
}

export function sumOf(rows: HistoryRow[]): Sum {
  const sum: Sum = { works: 0, alone: 0, failed: 0, merged: 0, reports: 0, reviews: 0, versions: [], worked: 0, additions: 0, deletions: 0, unpriced: 0 };
  for (const r of rows) {
    if (r.type === "release") sum.versions.push(r.title);
    if (r.type === "review") sum.reviews++;
    if (r.type === "page") sum.reports++;
    if (!isWork(r)) continue;
    sum.works++;
    if (isIn(r)) sum.merged++;
    if (isReport(r)) sum.reports++;
    if (r.alone) sum.alone++;
    if (r.kind === "failed") sum.failed++;
    sum.worked += r.worked || 0;
    sum.additions += r.additions || 0;
    sum.deletions += r.deletions || 0;
    if (r.cost_usd !== undefined) sum.cost_usd = (sum.cost_usd ?? 0) + r.cost_usd;
    else if (r.type === "work") sum.unpriced++;
  }
  return sum;
}

// Band is some rows under a heading: those of a topic or a project, or those of one kind.
export interface Band {
  key: string;
  is: "works" | "reports" | "reviews" | "versions" | "auto" | "failed" | "merged";
  name: string;
  project?: string;
  rows: HistoryRow[];
}

const kinds: Kind[] = ["production", "to_release", "merged", "done", "report", "cancelled", "failed"];

// kindsOf is how many of some rows ended in each way, when it is in more than one.
export function kindsOf(rows: HistoryRow[]): [Kind, number][] {
  const all = kinds.map((kind): [Kind, number] => [kind, rows.filter((r) => r.kind === kind).length]).filter(([, n]) => n > 0);
  return all.length > 1 ? all : [];
}

const byProject = (rows: HistoryRow[]): Band[] => {
  const all = new Map<string, HistoryRow[]>();
  for (const r of rows) all.set(projectOf(r), [...(all.get(projectOf(r)) ?? []), r]);
  return [...all].map(([name, its]) => ({ key: "project:" + name, is: "works" as const, name, project: name, rows: its })).sort((x, y) => y.rows.length - x.rows.length);
};

const time = (r: HistoryRow) => Date.parse(r.at);
const late = (r: HistoryRow) => (r.kind === "failed" ? 0 : 1);
// asItWent puts first what did not work out, and then goes as the day did.
const asItWent = (rows: HistoryRow[]) => [...rows].sort((x, y) => late(x) - late(y) || time(x) - time(y));

const other = (rows: HistoryRow[]): Band[] => [
  { key: "reviews", is: "reviews", name: t("history.band.reviews"), rows: rows.filter((r) => r.type === "review") },
  { key: "versions", is: "versions", name: t("history.band.versions"), rows: rows.filter((r) => r.type === "release") },
  { key: "auto", is: "auto", name: t("history.band.auto"), rows: rows.filter(isQuiet) },
];
const reports = (rows: HistoryRow[]): Band => ({ key: "reports", is: "reports", name: t("history.band.reports"), rows: rows.filter(isReport) });
const drawn = (all: Band[]) => all.filter((b) => b.rows.length).map((b) => ({ ...b, rows: asItWent(b.rows) }));

// bandsOf are those of a day: its reports, its works by what they were about, or by project where nobody wrote it, and
// what else happened.
export function bandsOf(rows: HistoryRow[], topics: DayText["topics"] = []): Band[] {
  const works = new Map(rows.filter((r) => r.kind && !isQuiet(r) && !isReport(r)).map((r) => [r.key, r]));
  const told = topics.map((topic): Band => {
    const its = topic.rows.flatMap((key) => works.get(key) ?? []);
    its.forEach((r) => works.delete(r.key));
    const project = its[0] && projectOf(its[0]);
    // Two projects may have a topic of the same name.
    return { key: `topic:${project}:${topic.name}`, is: "works", name: topic.name, project, rows: its };
  });
  return drawn([reports(rows), ...told, ...byProject([...works.values()]), ...other(rows)]);
}

// awayBandsOf are those of what ended while the user was away: by how it ended, as they have not seen it.
export function awayBandsOf(rows: HistoryRow[]): Band[] {
  const works = rows.filter((r) => r.kind && !isQuiet(r) && !isReport(r));
  return drawn([
    { key: "failed", is: "failed", name: t("history.filter.failed"), rows: works.filter((r) => r.kind === "failed") },
    { key: "merged", is: "merged", name: t("history.band.merged"), rows: works.filter(isIn) },
    reports(rows),
    ...byProject(works.filter((r) => !isIn(r) && r.kind !== "failed")),
    ...other(rows),
  ]);
}

// Quiet is what the brain or a guard did several times, together, or the pull requests of robots.
export interface Quiet {
  key: string;
  rows: HistoryRow[];
}

export function quietOf(rows: HistoryRow[]): Quiet[] {
  const all = new Map<string, HistoryRow[]>();
  for (const r of rows) {
    const key = r.type === "bots" ? r.key : r.type === "guard" ? `guard:${r.guard}:${projectOf(r)}` : r.type;
    all.set(key, [...(all.get(key) ?? []), r]);
  }
  return [...all].map(([key, its]) => ({ key, rows: its }));
}

// shotsOf are the captures of a day: the first of each band, and then more of them, up to most.
export function shotsOf(bands: Band[], most: number): HistoryRow[] {
  const seen = bands.map((b) => b.rows.filter((r) => r.image));
  const out: HistoryRow[] = [];
  for (let n = 0; out.length < most && seen.some((s) => s.length > n); n++) out.push(...seen.flatMap((s) => s[n] ?? []));
  return out.slice(0, most);
}

export const isShut = (unfolded: string[], where: string, band: Band) => unfolded.includes(shutOf(where, band));
export const shutOf = (where: string, band: Band) => `shut:${where}:${band.key}`;
export const foldOf = (where: string, q: Quiet) => (q.rows[0].type === "bots" ? q.key : `${where}:${q.key}`);

// opensIn says whether what is open is among these rows, which are unfolded for it.
export const opensIn = (rows: HistoryRow[], id: string) => rows.some((r) => isRow(r, id));

// inOrder are the rows of some bands one after another, as they are drawn. What is folded is passed over.
export function inOrder(where: string, bands: Band[], unfolded: string[], id: string): HistoryRow[] {
  return bands.flatMap((b) => {
    if (isShut(unfolded, where, b)) return [];
    if (b.is !== "auto") return b.rows;
    return quietOf(b.rows).flatMap((q) => {
      const its = q.rows.flatMap((r) => r.pulls ?? [r]);
      return (q.rows.length === 1 && !q.rows[0].pulls) || unfolded.includes(foldOf(where, q)) || opensIn(its, id) ? its : [];
    });
  });
}

const list = new Intl.ListFormat(locale, { type: "conjunction" });

// plainText says some rows in a sentence or two, where nobody wrote of them.
export function plainText(rows: HistoryRow[]): string {
  const works = rows.filter(isWork);
  const went = byProject(works.filter(isIn));
  const failed = works.filter((r) => r.kind === "failed");
  const n = went.reduce((all, b) => all + b.rows.length, 0);
  const where = went.length > 1 ? list.format(went.map((b) => t("history.says.in", { n: b.rows.length, project: b.name }))) : went[0]?.name;
  return [
    n > 0 && tn(went.length > 1 ? "history.says.each" : "history.says.one", n, { where }),
    failed.length === 1 && t("history.says.failed", { title: unmarked(nameOf(failed[0])) }),
    failed.length > 1 && t("history.says.failedMany", { n: failed.length }),
    works.length > 0 && !failed.length && t("history.says.fine"),
  ]
    .filter(Boolean)
    .join(" ");
}
