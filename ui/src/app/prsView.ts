import { useRef, useSyncExternalStore } from "react";
import { again, useData } from "~/data/api";
import type { HistoryRow, Kind } from "~/data/history";
import { aliasOf, idOf, isRow, prsAddress, prsOf, prsPath, type PrFilter, type PrRow, type Prs } from "~/data/prs";
import { t, type Key } from "~/i18n";
import { turnText } from "~/work/pull";
import type { Place } from "./beside";
import { copyAddress, onGitHub, type Action } from "./boardActions";
import { hold, landFrom } from "./land";
import { shortOf } from "./short";
import { pullStanding, standingOfKind, type Standing } from "./StateIcon";
import { goesInOf, undoneOf } from "./workActions";

// The list of all the pull requests has more of those that ended as the user goes down it: how many were asked for, twice as
// many each time, and of which filter. filtering says that a phone shows how to narrow it.
interface View {
  of: string;
  rows: number;
  filtering: boolean;
}

// first is how many the server gives unless it is asked for more.
const first = 60;

let view: View = { of: "", rows: first, filtering: false };
const watchers = new Set<() => void>();
function set(next: Partial<View>) {
  view = { ...view, ...next };
  watchers.forEach((w) => w());
}
const watch = (w: () => void) => {
  watchers.add(w);
  return () => void watchers.delete(w);
};
const useView = () => useSyncExternalStore(watch, () => view);
export const useFiltering = () => useView().filtering;
export const showFiltering = (filtering: boolean) => set({ filtering });

export interface AllPulls {
  filter: PrFilter;
  data?: Prs;
  // failed is why what was asked for did not come, and bringing how the ones before are.
  failed?: { why: string; retry: () => void };
  bringing: "" | "loading" | "failed";
  load: () => void;
}

// useAllPulls are the pull requests an address asks for, if it does. While others come, those there were stay.
export function useAllPulls(address: string, project: string): AllPulls | undefined {
  const { of, rows } = useView();
  const filter = prsOf(address);
  const key = filter ? prsPath(filter, project) : "";
  const path = filter ? (of === key && rows > first ? prsPath(filter, project, rows) : key) : null;
  const { data, error } = useData<Prs>(path);
  const last = useRef<{ key: string; data?: Prs }>({ key: "" });
  if (data) last.current = { key, data };
  if (!filter) return undefined;
  const more = !data && last.current.key === key;
  const retry = () => again(path!);
  return {
    filter,
    data: data ?? (error && !more ? undefined : last.current.data),
    failed: error && !data && !more ? { why: error, retry } : undefined,
    bringing: !more ? "" : error ? "failed" : "loading",
    load: () => (more ? error && retry() : data && set({ of: key, rows: (of === key ? rows : first) * 2 })),
  };
}

export const lower = (s: string) => s.charAt(0).toLowerCase() + s.slice(1);

// missOf is what a pull request lacks to be merged on its own, in words.
export function missOf({ code, detail = "" }: { code: string; detail?: string }): string {
  if (code === "checks" || code === "brief" || (code === "review" && detail)) return t(`inbox.am.no.${code}.${detail}` as Key);
  const [lines, max = ""] = detail.split("/");
  return code === "size" ? t("inbox.am.no.size", { lines, max }) : t(`inbox.am.no.${code}` as Key, { path: detail, state: detail });
}

// lineOf is what is always said under a title: where one that is open is, or that one that merged is undone. A phone has no
// room for what it does, as in the rest of the history.
export function lineOf(r: PrRow, phone = false): string {
  if (r.state === "merged") return undoneOf(r);
  if (r.state === "closed") return "";
  if (r.task_state === "queued") return t("prs.queued");
  if (r.task_state === "waiting") return t("prs.asks");
  if (r.task_state === "stopping") return t("prs.stopping");
  if (r.task_state) return [t(`board.doing.${r.phase || "setup"}`), r.round && t("prs.round", { n: r.round })].filter(Boolean).join(" · ");
  // That what the user asked of one is off comes before its turn.
  if (r.waits_turn) return [goesInOf({ stayed: r.stayed }), turnText(r.waits_turn, true)].filter(Boolean).join(" · ");
  // What went wrong is said before it, and once.
  const said = !!failsOf(r) && (r.stopped || ["checks", "gates"].includes(r.misses?.code ?? ""));
  const misses = r.misses && t("prs.notAlone", { why: lower(missOf(r.misses)) });
  const says = goesInOf(r) || (said ? "" : misses || (!phone && r.summary) || (r.reverts && t("prs.undoes", { n: r.reverts })));
  // Those of kamar are drafts until they go in.
  return [r.state === "draft" && !r.task && !r.mine && t("prs.draft"), says].filter(Boolean).join(" · ");
}

