import { ArrowUp, CalendarDays, Check, SearchIcon } from "lucide-react";
import { useLayoutEffect, useMemo, useRef } from "react";
import { dismiss, toast } from "~/components/Toast";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { FrameData } from "~/data/frame";
import { dayOf, filterOf, filters, historyAddress, type Filter, type History, type HistoryHead, type HistoryRelease, type HistoryRow } from "~/data/history";
import { t, tn } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { navigate, query, useAddress, useQuery } from "~/router";
import { at as whenIs, shortRepo, usd } from "~/work/format";
import { usePhone } from "~/work/phone";
import { FilterRow, FilterTop, Pick, Words } from "./Filter";
import { Days, Rail, waitsFrom, whenOf } from "./HistoryRail";
import { Band, Failed, kindsOf, Row, Rows } from "./HistoryRows";
import {
  chooseDay,
  dayIn,
  dayName,
  dayWords,
  isNarrowed,
  loadOlder,
  showFilter,
  showMonth,
  sinceSays,
  standingOfKind,
  sumOf,
  todayOf,
  useDays,
  useHold,
  useSeen,
  useSince,
  useView,
  type Section,
  type Sum,
} from "./historyView";
import { focus, rise, touchButton } from "./look";
import { Older } from "./Older";
import { StateIcon } from "./StateIcon";

const None = ({ says }: { says: string }) => (
  <p className="px-3 py-3 text-app-mut" data-none="" role="status">
    {says}
  </p>
);

const Nothing = ({ children, hint }: { children: string; hint?: string }) => (
  <div className="mx-3 mt-6 rounded-app-main border border-app-line2 border-dashed px-4 py-8 text-center text-app-mut" data-empty="">
    <p>{children}</p>
    {hint && <p className="mt-1 text-app-md">{hint}</p>}
  </div>
);

// Cost is an estimate, and says of how many works it is not known.
function Cost({ of: { cost_usd, unpriced } }: { of: { cost_usd?: number; unpriced: number } }) {
  if (cost_usd === undefined && !unpriced) return null;
  return (
    <span data-cost="" title={t("history.cost")}>
      {cost_usd === undefined ? t("history.sum.unpricedAll") : [usd(cost_usd), !!unpriced && tn("history.sum.unpriced", unpriced)].filter(Boolean).join(", ")}
    </span>
  );
}

// Lead is what the page is about: what is new to the user, or the day they chose, with what it adds up to. whole says that
// is all there was, and not what a filter leaves of it: only then can it say that nothing failed.
function Lead({ title, sum, day, whole }: { title: string; sum?: Sum; day?: string; whole: boolean }) {
  return (
    <header className={cn("px-3 pt-5 pb-1.5 phone:pt-3.5", rise)} data-lead={day ?? "new"} key={day}>
      <h2 className="font-semibold text-app-xl">{title}</h2>
      {!!sum?.works && (
        <p className="mt-1 flex flex-wrap items-center gap-x-4.5 gap-y-1 text-app-md text-app-mut" data-sum="">
          {kindsOf(sum).map(([kind, says]) => (
            <span className="inline-flex items-center gap-1.5" key={kind}>
              <StateIcon standing={standingOfKind(kind)} />
              {says}
            </span>
          ))}
          {sum.failed > 0 ? (
            <span className="inline-flex items-center gap-1.5">
              <StateIcon standing={standingOfKind("failed")} />
              <Failed n={sum.failed} />
            </span>
          ) : (
            whole && <span>{t("history.sum.fine")}</span>
          )}
          {sum.alone > 0 && <span title={t("history.aloneHint")}>{tn("history.alone", sum.alone)}</span>}
          <Cost of={sum} />
        </p>
      )}
    </header>
  );
}

// headOf is what a day adds up to: whole, as kamar says it, or only what is left of it here.
function headOf({ day, rows, part }: Section, narrowed: boolean): HistoryHead {
  if (day && !part && !narrowed) return day;
  const { works, alone, failed } = sumOf(rows);
  return { day: day!.day, works, alone, failed };
}

