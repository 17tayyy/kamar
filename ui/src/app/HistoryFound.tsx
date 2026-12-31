import { Check } from "lucide-react";
import { useLayoutEffect, useRef } from "react";
import { dismiss, toast } from "~/components/Toast";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { FrameData } from "~/data/frame";
import { filterOf, filters, historyAddress, type Filter, type History, type HistoryDay, type HistoryRelease } from "~/data/history";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { navigate, query, useAddress } from "~/router";
import { at as whenIs, shortRepo, usd } from "~/work/format";
import { usePhone } from "~/work/phone";
import { FilterRow, Pick } from "./Filter";
import { bandsOf, sumOf } from "./historyBands";
import { chooseDay, dateOf, dayName, daysAfter, dayWords, loadOlder, useView, type Look } from "./historyView";
import { Bands, Heading, Row } from "./HistoryRows";
import { focus, rise } from "./look";
import { Older } from "./Older";
import { ProjectMark } from "./ProjectMark";

// What a filter or some words find in the history, by days, and what waits for a release, by repository.

export const Nothing = ({ children, hint }: { children: string; hint?: string }) => (
  <div className="mx-3 mt-6 rounded-app-main border border-app-line2 border-dashed px-4 py-8 text-center text-app-mut" data-empty="">
    <p>{children}</p>
    {hint && <p className="mt-1 text-app-md">{hint}</p>}
  </div>
);

// count writes a number as those of a list go: 704, or 1.204.
export const count = new Intl.NumberFormat(locale, { useGrouping: "always" });

export const reposOf = (frame: FrameData, project: string) => frame.projects.filter((p) => !project || p.name === project).flatMap((p) => p.repos);

// go changes the filter and keeps the day the page had, for it to be there once the filter is off.
export function go(filter: Filter) {
  navigate(historyAddress(filter, { day: query("day"), work: query("work"), on: query("on") }), true);
}

interface PillsProps<T extends string> {
  label: string;
  of: { is: T; name: string; n?: number }[];
  on: T;
  go: (is: T) => void;
  className?: string;
}

// Pills are the kinds a list can be narrowed to, one of them pressed.
export function Pills<T extends string>({ label, of, on, go, className }: PillsProps<T>) {
  const room = useRef<HTMLDivElement>(null);
  // The one pressed is in sight where not all fit.
  useLayoutEffect(() => {
    const pressed = room.current?.querySelector("[aria-pressed=true]");
    if (!pressed) return;
    const [all, its] = [room.current!.getBoundingClientRect(), pressed.getBoundingClientRect()];
    if (its.left < all.left || its.right > all.right - 24) room.current!.scrollLeft += its.left - all.left - (all.width - its.width) / 2;
  }, [on]);
  return (
    <div className={cn("overflow-x-auto [mask-image:linear-gradient(to_right,#000_calc(100%-20px),transparent)] [scrollbar-width:none]", className)} ref={room}>
      <div aria-label={label} className="flex w-max gap-0.5 pe-5" role="group">
        {of.map(({ is, name, n }) => (
          <button
            aria-pressed={on === is}
            className={cn("group flex h-7 cursor-pointer items-center rounded-app-row phone:h-app-touch", focus, "focus-visible:-outline-offset-2")}
            data-history-filter={is}
            key={is}
            onClick={() => go(is)}
            type="button"
          >
            <span className="flex h-7 items-center gap-1.5 whitespace-nowrap rounded-app-row px-2.5 text-app-md text-app-mut group-hover:bg-app-hov group-hover:text-app-fg group-aria-pressed:bg-app-sel group-aria-pressed:font-medium group-aria-pressed:text-app-fg phone:h-9 phone:px-3">
              {name}
              {n !== undefined && <span className="font-normal text-app-mut text-app-sm tabular-nums">{count.format(n)}</span>}
            </span>
          </button>
        ))}
      </div>
    </div>
  );
}

function Filters({ counts, className }: { counts: History["counts"]; className?: string }) {
  const filter = filterOf(useAddress());
  const shown = filters.filter((f) => (counts?.[f] ?? 0) > 0 || filter.filter === f);
  return (
    <Pills
      className={className}
      go={(f) => go({ ...filter, filter: f })}
      label={t("history.filters")}
      of={[{ is: "all" as const, name: t("history.all") }, ...shown.map((f) => ({ is: f, name: t(`history.filter.${f}`), n: counts?.[f] ?? 0 }))]}
      on={filter.filter ?? "all"}
    />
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

const short = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });

// whenOf is the day of something in a sentence: today, yesterday or its date.
function whenOf(iso: string, today: string) {
  const at = new Date(iso);
  const day = new Date(at.getTime() - at.getTimezoneOffset() * 60_000).toISOString().slice(0, 10);
  return day >= daysAfter(today, -1) ? dayName(day > today ? today : day, today).toLowerCase() : t("history.waits.on", { day: short.format(dateOf(day)) });
}

