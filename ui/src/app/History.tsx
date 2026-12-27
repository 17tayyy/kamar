import { Bot, Brain, Check, ChevronRight, Package, ShieldCheck, type LucideIcon } from "lucide-react";
import { useLayoutEffect, useRef, type ReactNode } from "react";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import { dismiss, toast } from "~/components/Toast";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { FrameData } from "~/data/frame";
import {
  filterOf,
  filters,
  historyAddress,
  isRow,
  type Filter,
  type History,
  type HistoryDay,
  type HistoryHead,
  type HistoryRelease,
  type HistoryRow,
  type Kind,
} from "~/data/history";
import { locale, t, tn } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, navigate, useAddress, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { ago, at as whenIs, shortRepo, took, usd } from "~/work/format";
import { usePhone } from "~/work/phone";
import { Lines, Rounds } from "./BoardBits";
import { BoardMenu } from "./BoardMenu";
import { FilterRow, FilterTop, Pick } from "./Filter";
import { actionsOfRow, dayIn, goToDay, loadOlder, openAt, showFilter, standingOfKind, unfold, useDays, useHold, useView } from "./historyView";
import { box, focus } from "./look";
import { Older } from "./Older";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";

const line =
  "flex w-full min-w-0 items-center gap-2.5 border-app-line border-b px-3.5 py-1.75 text-start last:border-b-0 hover:bg-app-hov aria-[current=true]:bg-app-sel phone:items-start phone:px-3.25 phone:py-2.75";

// A day comes as a date alone, which is the same one wherever it is read.
const dateOf = (day: string) => new Date(day + "T00:00:00Z");
const long = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long", timeZone: "UTC" });
const short = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });
const hour = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });
const dayAndHour = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", hour: "numeric", minute: "2-digit" });

// dayName is a day as its heading says it, by which one is today for kamar.
export function dayName(day: string, today: string) {
  const before = Math.round((dateOf(today).getTime() - dateOf(day).getTime()) / 86_400_000);
  if (before === 0 || before === 1) return t(before ? "prs.yesterday" : "prs.today");
  const says = long.format(dateOf(day));
  return says.charAt(0).toUpperCase() + says.slice(1);
}

const chips: Record<Kind, string> = {
  production: "bg-app-violet-soft text-app-violet",
  to_release: "bg-app-violet-soft text-app-violet",
  merged: "bg-app-violet-soft text-app-violet",
  failed: "bg-app-red-soft text-app-red",
  report: "bg-app-blue-soft text-app-blue",
  cancelled: "bg-app-gray-soft text-app-fg2",
  done: "bg-app-green-soft text-app-green",
};

// Beside something open its icon alone says it, and the title keeps the room.
const KindChip = ({ kind }: { kind: Kind }) => (
  <span
    className={cn("not-phone:@max-[480px]:hidden inline-flex h-5 shrink-0 items-center rounded-app-badge px-1.5 font-medium text-app-xs phone:h-5.75", chips[kind])}
    data-kind={kind}
  >
    {t(`history.kind.${kind}`)}
  </span>
);

export function Mark({ name, frame }: { name?: string; frame: FrameData }) {
  if (!name) return null;
  return (
    <span className="shrink-0" title={name}>
      <ProjectMark
        at={Math.max(
          0,
          frame.projects.findIndex((p) => p.name === name),
        )}
        name={name}
      />
      <span className="sr-only">{name}</span>
    </span>
  );
}

// eventOf is what a row says of what only happened.
export function eventOf(r: HistoryRow): { icon: LucideIcon; color: string; title: string; sub: string } {
  if (r.type === "release")
    return {
      icon: Package,
      color: "text-app-violet",
      title: t("history.release", { repo: shortRepo(r.repo || ""), name: r.title }),
      sub: r.changes ? tn("history.release.sub", r.changes) : "",
    };
  if (r.type === "flaky")
    return { icon: ShieldCheck, color: "text-app-amber", title: t("history.flaky"), sub: r.guard ? t("history.flaky.sub", { name: r.guard }) : t("history.flaky.none") };
  return { icon: Brain, color: "text-app-blue", title: t("history.brain"), sub: r.undone ? t("history.brain.undone") : tn("history.brain.sub", r.changes || 0) };
}

