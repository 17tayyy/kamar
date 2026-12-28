import { toast } from "~/components/Toast";
import { act } from "~/data/act";
import { api, ApiError, apply, peek } from "~/data/api";
import { onAuto, type Auto, type AutoGuard, type AutoItem, type AutoOptions, type AutoSchedule, type Moment } from "~/data/auto";
import type { Change } from "~/data/live";
import { firstLine } from "~/data/own";
import type { GuardKind, When } from "~/data/work";
import { t } from "~/i18n";
import { week } from "~/work/schedules";
import { dateOf, pathOf } from "./autoView";

export type ScheduleForm = Pick<AutoSchedule, "name" | "text" | "when" | "start" | "report" | "repo" | "machine">;
export type GuardForm = Pick<AutoGuard, "name" | "kind" | "start" | "cap" | "repos" | "machine" | "source" | "days">;

// Went is what became of a change: kamar took it, did not accept it, or could not be told.
export type Went = "took" | "refused" | "lost";

// Edit is what the fields of one show and how they change it. draft is where what is written in one waits until kamar has
// it; one that is not there yet has none, and keeps each thing as it is written.
export interface Edit<F> {
  form: F;
  // latest is the form as it is seen now, for a change on top of another.
  latest: () => F;
  set: (patch: Partial<F>) => Promise<Went>;
  draft?: (field: keyof F | "at" | "day" | "every") => string;
}

