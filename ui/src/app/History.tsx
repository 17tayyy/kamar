import { ArrowUp, Bot, Brain, Check, ChevronRight, Package, ShieldCheck, type LucideIcon } from "lucide-react";
import { useLayoutEffect, useRef, type ReactNode } from "react";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import { dismiss, toast } from "~/components/Toast";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { FrameData } from "~/data/frame";
import {
  dayOf,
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
  type HistoryStrip,
  type Kind,
} from "~/data/history";
import { locale, t, tn } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, navigate, query, useAddress, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { ago, at as whenIs, shortRepo, took, usd } from "~/work/format";
import { usePhone } from "~/work/phone";
import { Lines, Rounds } from "./BoardBits";
import { BoardMenu } from "./BoardMenu";
import { FilterRow, FilterTop, Pick } from "./Filter";
import { Bars, Drawing, Figures } from "./HistoryDrawing";
import { actionsOfRow, chooseDay, dayIn, dayName, loadOlder, openAt, showFilter, standingOfKind, todayOf, unfold, useDays, useHold, useView } from "./historyView";
import { focus, rise } from "./look";
import { Older } from "./Older";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";

// A row has the look of those of the board, and on a phone two lines.
const line =
  "flex h-8.5 w-full min-w-0 items-center gap-2.5 border-app-line/60 border-b px-4.5 text-start transition-colors duration-100 hover:bg-app-hov aria-[current=true]:bg-app-sel phone:h-auto phone:items-start phone:px-4 phone:py-2.75";

const hour = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });
const dayAndHour = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", hour: "numeric", minute: "2-digit" });

const chips: Record<Kind, string> = {
  production: "bg-app-violet-soft text-app-violet",
  to_release: "bg-app-violet-soft text-app-violet",
  merged: "bg-app-violet-soft text-app-violet",
  failed: "bg-app-red-soft text-app-red",
  report: "bg-app-blue-soft text-app-blue",
  cancelled: "bg-app-gray-soft text-app-fg2",
  done: "bg-app-green-soft text-app-green",
};

const colors: Record<Kind, string> = {
  production: "text-app-violet",
  to_release: "text-app-violet",
  merged: "text-app-violet",
  failed: "text-app-red",
  report: "text-app-blue",
  cancelled: "text-app-mut",
  done: "text-app-green",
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
  <time className="min-w-14.5 phone:min-w-9.5 shrink-0 text-end text-app-mut text-app-sm tabular-nums" dateTime={at} title={whenIs(at)}>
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
          className={cn(line, "cursor-pointer phone:min-h-13", focus, "focus-visible:-outline-offset-2")}
          data-row={r.key}
          onClick={() => unfold(r.key)}
          type="button"
        >
          <Said bare frame={frame} r={r} title={r.pulls!.length === 1 ? t("prs.bots.one") : t("prs.bots", { n: r.pulls!.length })}>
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
      className={cn(line, event ? "phone:min-h-11.5 phone:items-center" : "phone:min-h-13", inside && "ps-10 phone:ps-8", focus, "focus-visible:-outline-offset-2")}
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
          <Said bare frame={frame} r={r} title={r.title} />
          <Facts frame={frame} r={r} />
        </>
      )}
      <When at={r.at} />
    </a>
  );
}

// Said is what ended and how: on a phone under it, with its project and what it took. bare leaves how to a column of the row.
export function Said({ r, title, frame, bare, children }: { r: HistoryRow; title: string; frame: FrameData; bare?: boolean; children?: ReactNode }) {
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
          {!phone && !bare && kind !== "production" && <KindChip kind={kind} />}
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
    <span className="flex shrink-0 items-center gap-3.5" data-facts="">
      <span className={cn("w-30 truncate text-end font-medium text-app-sm @max-[600px]:hidden", colors[r.kind!])} data-kind={r.kind}>
        {t(`history.kind.${r.kind!}`)}
      </span>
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

// heading goes over the rows of a day or of a repository, and stays at the top while they go by, as those of the board.
const heading =
  "sticky top-0 z-10 flex min-h-8.25 flex-wrap items-center gap-x-2 border-app-line border-b bg-app-soft px-4.5 py-1 font-semibold text-app phone:min-h-app-touch phone:px-4 phone:text-app-touch";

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
  <p className="border-app-line border-b px-4.5 py-3 text-app-mut phone:px-4" data-none="" role="status">
    {says}
  </p>
);