// Release is what waits for the next version of a repository: its pull requests and what is left to do for it.
function Release({ release: r, today }: { release: HistoryRelease; today: string }) {
  const n = r.rows.reduce((all, x) => all + (x.pulls?.length ?? 1), 0);
  const waits = r.since && tn("history.waits", n, { when: whenOf(r.since, today) });
  return (
    <section className="pb-2" data-release={r.repo}>
      <Heading
        end={r.since && <span className="phone:hidden">{waits}</span>}
        icon={<ProjectMark name={r.project} />}
        name={shortRepo(r.repo)}
        says={
          <>
            <time dateTime={r.after_at} title={whenIs(r.after_at)}>
              {r.after_at ? t("history.after.out", { name: r.after, when: whenOf(r.after_at, today) }) : t("history.after", { name: r.after })}
            </time>
            {r.since && <span className="not-phone:hidden"> · {waits}</span>}
          </>
        }
      />
      <div className="pt-1">
        {r.rows.map((x) => (
          <Row dated={today} key={x.key} row={x} />
        ))}
      </div>
      {r.todo.length > 0 && (
        <>
          <h3 className="px-3 pt-3 pb-1 font-semibold text-app-md">{t("history.todo")}</h3>
          <ul>
            {r.todo.map((x) => (
              <li className="flex min-h-app-row items-start gap-2.5 px-3 py-1.5 phone:min-h-app-touch phone:px-2 phone:items-center" key={x.item}>
                <button
                  aria-label={t("history.todoDone", { what: x.what })}
                  className={cn("group -m-1 grid shrink-0 cursor-pointer place-items-center p-1 phone:-my-2 phone:size-app-touch phone:-ms-2 phone:-me-2.5", focus)}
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

// Day is one of those with something that was found. Its heading opens it whole.
function Day({ day: d, today }: { day: HistoryDay; today: string }) {
  const { works, cost_usd, failed } = sumOf(d.rows);
  const { filter } = filterOf(useAddress());
  const [name, date] = dayWords(d.day, today);
  return (
    <section className="pt-4" data-day={d.day}>
      <h3>
        <button
          className={cn(
            "flex w-full cursor-pointer flex-wrap items-baseline gap-x-2 rounded-app-row px-3 py-1.5 text-start text-app-md text-app-mut hover:bg-app-hov phone:min-h-app-touch phone:px-2 phone:py-2",
            focus,
          )}
          data-choose={d.day}
          onClick={() => chooseDay(d.day)}
          title={t("history.choose")}
          type="button"
        >
          <span className="font-semibold text-app-fg text-app-lg">{name}</span>
          {date}
          <span className="ms-auto tabular-nums phone:basis-full" data-head="">
            {works > 0 && tn("history.works", works)}
            {cost_usd !== undefined && (
              <span title={t("history.cost")}>
                {works > 0 && " · "}
                {usd(cost_usd)}
              </span>
            )}
            {failed > 0 && filter !== "failed" && (
              <>
                {" · "}
                <span className="text-app-red">{tn("history.failed", failed)}</span>
              </>
            )}
          </span>
        </button>
      </h3>
      <Bands bands={bandsOf(d.rows)} where={d.day} />
    </section>
  );
}

interface Props {
  data: History;
  frame: FrameData;
  project: string;
  look: Look;
  today: string;
}

// quietPick is a choice beside the pills, which shows once something is chosen.
export const quietPick =
  "h-app-row max-w-55 min-w-0 cursor-pointer field-sizing-content rounded-app-row px-2 text-app-md text-app-mut hover:bg-app-hov hover:text-app-fg data-on:bg-app-sel data-on:text-app-fg";

export function FoundPage({ data, frame, project, look, today }: Props) {
  const address = useAddress();
  const phone = usePhone();
  const filter = filterOf(address);
  const { filtering } = useView();
  const { days, more, bringing } = look.found;
  const repos = reposOf(frame, project);
  const pick = (repos.length > 1 || filter.repo) && (
    <Pick
      all={t("prs.allRepos")}
      className={phone ? undefined : quietPick}
      go={(repo) => go({ ...filter, filter: filter.filter ?? "all", repo })}
      label={t("prs.repo")}
      of={repos}
      value={filter.repo}
    />
  );
  return (
    <section className={rise} data-look={look.is}>
      {phone && (filtering || filter.q || filter.repo) && (
        <FilterRow go={(q) => go({ ...filter, filter: filter.filter ?? "all", q })} label={t("history.words")} on={!!filter.q || !!filter.repo} q={filter.q}>
          {pick}
        </FilterRow>
      )}
      <div className="flex items-center gap-2 px-1 pt-3 phone:pt-1.5">
        <Filters className="min-w-0 flex-1" counts={data.counts} />
        {!phone && pick}
      </div>
      {look.is === "waits" ? (
        <>
          {data.releases!.map((r) => (
            <Release key={r.repo} release={r} today={today} />
          ))}
          {!data.releases!.length && <Nothing>{t(filter.q || filter.repo ? "history.none" : "history.toRelease.none")}</Nothing>}
        </>
      ) : (
        <>
          {days.map((d) => (
            <Day day={d} key={d.day} today={today} />
          ))}
          {!days.length && !more && <Nothing>{t("history.none")}</Nothing>}
          {more && <Older bringing={bringing} load={() => loadOlder(data, address, project)} n={days.length} />}
        </>
      )}
    </section>
  );
}