interface RowProps {
  row: HistoryRow;
  day?: string;
  frame: FrameData;
  // inside says it is one of the pull requests of a row of robots.
  inside?: boolean;
}

const When = ({ at }: { at: string }) => (
  <time className="min-w-9.5 shrink-0 text-end text-app-mut text-app-sm tabular-nums" dateTime={at} title={whenIs(at)}>
    {hour.format(new Date(at))}
  </time>
);

function Row({ row: r, day, frame, inside }: RowProps) {
  const address = useAddress();
  const work = useQuery("work");
  const { unfolded } = useView();
  if (r.type === "bots") {
    const open = unfolded.includes(r.key) || r.pulls!.some((p) => isRow(p, work));
    return (
      <>
        <button
          aria-expanded={open}
          className={cn(line, "min-h-10 cursor-pointer phone:min-h-13", focus, "focus-visible:-outline-offset-2")}
          data-row={r.key}
          onClick={() => unfold(r.key)}
          type="button"
        >
          <Said frame={frame} r={r} title={r.pulls!.length === 1 ? t("prs.bots.one") : t("prs.bots", { n: r.pulls!.length })}>
            <ChevronRight className={cn("size-3.5 shrink-0 text-app-mut", open && "rotate-90")} />
          </Said>
          <Facts frame={frame} r={r} />
          <When at={r.at} />
        </button>
        {open && r.pulls!.map((p) => <Row day={day} frame={frame} inside key={p.key} row={p} />)}
      </>
    );
  }
  const event = r.kind ? undefined : eventOf(r);
  const actions = r.type === "page" || event ? undefined : contextMenu(() => <BoardMenu actions={actionsOfRow(r)} close={closeMenu} />);
  return (
    <a
      aria-current={isRow(r, work) || undefined}
      className={cn(
        line,
        event ? "min-h-8.5 phone:min-h-11.5 phone:items-center" : "min-h-10 phone:min-h-13",
        inside && "ps-8 phone:ps-8",
        focus,
        "focus-visible:-outline-offset-2",
      )}
      data-row={r.key}
      data-type={r.type}
      {...link(openAt(address, r, day))}
      {...actions}
    >
      {event ? (
        <>
          <event.icon aria-hidden="true" className={cn("size-3.5 shrink-0", event.color)} />
          <span className="min-w-0 flex-1 truncate text-app-mut">
            <span className="font-medium text-app-fg2">{event.title}</span>
            {event.sub && <span className="phone:hidden"> · {event.sub}</span>}
          </span>
          <Mark frame={frame} name={r.project} />
        </>
      ) : (
        <>
          <Said frame={frame} r={r} title={r.title} />
          <Facts frame={frame} r={r} />
        </>
      )}
      <When at={r.at} />
    </a>
  );
}

// Said is what ended and how: on a phone under it, with its project and what it took.
export function Said({ r, title, frame, children }: { r: HistoryRow; title: string; frame: FrameData; children?: ReactNode }) {
  const phone = usePhone();
  const kind = r.kind!;
  const more = r.type === "page" && (r.version || 0) > 1 ? t("history.version", { n: r.version! }) : r.type === "pull" ? r.author : "";
  return (
    <>
      <span className="grid shrink-0 phone:mt-1">
        <StateIcon standing={standingOfKind(kind)} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex min-w-0 items-center gap-2">
          <span className="truncate font-medium phone:line-clamp-2 phone:whitespace-normal phone:text-app-touch" data-title="">
            {unmarked(title)}
          </span>
          {children}
          {!phone && kind !== "production" && <KindChip kind={kind} />}
          {!phone && more && <span className="shrink-0 text-app-mut text-app-sm @max-[480px]:hidden">{more}</span>}
        </span>
        {phone && (
          <span className="mt-0.75 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.75 text-app-mut text-app">
            <Mark frame={frame} name={r.project} />
            {kind !== "production" && <KindChip kind={kind} />}
            <span className="tabular-nums">{[kind === "production" && t("history.kind.production"), !!r.worked && took(r.worked)].filter(Boolean).join(" · ")}</span>
          </span>
        )}
      </span>
    </>
  );
}