// Day is one before the one chosen. Its heading chooses it.
function Day({ day: d, today, frame }: { day: HistoryDay; today: string; frame: FrameData }) {
  return (
    <section data-day={d.day}>
      <h2 className={cn(heading, "p-0 phone:p-0")}>
        <button
          className={cn(
            "flex min-h-8.25 w-full cursor-pointer flex-wrap items-center gap-x-2 px-4.5 text-start hover:bg-app-hov phone:min-h-app-touch phone:px-4 phone:py-1",
            focus,
            "focus-visible:-outline-offset-2",
          )}
          data-choose={d.day}
          onClick={() => chooseDay(d.day)}
          title={t("history.choose")}
          type="button"
        >
          {dayName(d.day, today)}
          <Head head={d} />
        </button>
      </h2>
      {d.rows.map((r) => (
        <Row day={d.day} frame={frame} key={r.key} row={r} />
      ))}
    </section>
  );
}

interface ChosenProps {
  head: HistoryHead;
  // rows are what ended that day, or nothing while it comes.
  rows?: HistoryRow[];
  strips: HistoryStrip[];
  today: string;
  frame: FrameData;
  // none is what it says when nothing did.
  none: string;
}

// Chosen is the day the page shows first: what it adds up to, its drawing and its rows.
function Chosen({ head: d, rows, strips, today, frame, none }: ChosenProps) {
  return (
    <section data-chosen="" data-day={d.day}>
      <div className={cn("border-app-line border-b px-4.5 pt-4.5 pb-4 phone:px-4", rise)} key={d.day}>
        <h2 className="text-app-title">{dayName(d.day, today)}</h2>
        <Figures head={d} />
        {strips.length > 0 && <Drawing day={d.day} frame={frame} strips={strips} today={today} />}
      </div>
      {rows?.map((r) => (
        <Row day={d.day} frame={frame} key={r.key} row={r} />
      ))}
      {rows && !rows.length && none && <None says={none} />}
    </section>
  );
}

// go changes the filter and keeps the day chosen, whose drawing it dims. What waits for a release has none.
function go(filter: Filter) {
  navigate(historyAddress(filter, { day: filter.filter === "to_release" ? undefined : query("day"), work: query("work"), on: query("on") }), true);
}