// Day is one that is not what the page is about. Its heading chooses it.
function Day({ section, today }: { section: Section; today: string }) {
  const address = useAddress();
  const { filter } = filterOf(address);
  const head = headOf(section, isNarrowed(address));
  const [name, date] = dayWords(head.day, today);
  return (
    <section className="pt-5" data-day={head.day}>
      <h2>
        <button
          className={cn("flex w-full cursor-pointer flex-wrap items-baseline gap-x-2 rounded-app-row px-3 py-1.5 text-start text-app-md text-app-mut hover:bg-app-hov", focus)}
          data-choose={head.day}
          onClick={() => chooseDay(head.day)}
          title={t("history.choose")}
          type="button"
        >
          <span className="font-semibold text-app-fg text-app-lg">{name}</span>
          {date}
          <span className="ms-auto flex gap-1.5 tabular-nums phone:ms-0 phone:w-full" data-head="">
            {head.works > 0 && tn("history.works", head.works)}
            {head.cost_usd !== undefined && (
              <>
                {head.works > 0 && <span>·</span>}
                <span title={t("history.cost")}>{usd(head.cost_usd)}</span>
              </>
            )}
            {head.failed > 0 && !filter && (
              <>
                <span>·</span>
                <Failed n={head.failed} />
              </>
            )}
          </span>
        </button>
      </h2>
      <Rows section={section} today={today} />
    </section>
  );
}

// go changes the filter and keeps the day chosen. What waits for a release is not by day.
function go(filter: Filter) {
  navigate(historyAddress(filter, { day: filter.filter === "to_release" ? undefined : query("day"), work: query("work"), on: query("on") }), true);
}