// Facts are the columns of a row. They leave a page made narrow by what is open beside it, and a phone.
function Facts({ r, frame }: { r: HistoryRow; frame: FrameData }) {
  if (usePhone()) return null;
  const column = "flex shrink-0 justify-end whitespace-nowrap text-app-mut text-app-sm tabular-nums @max-[760px]:hidden";
  return (
    <span className="flex shrink-0 items-center gap-3.5">
      <span className={cn(column, "w-3.75")}>
        {r.alone && (
          <span title={t("history.aloneHint")}>
            <Bot aria-hidden="true" className="size-3.5" />
            <span className="sr-only">{t("history.aloneHint")}</span>
          </span>
        )}
      </span>
      <span className={cn(column, "min-w-21")}>
        <Rounds n={r.rounds} />
      </span>
      <span className={cn(column, "min-w-19")}>
        <Lines added={r.additions || 0} taken={r.deletions || 0} />
      </span>
      <span className={cn(column, "min-w-18")}>{!!r.worked && <span title={t("board.took")}>{took(r.worked)}</span>}</span>
      <span className={cn(column, "min-w-16.5")} data-cost="">
        {r.cost_usd !== undefined && <span title={t("history.cost")}>{usd(r.cost_usd)}</span>}
      </span>
      <span className="grid w-4">
        <Mark frame={frame} name={r.project} />
      </span>
    </span>
  );
}

const heading = "mt-7 mb-2.25 flex flex-wrap items-center gap-x-2 gap-y-0.5 font-semibold text-app scroll-mt-3 phone:text-app-touch";

function Head({ head: d }: { head: HistoryHead }) {
  const says = [d.works && tn("history.works", d.works), d.alone && tn("history.alone", d.alone), d.failed && tn("history.failed", d.failed)].filter(Boolean).join(" · ");
  return (
    <span className="font-normal text-app-mut">
      {says}
      {d.cost_usd !== undefined && (
        <>
          {says && " · "}
          <span title={t("history.cost")}>{usd(d.cost_usd)}</span>
        </>
      )}
    </span>
  );
}

const None = ({ says }: { says: string }) => (
  <p className="mt-7 rounded-app-card border border-app-line2 border-dashed px-4 py-5 text-center text-app-mut [h2+&]:mt-0" data-none="" role="status">
    {says}
  </p>
);

function Day({ day: d, today, frame, none }: { day: HistoryDay; today: string; frame: FrameData; none: string }) {
  return (
    <section data-day={d.day}>
      <h2 className={heading}>
        {dayName(d.day, today)}
        <Head head={d} />
      </h2>
      {d.rows.length ? (
        <div className={box}>
          {d.rows.map((r) => (
            <Row day={d.day} frame={frame} key={r.key} row={r} />
          ))}
        </div>
      ) : (
        <None says={none} />
      )}
    </section>
  );
}

const Legend = ({ color, children }: { color: string; children: string }) => (
  <span className="flex items-center gap-1.25">
    <i aria-hidden="true" className={cn("size-2 rounded-[2px]", color)} />
    {children}
  </span>
);