function Filters({ counts, filter }: { counts: NonNullable<History["counts"]>; filter: Filter }) {
  const shown = filters.filter((f) => counts[f] > 0 || filter.filter === f);
  if (!shown.length) return null;
  return (
    <div className="mt-3 shrink-0 overflow-x-auto border-app-line first:mt-1.5 border-b px-2.25 pb-1.5 phone:px-1 [scrollbar-width:none]">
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
      {r.rows.map((x) => (
        <Row frame={frame} key={x.key} row={x} />
      ))}
      {r.todo.length > 0 && (
        <>
          <h3 className="px-4.5 pt-3.5 pb-1.5 font-semibold text-app-sm phone:px-4 phone:text-app-touch">{t("history.todo")}</h3>
          <ul className="mb-4 border-app-line/60 border-t">
            {r.todo.map((x) => (
              <li className="flex min-h-8.5 items-start gap-2.5 border-app-line/60 border-b px-4.5 py-1.75 phone:min-h-app-touch phone:items-center phone:px-4" key={x.item}>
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
  <div className="mx-4.5 mt-6 rounded-app-card border border-app-line2 border-dashed px-4 py-8 text-center text-app-mut phone:mx-4" data-empty="">
    <p>{children}</p>
    {hint && <p className="mt-1 text-app-sm">{hint}</p>}
  </div>
);

// HistoryPage is the bars, the day chosen and those before it, or what waits for a release, by repository: drawn whole from
// one answer.
export function HistoryPage({ data, frame }: { data: History; frame: FrameData }) {
  const project = useStored(projectKey);
  const address = useAddress();
  const filter = filterOf(address);
  const { filtering, went } = useView();
  const { of, days, more, bringing, reached, chosen, one, drawn } = useDays(data, address, project);
  const day = dayIn(data, address);
  // asked is the day as the address says it: the one shown also changes by itself, at midnight, and that moves nothing.
  const asked = dayOf(address);
  const page = useRef<HTMLDivElement>(null);
  const scrolled = useHold(page, data.releases ?? days, `${of} ${asked}`);
  const bars = data.bars ?? [];
  const today = todayOf(data);
  // What waits for a release goes by repository: a day pressed is gone to by the first that merged in it.
  const waited = day && data.releases?.flatMap((r) => r.rows).find((r) => r.day === day);
  const work = useQuery("work");
  const narrowed = !!filter.filter || !!filter.q || !!filter.repo;

  // It goes to what waits once it is here, and only once: neither what comes later nor what opens beside it moves the page.
  // Another day chosen is seen from its top, if that had gone by.
  const there = useRef({ asked: "", went });
  useLayoutEffect(() => {
    const was = there.current;
    there.current = { asked, went };
    const el = page.current!;
    if (data.releases) {
      if (waited && (went !== was.went || (asked !== was.asked && !work))) el.querySelector(`[data-row="${waited.key}"]`)?.scrollIntoView?.({ block: "center" });
    } else if ((asked !== was.asked || went !== was.went) && (el.querySelector("[data-chosen]")?.getBoundingClientRect().top ?? 0) < el.getBoundingClientRect().top)
      el.scrollTop = 0;
  }, [asked, went, work, waited, data.releases]);

  const brought = days.find((d) => d.day === chosen) ?? one;
  const barred = bars.find((b) => b.day === chosen);
  const strips = drawn[chosen] ?? [];
  // A day before the bars with nothing among those brought is asked for alone.
  const here = reached && (brought || barred || !bars.length);
  const empty = !days.length && !more;
  const shown = !empty || !!day || !!barred?.works || strips.length > 0;
  const none = empty && !day ? "" : t(narrowed ? "history.noneDayFilter" : strips.length ? "history.noneEnded" : "history.noneDay");
  // later is the last day after the one chosen in which the filter finds something: it is not in the page.
  const later = narrowed && reached ? days.find((d) => d.day > chosen && d.rows.length > 0)?.day : undefined;
  const repos = frame.projects.filter((p) => !project || p.name === project).flatMap((p) => p.repos);
  return (
    <div
      // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
      className="@container relative flex min-h-0 flex-1 flex-col overflow-y-auto pb-10 text-app [overflow-anchor:none]"
      data-history=""
      onScroll={scrolled}
      ref={page}
    >
      {(filtering || filter.q || filter.repo) && (
        <FilterRow go={(q) => go({ ...filter, q })} label={t("history.words")} on={!!filter.q || !!filter.repo} q={filter.q}>
          <Pick all={t("prs.allRepos")} go={(repo) => go({ ...filter, repo })} label={t("prs.repo")} of={repos} value={filter.repo} />
        </FilterRow>
      )}
      <div>
        {bars.some((b) => b.works > 0) && <Bars bars={bars} day={data.releases ? day : chosen} />}
        {data.counts && <Filters counts={data.counts} filter={filter} />}
        {data.releases ? (
          <>
            {day && !waited && <None says={t(narrowed ? "history.noneDayFilter" : "history.noneDay")} />}
            {data.releases.map((r) => (
              <Release frame={frame} key={r.repo} release={r} />
            ))}
            {!data.releases.length && <Nothing>{t(filter.q || filter.repo ? "history.none" : "history.toRelease.none")}</Nothing>}
          </>
        ) : (
          <>
            {later && (
              <button
                className={cn(
                  "flex min-h-8.25 w-full cursor-pointer items-center gap-1.75 border-app-line border-b px-4.5 text-app-mut hover:text-app-fg phone:min-h-app-touch phone:px-4",
                  focus,
                  "focus-visible:-outline-offset-2",
                )}
                data-later={later}
                onClick={() => chooseDay(later)}
                type="button"
              >
                <ArrowUp className="size-3.5" />
                {t("history.later", { day: dayName(later, today) })}
              </button>
            )}
            {shown && (
              <Chosen
                frame={frame}
                head={brought ?? barred ?? { day: chosen, works: 0, alone: 0, failed: 0 }}
                none={none}
                rows={here ? (brought?.rows ?? []) : undefined}
                strips={strips}
                today={today}
              />
            )}
            {reached && !here && (
              <p className="px-4.5 py-3 text-app-mut phone:px-4" role="status">
                {t("prs.loading")}
              </p>
            )}
            {reached && days.filter((d) => d.day < chosen).map((d) => <Day day={d} frame={frame} key={d.day} today={today} />)}
            {empty && !day && (narrowed || project ? <Nothing>{t("history.none")}</Nothing> : <Nothing hint={t("history.emptyHint")}>{t("history.empty")}</Nothing>)}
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