function Filters({ counts, className }: { counts: NonNullable<History["counts"]>; className?: string }) {
  const filter = filterOf(useAddress());
  const shown = filters.filter((f) => counts[f] > 0 || filter.filter === f);
  const room = useRef<HTMLDivElement>(null);
  // The one pressed is in sight where not all fit.
  useLayoutEffect(() => {
    const on = room.current?.querySelector("[aria-pressed=true]");
    if (!on) return;
    const [all, its] = [room.current!.getBoundingClientRect(), on.getBoundingClientRect()];
    if (its.left < all.left || its.right > all.right - 24) room.current!.scrollLeft += its.left - all.left - (all.width - its.width) / 2;
  }, [filter.filter]);
  if (!shown.length) return null;
  return (
    <div className={cn("overflow-x-auto [mask-image:linear-gradient(to_right,#000_calc(100%-20px),transparent)] [scrollbar-width:none]", className)} ref={room}>
      <div aria-label={t("history.filters")} className="flex w-max gap-0.5 pe-5" role="group">
        {([undefined, ...shown] as const).map((f) => (
          <button
            aria-pressed={filter.filter === f}
            className={cn("group flex h-7 cursor-pointer items-center rounded-app-row phone:h-app-touch", focus, "focus-visible:-outline-offset-2")}
            data-history-filter={f || "all"}
            key={f || "all"}
            onClick={() => go({ ...filter, filter: f })}
            type="button"
          >
            <span className="flex h-7 items-center gap-1.5 whitespace-nowrap rounded-app-row px-2.5 text-app-md text-app-mut group-hover:bg-app-hov group-hover:text-app-fg group-aria-pressed:bg-app-sel group-aria-pressed:font-medium group-aria-pressed:text-app-fg phone:h-9 phone:px-3">
              {t(f ? `history.filter.${f}` : "history.all")}
              {f && <span className="font-normal text-app-mut text-app-sm tabular-nums">{counts[f]}</span>}
            </span>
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

// Release is what waits for the next version of a repository: its pull requests and what is left to do for it.
function Release({ release: r, today }: { release: HistoryRelease; today: string }) {
  const n = r.rows.reduce((all, x) => all + (x.pulls?.length ?? 1), 0);
  return (
    <section className="pb-2" data-release={r.repo}>
      <Band
        end={r.since && waitsFrom(r.since, n, today)}
        name={shortRepo(r.repo)}
        project={r.project}
        says={
          <time dateTime={r.after_at} title={whenIs(r.after_at)}>
            {r.after_at ? t("history.after.out", { name: r.after, when: whenOf(r.after_at, today) }) : t("history.after", { name: r.after })}
          </time>
        }
      />
      <div className="pt-1">
        {r.rows.map((x) => (
          <Row dated={today} key={x.key} row={x} two />
        ))}
      </div>
      {r.todo.length > 0 && (
        <>
          <h3 className="px-3 pt-3 pb-1 font-semibold text-app-md">{t("history.todo")}</h3>
          <ul>
            {r.todo.map((x) => (
              <li className="flex min-h-app-row items-start gap-2.5 px-3 py-1.5 phone:min-h-app-touch phone:items-center" key={x.item}>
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

// Seen parts what is new to the user from what was there the last time.
const Seen = () => (
  <p className="flex items-center gap-3 px-3 pt-5.5 text-app-mut text-app-sm before:h-px before:flex-1 before:bg-app-line after:h-px after:flex-1 after:bg-app-line" data-seen="">
    {t("history.seen")}
  </p>
);

const Loading = () => (
  <p className="px-3 py-3 text-app-mut" role="status">
    {t("prs.loading")}
  </p>
);

const reposOf = (frame: FrameData, project: string) => frame.projects.filter((p) => !project || p.name === project).flatMap((p) => p.repos);

// HistoryPage is what ended since the user was last here and the days before, the day they chose, or what waits for a
// release by repository: drawn whole from one answer.
export function HistoryPage({ data, frame }: { data: History; frame: FrameData }) {
  const project = useStored(projectKey);
  const address = useAddress();
  const phone = usePhone();
  const work = useQuery("work");
  const filter = filterOf(address);
  const { filtering, went } = useView();
  const shown = useDays(data, address, project);
  const { of, days, more, bringing, reached, chosen } = shown;
  const since = useSince();
  useSeen();
  const day = dayIn(data, address);
  // asked is the day as the address says it: the one shown also changes by itself, at midnight, and that moves nothing.
  const asked = dayOf(address);
  const page = useRef<HTMLDivElement>(null);
  const scrolled = useHold(page, data.releases ?? shown.sections, `${of} ${asked}`);
  const today = todayOf(data);
  // What waits for a release goes by repository: a day pressed is gone to by the first that merged in it.
  const waited = day && data.releases?.flatMap((r) => r.rows).find((r) => [r, ...(r.pulls ?? [])].some((x) => x.day === day));
  // While the answer to another filter comes, what is here is what the one before left.
  const narrowed = isNarrowed(address) || !of;

  // It goes to what waits once it is here, and only once: neither what comes later nor what opens beside it moves the page.
  // Another day chosen is seen from its top, if that had gone by.
  const there = useRef({ asked: "", went });
  useLayoutEffect(() => {
    const was = there.current;
    there.current = { asked, went };
    const el = page.current!;
    if (data.releases) {
      if (waited && (went !== was.went || (asked !== was.asked && !work))) el.querySelector(`[data-row="${waited.key}"]`)?.scrollIntoView?.({ block: "center" });
    } else if (asked !== was.asked || went !== was.went) el.scrollTop = 0;
  }, [asked, went, work, waited, data.releases]);

  const props = { data, project, chosen: data.releases ? day || today : chosen, today };
  const repos = reposOf(frame, project);
  return (
    <div className="@container/page flex min-h-0 flex-1">
      <div
        // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
        className="@container relative flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto px-2 pb-10 text-app phone:px-1 [overflow-anchor:none]"
        data-history=""
        onScroll={scrolled}
        ref={page}
      >
        {phone && (
          <>
            {(filtering || filter.q || filter.repo) && (
              <div className="-mx-1">
                <FilterRow go={(q) => go({ ...filter, q })} label={t("history.words")} on={!!filter.q || !!filter.repo} q={filter.q}>
                  <Pick all={t("prs.allRepos")} go={(repo) => go({ ...filter, repo })} label={t("prs.repo")} of={repos} value={filter.repo} />
                </FilterRow>
              </div>
            )}
            {data.counts && <Filters className="shrink-0 px-1" counts={data.counts} />}
          </>
        )}
        {/* What opens beside takes the room of the days, and where they are over the list it would move it. */}
        <Days {...props} button={!phone} className={phone ? undefined : cn("shrink-0 @min-[960px]/page:hidden", work && "hidden")} />
        <div>
          {data.releases ? (
            <>
              {day && !waited && <None says={t("history.noneDayFilter")} />}
              {data.releases.map((r) => (
                <Release key={r.repo} release={r} today={today} />
              ))}
              {!data.releases.length && <Nothing>{t(filter.q || filter.repo ? "history.none" : "history.toRelease.none")}</Nothing>}
            </>
          ) : day ? (
            <Chosen data={data} day={day} narrowed={narrowed} shown={shown} today={today} />
          ) : !days.length && !more ? (
            narrowed || project ? (
              <Nothing>{t("history.none")}</Nothing>
            ) : (
              <Nothing hint={t("history.emptyHint")}>{t("history.empty")}</Nothing>
            )
          ) : (
            shown.sections.map((s) =>
              s.where === "new" ? (
                <News key={s.where} rest={shown.sections.length > 1} section={s} since={since} today={today} whole={reached && !narrowed} />
              ) : (
                <Day key={s.where} section={s} today={today} />
              ),
            )
          )}
          {!data.releases && more && <Older asks={false} bringing={bringing} load={() => loadOlder(data, address, project)} n={days.length} />}
        </div>
      </div>
      {!phone && <Rail {...props} className="hidden @min-[960px]/page:block" go={go} />}
    </div>
  );
}

interface NewsProps {
  section: Section;
  since: number;
  rest: boolean;
  today: string;
  // whole says all of it is here: until then it does not say how much it is.
  whole: boolean;
}

// News is what ended since the user was last at the history.
function News({ section, since, rest, today, whole }: NewsProps) {
  const sum = useMemo(() => sumOf(section.rows), [section.rows]);
  const says = { since: sinceSays(since) };
  const none = whole && !section.rows.length;
  const title = whole && sum.works ? t("history.new", { ...says, what: tn("history.works", sum.works) }) : t(none ? "history.new.none" : "history.new.things", says);
  return (
    <section data-chosen="" data-new="">
      <Lead sum={whole ? sum : undefined} title={title} whole={whole} />
      <Rows first section={section} today={today} />
      {since > 0 && rest && section.rows.length > 0 && <Seen />}
    </section>
  );
}

interface ChosenProps {
  data: History;
  shown: ReturnType<typeof useDays>;
  day: string;
  today: string;
  narrowed: boolean;
}

// Chosen is the day the user chose, and those before it.
function Chosen({ data, shown: { days, one, sections, reached, bringing }, day, today, narrowed }: ChosenProps) {
  const own = days.find((d) => d.day === day) ?? one;
  const recent = data.recent ?? [];
  const head = own ?? recent.find((d) => d.day === day);
  // A day before the last two weeks with nothing among those brought is asked for alone.
  const here = !!own || (reached && (!!head || !recent.length));
  const rows: HistoryRow[] = own?.rows ?? [];
  const sum = { ...sumOf(rows), ...(!narrowed && head && { cost_usd: head.cost_usd, unpriced: head.unpriced ?? 0 }) };
  return (
    <>
      <button
        className={cn(
          "flex h-app-row w-full cursor-pointer items-center gap-2.5 rounded-app-row px-3 text-app-md text-app-mut hover:bg-app-hov hover:text-app-fg not-phone:mt-2 phone:h-app-touch",
          focus,
        )}
        data-latest=""
        onClick={() => chooseDay("")}
        type="button"
      >
        <ArrowUp className="mx-px size-3.5" />
        {t("history.back")}
      </button>
      <section data-chosen="" data-day={day}>
        <Lead day={day} sum={sum} title={dayName(day, today)} whole={!narrowed} />
        {here && <Rows first section={{ where: day, rows }} today={today} />}
        {here && !rows.length && <None says={t(narrowed ? "history.noneDayFilter" : "history.noneDay")} />}
        {!here && bringing !== "failed" && <Loading />}
      </section>
      {sections
        .filter((s) => s.where < day)
        .map((s) => (
          <Day key={s.where} section={s} today={today} />
        ))}
    </>
  );
}

// HistoryTop is what the history shows, and how to look for something in it. On a phone the header has room for two buttons.
export function HistoryTop({ data, frame }: { data: History; frame: FrameData }) {
  const repos = reposOf(frame, useStored(projectKey));
  const { filtering, month } = useView();
  const phone = usePhone();
  const filter = filterOf(useAddress());
  if (phone)
    return (
      <>
        <FilterTop clear={() => go({ filter: filter.filter })} on={!!filter.q || !!filter.repo} open={filtering} show={showFilter} />
        <button
          aria-label={t("history.month")}
          aria-pressed={month}
          className={cn(touchButton, focus, "aria-pressed:bg-app-sel aria-pressed:text-app-fg")}
          data-month-button=""
          onClick={() => showMonth(!month)}
          type="button"
        >
          <CalendarDays />
        </button>
      </>
    );
  return (
    <>
      {data.counts && <Filters className="ms-3 min-w-0" counts={data.counts} />}
      <span className="flex-1" />
      <div className="flex min-w-0 shrink-0 items-center gap-1.5" data-filter="" role="search">
        {(repos.length > 1 || filter.repo) && (
          <Pick
            all={t("prs.repo")}
            className="h-app-row max-w-40 min-w-0 cursor-pointer field-sizing-content rounded-app-row px-2 text-app-md text-app-mut hover:bg-app-hov hover:text-app-fg data-on:bg-app-sel data-on:text-app-fg"
            go={(repo) => go({ ...filter, repo })}
            label={t("prs.repo")}
            of={repos}
            value={filter.repo}
          />
        )}
        <label className="flex h-app-row w-60 min-w-0 items-center gap-2 max-[1400px]:w-42 rounded-app-row bg-app-soft px-2.5 text-app-mut focus-within:outline-2 focus-within:outline-app-blue">
          <SearchIcon className="size-3.75 shrink-0" />
          <Words
            className="w-full min-w-0 bg-transparent text-app-fg text-app-md outline-none placeholder:text-app-mut"
            go={(q) => go({ ...filter, q })}
            label={t("history.words")}
            q={filter.q}
          />
        </label>
      </div>
    </>
  );
}
