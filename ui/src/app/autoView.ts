import { toast } from "~/components/Toast";
import { act, undoable } from "~/data/act";
import { api } from "~/data/api";
import {
  autoAddress,
  idOf,
  isAuto,
  itemsOf,
  ofProject,
  onAuto,
  type Auto,
  type AutoGuard,
  type AutoItem,
  type AutoRun,
  type AutoSchedule,
  type Bar,
  type Moment,
} from "~/data/auto";
import { pullWork } from "~/data/whole";
import { retryAlert, type ScheduleRun } from "~/data/work";
import { locale, t, tn } from "~/i18n";
import { navigate, query } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { whyWords } from "~/work/format";
import { whenText } from "~/work/schedules";
import { isPlace, type Around, type Beside, type Place } from "./beside";
import type { Action } from "./boardActions";

// A day comes as a date alone, which is the same one wherever it is read.
export const dateOf = (day: string) => new Date(day + "T00:00:00Z");
const weekday = new Intl.DateTimeFormat(locale, { weekday: "short", timeZone: "UTC" });
// shortDay is a day of these weeks, "Mon 28" in every language.
export const shortDay = (day: string) => `${weekday.format(dateOf(day))} ${Number(day.slice(8))}`;
const far = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });

export const hourOf = (m: Pick<Moment, "hour">) => m.hour.replace(/^0(?=\d)/, "");

// dayText is a moment by its day, by which one is today for kamar, and its hour.
export function dayText(m: Moment, today: string): string {
  const days = Math.round((dateOf(m.day).getTime() - dateOf(today).getTime()) / 86_400_000);
  const day =
    days === 0 ? t("auto.today") : days === 1 ? t("auto.tomorrow") : days === -1 ? t("auto.yesterday") : Math.abs(days) < 14 ? shortDay(m.day) : far.format(dateOf(m.day));
  return `${day}, ${hourOf(m)}`;
}

// whenSays is when a scheduled task comes due, or what sets a guard off.
export function whenSays(item: { is: "schedule"; of: Pick<AutoSchedule, "when"> } | { is: "watch"; of: Pick<AutoGuard, "kind" | "source" | "days"> }): string {
  if (item.is === "schedule") {
    const { when } = item.of;
    return whenText({ ...when, at: when.at && hourOf({ hour: when.at }) });
  }
  const { kind, source, days } = item.of;
  if (kind === "errors") return source ? t("auto.when.errors", { source }) : t("auto.when.errors.none");
  return kind === "stale_pulls" ? tn("auto.when.stale_pulls", days || 3) : t("auto.when.ci");
}

export function doesSays(g: Pick<AutoGuard, "kind" | "start">): string {
  if (g.kind === "stale_pulls") return t("auto.does.stale_pulls");
  return t(`auto.does.${g.kind}${g.start === "notify" ? ".notify" : ""}` as const);
}

// runSays is how a time went, in words.
export function runSays({ says, ...r }: AutoRun): string {
  const title = says && unmarked(says);
  switch (r.how) {
    case "report":
      return title || t("auto.how.report");
    case "pull":
      return t(r.merged ? "auto.how.merged" : "auto.how.pull", { title: title || "" });
    case "closed":
      return t("auto.how.closed", { title: title || "" });
    case "told":
      return title ? t("auto.how.told.what", { what: title }) : t("auto.how.told");
    case "flaky":
      return title ? t("auto.how.flaky.what", { what: title }) : t("auto.how.flaky");
    case "failed": {
      // Its work has the whole reason, with the error as it was.
      const why = whyWords(r.why);
      return why ? t("auto.how.failed.why", { why }) : t("auto.how.failed");
    }
  }
  return t(`auto.how.${r.how}`);
}

// aboutSays is what a time of a guard is about, when how it went does not say it.
export function aboutSays(r: AutoRun): string {
  if (!r.subject || r.how === "told" || r.how === "flaky") return "";
  const what = unmarked(r.subject);
  return r.errors ? t("auto.errors", { what, n: r.errors - 1 }) : what;
}

export const barColor: Record<Bar, string> = {
  good: "bg-app-chart-green",
  // Darker than app-track, which is not seen over a row that is open.
  nothing: "bg-app-mut/40",
  flaky: "bg-app-on-dim",
  going: "bg-app-on",
  bad: "bg-app-chart-red",
};

export const shownBars = 12;

// barsSay is how many of the last times went each way.
export function barsSay(runs: AutoRun[]): string {
  const last = runs.slice(0, shownBars);
  const of = (["good", "nothing", "flaky", "going", "bad"] as const).flatMap((bar) => {
    const n = last.filter((r) => r.bar === bar).length;
    return n ? tn(`auto.bar.${bar}`, n) : [];
  });
  return [tn("auto.bars", last.length), ...of].join("\n");
}