// Bars are the last two weeks, those of the project of the bar when there is one. A day pressed is gone to.
function Bars({ bars, day }: { bars: HistoryHead[]; day: string }) {
  const most = Math.max(...bars.map((b) => b.works), 1);
  const high = (n: number) => `${(n / most) * 52}px`;
  return (
    <section data-bars="">
      <div className="mb-2.5 flex flex-wrap items-center gap-x-3.5 gap-y-1">
        <h2 className="flex-1 whitespace-nowrap font-semibold phone:text-app-touch">{t("history.twoWeeks")}</h2>
        <span className="flex gap-3.5 text-app-mut text-app-sm">
          <Legend color="bg-app-chart">{t("history.ended")}</Legend>
          <Legend color="bg-app-chart-red">{t("history.notOut")}</Legend>
        </span>
      </div>
      <div aria-label={t("history.chart")} className="flex h-23.5" role="group">
        {bars.map((b, i) => {
          const name = dayName(b.day, bars.at(-1)!.day);
          const under = i > 11 ? name : short.format(dateOf(b.day));
          const says = t(b.failed ? "history.bar.failed" : "history.bar", { day: name, n: b.works - b.failed, failed: b.failed });
          return (
            <button
              aria-label={says}
              aria-pressed={b.day === day}
              className={cn("flex min-w-0 flex-1 cursor-pointer flex-col items-center rounded-app-badge hover:bg-app-hov aria-pressed:bg-app-sel", focus)}
              data-bar={b.day}
              key={b.day}
              onClick={() => goToDay(b.day)}
              title={says}
              type="button"
            >
              <span className="flex w-full flex-1 flex-col items-center justify-end border-app-line border-b">
                {/* Two numbers of more than three digits side by side do not fit with little room: only that of today is over its bar. */}
                {b.works > 0 && (i > 11 || b.works === most) && (
                  <span className={cn("mb-px font-medium text-2xs text-app-fg2 tabular-nums", b.works > 999 && i !== 13 && "@max-[800px]:hidden")} data-total="">
                    {b.works}
                  </span>
                )}
                {b.works > b.failed && <i aria-hidden="true" className="block w-[min(22px,58%)] rounded-t bg-app-chart" style={{ height: high(b.works - b.failed) }} />}
                {b.failed > 0 && (
                  <i
                    aria-hidden="true"
                    className={cn("mt-0.5 block w-[min(22px,58%)] bg-app-chart-red", b.works === b.failed && "rounded-t")}
                    style={{ height: `max(3px, ${high(b.failed)})` }}
                  />
                )}
              </span>
              {/* With little room every other day has its date, today among them, and one in four beside something open. */}
              <span
                className={cn(
                  "whitespace-nowrap py-0.75 text-2xs text-app-mut tabular-nums",
                  i % 2 === 0 && "@max-[800px]:invisible",
                  i % 4 === 3 && "not-phone:@max-[480px]:invisible",
                )}
                data-under=""
              >
                {under}
              </span>
            </button>
          );
        })}
      </div>
    </section>
  );
}

const go = (filter: Filter) => navigate(historyAddress(filter, { work: new URLSearchParams(location.search).get("work") || undefined }), true);

function Filters({ counts, filter }: { counts: NonNullable<History["counts"]>; filter: Filter }) {
  const shown = filters.filter((f) => counts[f] > 0 || filter.filter === f);
  if (!shown.length) return null;
  return (
    <div className="-mx-2.25 mt-5.5 -mb-2.5 overflow-x-auto first:mt-0 phone:-mx-3 [scrollbar-width:none]">
      <div aria-label={t("history.filters")} className="flex w-max gap-px" role="group">
        {([undefined, ...shown] as const).map((f) => (
          <button
            aria-pressed={filter.filter === f}
            className={cn(
              "flex h-6.75 cursor-pointer items-center gap-1.75 whitespace-nowrap rounded-app-row px-2.25 font-medium text-app-mut hover:text-app-fg aria-pressed:bg-app-sel aria-pressed:text-app-fg phone:h-app-touch phone:px-3 phone:text-app-touch",
              focus,
              "focus-visible:-outline-offset-2",
            )}
            data-history-filter={f || "all"}
            key={f || "all"}
            onClick={() => go({ ...filter, filter: f })}
            type="button"
          >
            {t(f ? `history.filter.${f}` : "history.all")}
            {f && <span className="text-app-sm tabular-nums">{counts[f]}</span>}
          </button>
        ))}
      </div>
    </div>
  );
}