const refusals: [RegExp, (n: string) => string][] = [
  [/give a day of the month/, () => t("auto.no.day")],
  [/write a time of day/, () => t("auto.no.at")],
  [/write a number of hours or days/, () => t("auto.no.every")],
  [/give it the days of the week/, () => t("auto.no.days")],
  [/makes 1 to (\d+) tasks a day/, (n) => t("auto.no.cap", { n })],
  [/sits 1 to (\d+) days/, (n) => t("auto.no.idle", { n })],
  [/error tracker/, () => t("auto.no.tracker")],
  [/kamar's repositories|no repositories|the one repository/, () => t("auto.no.repo")],
  [/knows no computer|takes no tasks/, () => t("auto.no.machine")],
  [/no such (scheduled task|guard)/, () => t("auto.no.gone")],
];

const isRefusal = (e: unknown) => e instanceof ApiError && e.status < 500;

// refusal is why something is not saved, in the reader's words.
export function refusal(e: unknown): string {
  if (!isRefusal(e)) return t("auto.no.reach");
  const why = (e as Error).message;
  for (const [is, words] of refusals) {
    const found = is.exec(why);
    if (found) return words(found[1]);
  }
  return t("auto.no.other", { why });
}

// The changes of one field reach kamar in the order they were made: the last one is what stays.
const lines = new Map<string, Promise<unknown>>();
function inLine<T>(key: string, run: () => Promise<T>): Promise<T> {
  const before = lines.get(key);
  const now = before ? before.then(run, run) : run();
  lines.set(key, now);
  const gone = () => void (lines.get(key) === now && lines.delete(key));
  now.then(gone, gone);
  return now;
}

async function save(item: AutoItem, field: string, body: object, change: Change): Promise<Went> {
  let failure: unknown;
  const path = pathOf(item);
  const run = () =>
    inLine(path + ":" + field, () => api(path + "/edit", body)).catch((e: unknown) => {
      failure = e;
      throw e;
    });
  const took = await act(run, { change, failed: () => void toast(refusal(failure), { kind: "error", sub: item.of.name }) });
  return took ? "took" : isRefusal(failure) ? "refused" : "lost";
}

// comesOn says whether one with days or a day of the month comes due on a day.
function comesOn(w: When, day: string): boolean {
  const date = dateOf(day);
  if (w.kind === "week") return !!w.days?.includes(week[(date.getUTCDay() + 6) % 7]);
  const last = new Date(Date.UTC(date.getUTCFullYear(), date.getUTCMonth() + 1, 0)).getUTCDate();
  return w.kind === "month" && date.getUTCDate() === Math.min(w.day || 1, last);
}

const minutesOf = (at = "") => {
  const [h, m] = at.split(":").map(Number);
  return h * 60 + m;
};

// nextOf is when one comes due next, for it to be seen before kamar answers, which says it by its own clock.
export function nextOf(w: When, { today, turns }: Pick<Auto, "today" | "turns">, now = Date.now()): Moment | undefined {
  const gone = 1_440 - (Date.parse(turns) - now) / 60_000;
  const moment = (days: number, minutes: number): Moment => {
    const at = new Date(dateOf(today).getTime() + (days * 1_440 + minutes) * 60_000).toISOString();
    return { at, day: at.slice(0, 10), hour: at.slice(11, 16) };
  };
  if (w.kind === "every") return moment(0, gone + (parseInt(w.every || "", 10) || 1) * (w.every?.endsWith("d") ? 1_440 : 60));
  const at = minutesOf(w.at);
  if (Number.isNaN(at)) return undefined;
  for (let i = at > gone ? 0 : 1; i < 63; i++) {
    const due = moment(i, at);
    if (comesOn(w, due.day)) return due;
  }
  return undefined;
}

// The part of when it comes due that changes goes over the rest, unless it is of another kind.
const over = (was: When, w: When): When => (w.kind === was.kind ? { ...was, ...w } : w);

export const mergedSchedule = <F extends ScheduleForm>(s: F, p: Partial<ScheduleForm>): F => ({ ...s, ...p, when: p.when ? over(s.when, p.when) : s.when });

const projectOf = (o: AutoOptions, repo: string) => o.repos.find((r) => r.repo === repo)?.project;

function sayOfSchedule({ text, when, ...rest }: Partial<ScheduleForm>) {
  const { kind, ...parts } = when ?? {};
  return { ...rest, ...(text !== undefined && { task: text }), ...(kind && { when: kind, ...parts }) };
}

// latestOf is one as it is seen now, with what the user did and kamar has not answered yet.
function latestOf<T extends AutoItem>(item: T): T["of"] {
  const all = peek("/auto").data as Auto | undefined;
  const list: AutoItem["of"][] = (item.is === "schedule" ? all?.schedules : all?.guards) ?? [];
  return list.find((x) => x.id === item.of.id) ?? item.of;
}

const draftsOf = (item: AutoItem) => (field: string) => `kamar.draft:auto:${item.is}:${item.of.id}:${field}`;

export function editSchedule(s: AutoSchedule, all: Auto): Edit<ScheduleForm> {
  const item = { is: "schedule", of: s } as const;
  return {
    form: s,
    latest: () => latestOf(item) as AutoSchedule,
    draft: draftsOf(item),
    set: (p) => {
      const to = (x: AutoSchedule): AutoSchedule => {
        const next = mergedSchedule(x, p);
        if (p.when && x.on) next.next = nextOf(next.when, all);
        if (p.repo) next.project = projectOf(all.options, p.repo);
        return next;
      };
      const change = onAuto(item, (x) => to(x as AutoSchedule));
      return save(item, Object.keys(p).join(), sayOfSchedule(p), (path, data) => {
        const now = change(path, data);
        return path === "/auto" && p.when ? withWeek(now as Auto, s.id) : now;
      });
    },
  };
}

// withWeek has the week say when one comes due by now. What goes round in hours or days is left for kamar to say.
function withWeek(all: Auto, id: string): Auto {
  const s = all.schedules.find((x) => x.id === id);
  if (!s?.on) return all;
  return {
    ...all,
    week: all.week.map((d) => {
      const others = d.due.filter((e) => e.schedule !== id || e.run);
      const due = s.when.kind !== "every" && comesOn(s.when, d.day) && (!s.next || `${d.day} ${s.when.at}` >= `${s.next.day} ${s.next.hour}`);
      return { ...d, due: due ? [...others, { schedule: id, at: d.day, day: d.day, hour: s.when.at! }].sort((x, y) => minutesOf(x.hour) - minutesOf(y.hour)) : others };
    }),
  };
}

export function editGuard(g: AutoGuard, all: Auto): Edit<GuardForm> {
  const item = { is: "watch", of: g } as const;
  return {
    form: g,
    latest: () => latestOf(item) as AutoGuard,
    draft: draftsOf(item),
    set: (p) => {
      // Another tracker or other repositories may be what a stopped one needed: kamar tries it again.
      const again = (p.source !== undefined && p.source !== g.source) || !!p.repos;
      const to = (x: AutoGuard): AutoGuard => ({
        ...x,
        ...p,
        ...(p.repos && { projects: [...new Set(p.repos.flatMap((r) => projectOf(all.options, r) ?? []))] }),
        ...(again && { stopped: undefined, problem: undefined }),
      });
      return save(
        item,
        Object.keys(p).join(),
        p,
        onAuto(item, (x) => to(x as AutoGuard)),
      );
    },
  };
}

export function newSchedule(o: AutoOptions, project: string): ScheduleForm {
  const repo = (o.repos.find((r) => project && r.project === project) ?? o.repos[0])?.repo ?? "";
  return { name: "", text: "", when: { kind: "week", days: ["mon"], at: "09:00" }, start: "auto", report: false, repo, machine: "" };
}

export function newGuard(o: AutoOptions, project: string, kind: GuardKind = "ci"): GuardForm {
  const { repo } = newSchedule(o, project);
  const normal = o.kinds.find((k) => k.kind === kind);
  return {
    name: "",
    kind,
    start: normal?.start ?? "notify",
    cap: normal?.cap,
    days: normal?.days,
    repos: kind === "errors" && repo ? [repo] : [],
    source: kind === "errors" ? o.trackers[0] : undefined,
    machine: "",
  };
}

// nameFrom is what a scheduled task is called when nobody says: the first sentence of what it does.
export function nameFrom(text: string): string {
  const line = firstLine(text, 1_000).replace(/^[#>*\-\s]+/, "");
  const first = /^.*?[.!?…](?=\s+[^\p{Ll}\s]|$)/u.exec(line)?.[0] ?? line;
  return firstLine(first.replace(/\.$/, ""), 60);
}

// These say whether a new one cannot be made yet.
export const lacksSchedule = (f: ScheduleForm) => !f.text.trim() || !f.repo;
export const lacksGuard = (f: GuardForm) => f.kind === "errors" && (!f.source || !f.repos.length);

// create makes a new one and shows it at once. It gives what opens it and its name, or nothing when kamar does not take it.
async function create(is: AutoItem["is"], body: { name: string; on: boolean }, made: (id: string) => AutoItem["of"]): Promise<{ id: string; name: string } | undefined> {
  try {
    const { id } = await api<{ id: string }>(is === "schedule" ? "/schedules" : "/guards", body);
    const list = is === "schedule" ? "schedules" : "guards";
    apply((path, data) => {
      if (path !== "/auto") return data;
      const all = data as Auto;
      return (all[list] as AutoItem["of"][]).some((x) => x.id === id) ? all : { ...all, [list]: [...all[list], made(id)] };
    }).done();
    return { id: `${is}:${id}`, name: body.name };
  } catch (e) {
    toast(refusal(e), { kind: "error" });
    return undefined;
  }
}

export function createSchedule(f: ScheduleForm, all: Auto) {
  const form = { ...f, text: f.text.trim(), name: f.name.trim() || nameFrom(f.text) };
  return create("schedule", { ...sayOfSchedule(form), name: form.name, on: true }, (id) => ({
    ...form,
    id,
    project: projectOf(all.options, f.repo),
    on: true,
    next: nextOf(f.when, all),
    runs: [],
  }));
}

export function createGuard({ kind, cap, days, source, ...f }: GuardForm, all: Auto) {
  const form = {
    ...f,
    kind,
    name: f.name.trim() || t(`auto.name.${kind}`),
    ...(kind === "stale_pulls" ? { days } : { cap }),
    ...(kind === "errors" && { source }),
  };
  return create("watch", { ...form, on: true }, (id) => ({ ...form, id, projects: [...new Set(f.repos.flatMap((r) => projectOf(all.options, r) ?? []))], on: true, runs: [] }));
}