// opens is what pressing a time opens: its work, or an address elsewhere; nothing when it has neither.
export function opens(r: AutoRun): { work: string } | { url: string } | undefined {
  if (r.task) return { work: r.task };
  if (r.pull) return { work: pullWork(r.pull) };
  return r.url ? { url: r.url } : undefined;
}

export const pathOf = (item: AutoItem) => `/${item.is === "schedule" ? "schedules" : "guards"}/${item.of.id}`;

export function switchOn(item: AutoItem, on: boolean) {
  return act(() => api(pathOf(item) + "/switch", { on }), {
    change: onAuto(item, (x) => ({ ...x, on, ...("text" in x ? { next: on ? x.next : undefined } : { stopped: undefined, problem: undefined }) }) as AutoItem["of"]),
  });
}

const running = new Set<string>();

// runNow does a scheduled task now, and says what came of it. Pressed twice, it is done once.
export async function runNow(s: AutoSchedule) {
  if (running.has(s.id)) return;
  running.add(s.id);
  let run: ScheduleRun | undefined;
  const ran = await act(async () => {
    run = (await api<{ run: ScheduleRun }>(`/schedules/${s.id}/run`, {})).run;
  });
  running.delete(s.id);
  if (!ran || !run) return;
  const { task } = run;
  if (task) toast(t(run.start === "ask" ? "auto.ran.asks" : "auto.ran"), { sub: s.name, ms: 5_000, open: () => navigate(autoAddress({ work: task, of: "schedule:" + s.id })) });
  else toast(t(run.skipped?.startsWith("its task before") ? "auto.ran.overlap" : "auto.ran.none"), { sub: s.name, kind: "info", ms: 5_000 });
}

export function retry(g: AutoGuard) {
  return act(() => retryAlert(g.stopped!.key), {
    says: t("alert.retried", { name: g.name }),
    change: onAuto({ is: "watch", of: g }, (x) => ({ ...x, stopped: undefined }) as AutoGuard),
  });
}

function remove(item: AutoItem) {
  const id = idOf(item);
  if (query("work") === id || query("of") === id) navigate(autoAddress(), true);
  undoable(t("auto.deleted", { name: item.of.name }), () => api(pathOf(item) + "/delete", {}), { change: onAuto(item, () => undefined) });
}

// actionsOfAuto are what the menu of one has: only what can be done.
export function actionsOfAuto(item: AutoItem): Action[] {
  const out: Action[] = [{ does: "open", label: "board.menu.open", run: () => navigate(autoAddress({ work: idOf(item) })) }];
  if (item.is === "schedule" && !item.of.busy) out.push({ does: "start", label: "auto.run", run: () => runNow(item.of) });
  out.push(item.of.on ? { does: "off", label: "auto.menu.off", run: () => switchOn(item, false) } : { does: "on", label: "auto.menu.on", run: () => switchOn(item, true) }, {
    does: "delete",
    label: "auto.menu.delete",
    run: () => remove(item),
  });
  return out;
}

const placeOf = (item: AutoItem): Place => ({ id: idOf(item), title: item.of.name, actions: () => actionsOfAuto(item).filter((a) => a.does !== "open"), auto: item });

// useAutoBeside is what is automatic as the page something opens beside: one of it, among them all, or the work of one of
// its times, among those of the one it was opened from.
export function useAutoBeside(data: Auto | undefined, { id, project, address }: Around): Beside {
  const of = new URLSearchParams(address.split("?")[1]).get("of") || "";
  const every = data ? itemsOf(data) : [];
  const own = isAuto(id);
  const from = every.find((x) => idOf(x) === of);
  const works = (from?.of.runs ?? []).flatMap((r): Place[] => {
    const to = opens(r);
    return to && "work" in to ? [{ id: to.work, title: r.says || r.subject || from!.of.name }] : [];
  });
  const list = own ? (data ? itemsOf(ofProject(data, project)).map(placeOf) : []) : works.filter((p, i) => works.findIndex((o) => o.id === p.id) === i);
  const at = own ? every.find((x) => idOf(x) === id) : undefined;
  return {
    page: "auto",
    known: !!data,
    at: at && (list.find((p) => isPlace(p, id)) ?? placeOf(at)),
    list,
    review: [],
    address: (p) => autoAddress({ work: p.id, of: own ? undefined : of }),
    closed: autoAddress({ work: own ? undefined : of }),
    seen: '[data-auto] [aria-current="true"]',
  };
}