// failsOf is what went wrong with an open one, when something did.
export function failsOf(r: PrRow): string {
  if (r.state === "merged" || r.state === "closed" || r.task_state) return "";
  if (r.stopped === "cancelled") return t("prs.cancelled");
  if (r.stopped) return r.why ? t("prs.failed", { why: lower(shortOf(r.why, null).says) }) : t("prs.failedOnly");
  if (r.red) return t("prs.red");
  return r.checks && r.checks.passed < r.checks.of ? t("prs.checksOf", { n: r.checks.passed, of: r.checks.of }) : "";
}

const kindOf = (r: PrRow): Kind | undefined => {
  if (r.state === "merged") return r.ships === "production" ? "production" : r.ships === "pending" ? "to_release" : "merged";
  return r.state === "closed" ? "cancelled" : undefined;
};

// historyRowOf is a pull request as a row of the history has it.
export const historyRowOf = (r: PrRow): HistoryRow => ({
  key: "pull:" + r.pull,
  type: r.task ? "work" : "pull",
  task: r.task,
  title: r.title,
  short: r.short,
  repo: r.repo,
  project: r.project,
  kind: kindOf(r),
  at: r.at ?? "",
  alone: r.alone,
  rounds: r.rounds,
  worked: r.worked,
  cost_usd: r.cost_usd,
  additions: r.additions,
  deletions: r.deletions,
  pull: r.pull,
  url: r.url,
  author: r.author,
  mine: r.mine || !!r.task,
  bot: r.robot,
  gist: r.state === "merged" || r.state === "closed" ? r.summary || (r.reverts && t("prs.undoes", { n: r.reverts })) || "" : undefined,
});

// stateName is how a pull request stands, in a word.
export function stateName(r: PrRow): string {
  const kind = kindOf(r);
  return kind ? t(`history.kind.${kind}`) : t(r.state === "draft" ? "prs.draft" : "prs.isOpen");
}

export function standingOfRow(r: PrRow): Standing {
  if (r.task_state === "queued") return { state: "queued", place: "running" };
  if (r.task_state === "waiting") return { state: "asks", place: "waiting" };
  if (r.task_state) return { state: "running", place: "running", phase: r.phase || "setup" };
  if (r.state === "merged") return standingOfKind(kindOf(r)!);
  return r.state === "closed" ? { state: "cancelled", place: "done" } : pullStanding({ state: r.state ?? "open", task: r.task, reverts: r.reverts, own: r.mine });
}

// actionsOfRow are what the menu of a row has: only what can be done.
export function actionsOfRow(r: PrRow): Action[] {
  const out: Action[] = [];
  if ((r.state === "open" || r.state === "draft") && !r.task_state && (!r.auto || r.waits_turn))
    out.push({
      does: "merge",
      label: r.auto ? "prs.turn.next" : "detail.merge",
      run: () =>
        landFrom({
          pull: r.pull,
          title: r.title,
          sha: r.head_sha,
          high: r.risk === "high",
          unsure: r.red || (!!r.checks && r.checks.passed < r.checks.of),
          pending: r.pending,
          turn: r.waits_turn,
        }),
    });
  if (r.auto && !r.task_state) out.push({ does: "hold", label: "prs.hold", run: () => hold({ pull: r.pull, title: r.title }) });
  if (r.url) out.push(onGitHub(r.url));
  out.push({ does: "link", label: "board.menu.link", run: () => copyAddress(prsAddress({}, { work: idOf(r) })) });
  return out;
}

// robotsFold is noted while the open ones of robots are unfolded.
export const robotsFold = "pulls:robots";

// openOf are the open ones, those of robots apart, which go in one line when they are several.
export function openOf(data: Prs): { own: PrRow[]; robots: PrRow[] } {
  const robots = data.open.filter((r) => r.robot && !r.task && !r.reverts);
  return robots.length > 1 ? { own: data.open.filter((r) => !robots.includes(r)), robots } : { own: data.open, robots: [] };
}

export const shutOfDay = (day: string) => "shut:pulls:" + day;

// inList are the pull requests in the order they are seen, but for those folded.
export function inList(data: Prs, unfolded: string[], id: string): PrRow[] {
  const { own, robots } = openOf(data);
  const some = (rows: PrRow[]) => rows.some((r) => isRow(r, id));
  const open = [...own, ...(unfolded.includes(robotsFold) || some(robots) ? robots : [])];
  const groups = [{ day: "open", rows: open }, ...data.days];
  return groups.flatMap((g) => (unfolded.includes(shutOfDay(g.day)) && !some(g.rows) ? [] : g.rows));
}

export const placeOfPull = (r: PrRow): Place => ({
  id: idOf(r),
  alias: aliasOf(r),
  title: r.short || r.title,
  project: r.project,
  standing: standingOfRow(r),
  where: stateName(r),
  actions: () => actionsOfRow(r),
});