function checkTodo(repo: string, { item, what }: HistoryRelease["todo"][number]) {
  const check = (done: boolean) => api(`/next/${repo}/check`, { item, done });
  void act(() => check(true), {
    change: (path, data) => {
      if (path.split("?")[0] !== "/history") return data;
      const all = data as History;
      return { ...all, releases: all.releases?.map((r) => (r.repo === repo ? { ...r, todo: r.todo.filter((x) => x.item !== item) } : r)) };
    },
  }).then((took) => {
    if (!took) return;
    const undo = () => {
      dismiss(id);
      void act(() => check(false));
    };
    const id = toast(t("history.todoSaid"), { sub: what, ms: 5000, undo });
  });
}

// hourOf is the hour of something of today, with its day when it is of another.
export function hourOf(at: string) {
  const d = new Date(at);
  return (d.toDateString() === new Date().toDateString() ? hour : dayAndHour).format(d);
}

// Release is what waits for the next version of a repository: its pull requests and what is left to do for it.
function Release({ release: r, frame }: { release: HistoryRelease; frame: FrameData }) {
  return (
    <section data-release={r.repo}>
      <h2 className={heading}>
        <Mark frame={frame} name={r.project} />
        {shortRepo(r.repo)}
        <span className="font-normal text-app-mut">
          {[t("history.latest", { name: r.after, when: ago(r.after_at) }), r.since && t("history.waitsSince", { when: hourOf(r.since) })].filter(Boolean).join(" · ")}
        </span>
      </h2>
      <div className={box}>
        {r.rows.map((x) => (
          <Row frame={frame} key={x.key} row={x} />
        ))}
      </div>
      {r.todo.length > 0 && (
        <>
          <h3 className="mt-3.5 mb-2 font-semibold text-app-sm phone:text-app-touch">{t("history.todo")}</h3>
          <ul className={box}>
            {r.todo.map((x) => (
              <li className="flex min-h-9.5 items-start gap-2.5 border-app-line border-b px-3.5 py-2 last:border-b-0 phone:min-h-app-touch phone:items-center" key={x.item}>
                <button
                  aria-label={t("history.todoDone", { what: x.what })}
                  className={cn("group -m-1 grid shrink-0 cursor-pointer place-items-center p-1 phone:-my-2 phone:size-app-touch phone:-ms-3 phone:-me-2.5", focus)}
                  data-todo={x.item}
                  onClick={() => checkTodo(r.repo, x)}
                  type="button"
                >
                  <span className="grid size-4 place-items-center rounded-app-mark border border-app-line2 text-transparent group-hover:border-app-mut group-hover:text-app-mut">
                    <Check className="size-3" />
                  </span>
                </button>
                <span className="min-w-0 flex-1 wrap-anywhere">{x.what}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}

const Nothing = ({ children, hint }: { children: string; hint?: string }) => (
  <div className="mt-7 rounded-app-card border border-app-line2 border-dashed px-4 py-8 text-center text-app-mut first:mt-0" data-empty="">
    <p>{children}</p>
    {hint && <p className="mt-1 text-app-sm">{hint}</p>}
  </div>
);

// HistoryPage is what ended, by day, or what waits for a release, by repository: drawn whole from one answer.
export function HistoryPage({ data, frame }: { data: History; frame: FrameData }) {
  const project = useStored(projectKey);
  const address = useAddress();
  const filter = filterOf(address);
  const { filtering, went } = useView();
  const { of, days, more, bringing, reached } = useDays(data, address, project);
  const page = useRef<HTMLDivElement>(null);
  const drawn = data.releases ?? days;
  const scrolled = useHold(page, drawn, of);
  const bars = data.bars ?? [];
  const today = bars.at(-1)?.day ?? new Date().toISOString().slice(0, 10);
  const day = dayIn(data, address);
  // What waits for a release goes by repository: a day pressed is gone to by the first that merged in it.
  const waited = day && data.releases?.flatMap((r) => r.rows).find((r) => r.day === day);
  const work = useQuery("work");
  const narrowed = !!filter.filter || !!filter.q || !!filter.repo;

  // It goes to a day once it is here, and only once: neither what comes later nor what opens beside it moves the page.
  const there = useRef({ day: "", went });
  useLayoutEffect(() => {
    const pressed = went !== there.current.went;
    if (!pressed && day === there.current.day) return;
    if (day && (pressed || !work)) {
      if (!reached) return;
      page.current?.querySelector(waited ? `[data-row="${waited.key}"]` : `[data-day="${day}"]`)?.scrollIntoView?.({ block: waited ? "center" : "start" });
    }
    there.current = { day, went };
  }, [day, went, reached, work, days, waited]);

  const head = bars.find((b) => b.day === day) ?? { day, works: 0, alone: 0, failed: 0 };
  // The day gone to says that it has nothing, in its place.
  const shown = !day || !reached || days.some((d) => d.day === day) ? days : [...days, { ...head, rows: [] }].sort((x, y) => y.day.localeCompare(x.day));
  const none = t(narrowed ? "history.noneDayFilter" : "history.noneDay");
  const repos = frame.projects.filter((p) => !project || p.name === project).flatMap((p) => p.repos);
  return (
    <div
      // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
      className="@container relative flex min-h-0 flex-1 flex-col overflow-y-auto text-app [overflow-anchor:none]"
      data-history=""
      onScroll={scrolled}
      ref={page}
    >
      {(filtering || filter.q || filter.repo) && (
        <FilterRow go={(q) => go({ ...filter, q })} label={t("history.words")} on={!!filter.q || !!filter.repo} q={filter.q}>
          <Pick all={t("prs.allRepos")} go={(repo) => go({ ...filter, repo })} label={t("prs.repo")} of={repos} value={filter.repo} />
        </FilterRow>
      )}
      <div className="@container mx-auto w-full max-w-270 px-8 @max-[544px]:px-4 pt-6.5 pb-17.5 phone:px-4 phone:pt-1 phone:pb-10">
        {bars.some((b) => b.works > 0) && <Bars bars={bars} day={day} />}
        {data.counts && <Filters counts={data.counts} filter={filter} />}
        {data.releases && day && !waited && <None says={none} />}
        {data.releases ? (
          data.releases.length ? (
            data.releases.map((r) => <Release frame={frame} key={r.repo} release={r} />)
          ) : (
            <Nothing>{t(filter.q || filter.repo ? "history.none" : "history.toRelease.none")}</Nothing>
          )
        ) : (
          <>
            {shown.map((d) => (
              <Day day={d} frame={frame} key={d.day} none={none} today={today} />
            ))}
            {!shown.length && !more && (narrowed || project ? <Nothing>{t("history.none")}</Nothing> : <Nothing hint={t("history.emptyHint")}>{t("history.empty")}</Nothing>)}
            {more && <Older asks={false} bringing={bringing} load={() => loadOlder(data, address, project)} n={days.length} />}
          </>
        )}
      </div>
    </div>
  );
}

// HistoryTop is the filter in the header, the same as that of the pull requests.
export function HistoryTop() {
  const { filtering } = useView();
  const filter = filterOf(useAddress());
  return <FilterTop clear={() => go({ filter: filter.filter })} on={!!filter.q || !!filter.repo} open={filtering} show={showFilter} />;
}
