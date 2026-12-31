import { CalendarDays, ChevronLeft, ChevronRight } from "lucide-react";
import { useMemo, useState } from "react";
import { useData } from "~/data/api";
import { calendarPath, filterOf, isRow, type Filter, type History, type HistoryCalendar, type HistoryHead } from "~/data/history";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress, useQuery } from "~/router";
import { shortRepo, whyText, whyWords } from "~/work/format";
import { capital, chooseDay, dateOf, dayName, openAt, showMonth, standingOfKind, useView } from "./historyView";
import { titleOf } from "./HistoryRows";
import { focus, iconButton } from "./look";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";

// What goes beside the history: the days, to go to any of them, what waits for a version and what did not work out.

const letter = new Intl.DateTimeFormat(locale, { weekday: "narrow", timeZone: "UTC" });
const month = new Intl.DateTimeFormat(locale, { month: "long", timeZone: "UTC" });
const monthAndYear = new Intl.DateTimeFormat(locale, { month: "long", year: "numeric", timeZone: "UTC" });
const short = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });

const daysAfter = (day: string, n: number) => new Date(dateOf(day).getTime() + n * 86_400_000).toISOString().slice(0, 10);
const range = (from: string, n: number) => Array.from({ length: n }, (_, i) => daysAfter(from, i));

const shades = ["bg-app-heat-0 text-app-mut", "bg-app-heat-1 text-app-fg", "bg-app-heat-2 text-app-fg", "bg-app-heat-3 text-app-fg", "bg-app-heat-4 text-app-heat-on"];
// shadeOf is how dark a day is beside the one with the most, which has some works at least to be the darkest.
const shadeOf = (works: number, most: number) => (works ? 1 + Math.min(3, Math.floor((4 * works) / (Math.max(most, 8) + 1))) : 0);

interface DaysProps {
  data: History;
  project: string;
  chosen: string;
  today: string;
}

// useHeads are what these days add up to: those of the last two weeks came with the page, and the rest are asked for.
function useHeads({ data, project }: DaysProps, from: string, to: string, always = false) {
  const has = !!data.recent?.length && from >= data.recent[0].day;
  const { data: asked } = useData<HistoryCalendar>(has && !always ? null : calendarPath(from, to, project));
  return useMemo(() => {
    const heads = new Map<string, HistoryHead>();
    for (const d of [...(asked?.days ?? []), ...(data.recent ?? [])]) heads.set(d.day, d);
    return { heads, first: asked?.first, most: Math.max(0, ...[...heads.values()].map((d) => d.works)) };
  }, [asked, data.recent]);
}

function DayCell({ day, head, most, chosen, today, tall }: { day: string; head?: HistoryHead; most: number; chosen: string; today: string; tall?: boolean }) {
  const { filter } = filterOf(useAddress());
  const { works = 0, failed = 0 } = head ?? {};
  const future = day > today;
  const says = [works > failed && tn("history.bar", works - failed), failed > 0 && tn("history.failed", failed)].filter(Boolean).join(", ");
  const label = [dayName(day, today), says].filter(Boolean).join(": ");
  return (
    <button
      aria-label={label}
      aria-pressed={day === chosen}
      className={cn(
        "relative grid cursor-pointer place-items-center rounded-app-badge tabular-nums disabled:cursor-default",
        tall ? "h-9.5 rounded-app-row text-app phone:h-app-touch" : "h-7.5 text-app-sm phone:h-app-touch phone:text-app",
        future ? "text-app-mut opacity-60" : cn(shades[shadeOf(works, most)], "hover:shadow-[0_0_0_1.5px_var(--app-mut)]"),
        "aria-pressed:shadow-[0_0_0_2px_var(--app-bg),0_0_0_3.5px_var(--app-fg)]",
        focus,
        "focus-visible:outline-offset-3",
      )}
      data-day-cell={day}
      data-shade={future ? undefined : shadeOf(works, most)}
      disabled={future}
      // Today is where the page opens. What waits for a version goes to what merged in the day, today too.
      onClick={() => chooseDay(day === today && filter !== "to_release" ? "" : day)}
      title={label}
      type="button"
    >
      {Number(day.slice(8))}
      {failed > 0 && <i aria-hidden="true" className="absolute end-0.75 top-0.75 size-1.5 rounded-full bg-app-chart-red ring-[1.5px] ring-app-bg" />}
    </button>
  );
}

const railHead = "mb-2 flex min-h-5 items-center gap-1.5 font-semibold text-app-md";

// Month is the calendar: each day darker the more ended in it, with a dot when something did not work out.
function Month(props: DaysProps) {
  const { chosen, today } = props;
  // It shows the month of the day chosen until the user passes to another.
  const [passed, pass] = useState({ from: "", to: "" });
  const at = passed.from === chosen ? passed.to : chosen.slice(0, 7);
  const start = at + "-01";
  const from = daysAfter(start, -((dateOf(start).getUTCDay() + 6) % 7));
  const next = daysAfter(start, 31).slice(0, 7);
  const weeks = Math.ceil((dateOf(next + "-01").getTime() - dateOf(from).getTime()) / 86_400_000 / 7);
  const { heads, first, most } = useHeads(props, from, daysAfter(from, weeks * 7 - 1), true);
  const days = range(from, weeks * 7);
  const go = (to: string) => pass({ from: chosen, to });
  const arrow = cn(iconButton, focus, "disabled:cursor-default disabled:opacity-42 phone:size-app-touch");
  return (
    <section aria-label={t("history.calendar")} data-month={at}>
      <div className={railHead}>
        <h3>{capital((at.slice(0, 4) === today.slice(0, 4) ? month : monthAndYear).format(dateOf(start)))}</h3>
        <span className="-my-1 -me-1.5 ms-auto flex">
          <button aria-label={t("history.month.before")} className={arrow} disabled={!!first && first >= start} onClick={() => go(daysAfter(start, -1).slice(0, 7))} type="button">
            <ChevronLeft />
          </button>
          <button aria-label={t("history.month.after")} className={arrow} disabled={next > today.slice(0, 7)} onClick={() => go(next)} type="button">
            <ChevronRight />
          </button>
        </span>
      </div>
      <div className="grid grid-cols-7 gap-1">
        {days.slice(0, 7).map((d) => (
          <span aria-hidden="true" className="text-center text-app-mut text-app-sm leading-5" key={d}>
            {letter.format(dateOf(d))}
          </span>
        ))}
        {days.map((d) => (
          <DayCell chosen={chosen} day={d} head={heads.get(d)} key={d} most={most} today={today} />
        ))}
      </div>
    </section>
  );
}

// Days are the last ones, or those around the one chosen, where the page has no room for the month: it takes their place
// when asked for, and gives it back to the same button.
export function Days({ className, button, ...props }: DaysProps & { className?: string; button?: boolean }) {
  const { chosen, today } = props;
  const { month: whole } = useView();
  const last = chosen > daysAfter(today, -7) ? today : [daysAfter(chosen, 3), today].sort()[0];
  const { heads, most } = useHeads(props, daysAfter(last, -6), last);
  return (
    <div className={cn("flex gap-2 px-3", whole ? "items-start pt-2 pb-1 not-phone:max-w-99" : "items-end pt-1 pb-1.5 not-phone:max-w-110 not-phone:pt-3", className)}>
      {whole ? (
        <div className="min-w-0 flex-1">
          <Month {...props} />
        </div>
      ) : (
        <div aria-label={t("history.week")} className="grid flex-1 grid-cols-7 gap-1.25" role="group">
          {range(daysAfter(last, -6), 7).map((d) => (
            <span className="flex min-w-0 flex-col items-stretch gap-0.75 text-center" key={d}>
              <span aria-hidden="true" className="text-app-mut text-app-sm">
                {letter.format(dateOf(d))}
              </span>
              <DayCell chosen={chosen} day={d} head={heads.get(d)} most={most} tall today={today} />
            </span>
          ))}
        </div>
      )}
      {button && (
        <button
          aria-label={t("history.month")}
          aria-pressed={whole}
          className={cn(iconButton, focus, "aria-pressed:bg-app-sel aria-pressed:text-app-fg", whole ? "-mt-1" : "mb-1.25")}
          data-month-button=""
          onClick={() => showMonth(!whole)}
          title={t(whole ? "history.month.less" : "history.month")}
          type="button"
        >
          <CalendarDays />
        </button>
      )}
    </div>
  );
}

// whenOf is the day of something in a sentence: today, yesterday or its date.
export function whenOf(iso: string, today: string) {
  const at = new Date(iso);
  const day = new Date(at.getTime() - at.getTimezoneOffset() * 60_000).toISOString().slice(0, 10);
  return day >= daysAfter(today, -1) ? dayName(day > today ? today : day, today).toLowerCase() : t("history.waits.on", { day: short.format(dateOf(day)) });
}

// waitsFrom is since when something waits.
export const waitsFrom = (since: string, n: number, today: string) => tn("history.waits", n, { when: whenOf(since, today) });

const entry = cn("-mx-2 flex w-[calc(100%+16px)] cursor-pointer items-start gap-2.5 rounded-app-row px-2 py-1.5 text-start text-app-md hover:bg-app-hov", focus);

function Waits({ data, today, go }: { data: History; today: string; go: (filter: Filter) => void }) {
  const filter = filterOf(useAddress());
  if (!data.waits?.length) return null;
  const n = data.waits.reduce((all, w) => all + w.n, 0);
  return (
    <section data-waits="">
      <h3 className={cn(railHead, "mt-7")}>
        {t("history.filter.to_release")} {n > 0 && <span className="font-normal text-app-mut">{n}</span>}
      </h3>
      {data.waits.map((w) => {
        const on = filter.filter === "to_release" && filter.repo === w.repo;
        return (
          <button
            aria-pressed={on}
            className={cn(entry, "aria-pressed:bg-app-sel")}
            data-wait={w.repo}
            key={w.repo}
            onClick={() => go(on ? {} : { filter: "to_release", repo: w.repo })}
            type="button"
          >
            <span className="mt-px flex shrink-0">
              <ProjectMark name={w.project} />
            </span>
            <span className="min-w-0 flex-1">
              <span className="block truncate font-medium">{shortRepo(w.repo)}</span>
              <span className="block truncate text-app-mut text-app-sm">
                {[w.after && t("history.after.short", { name: w.after }), w.since ? waitsFrom(w.since, w.n, today) : tn("history.left", w.left ?? 0)].filter(Boolean).join(" · ")}
              </span>
            </span>
            {w.n > 0 && <span className="text-app-mut tabular-nums">{w.n}</span>}
          </button>
        );
      })}
    </section>
  );
}

function NotOut({ data }: { data: History }) {
  const address = useAddress();
  const work = useQuery("work");
  if (!data.not_out?.length) return null;
  return (
    <section data-not-out="">
      <h3 className={cn(railHead, "mt-7")}>
        {t("history.filter.failed")} <span className="font-normal text-app-mut">{t("history.inTwoWeeks", { n: data.counts?.failed ?? data.not_out.length })}</span>
      </h3>
      {data.not_out.map((r) => (
        <a
          aria-current={isRow(r, work) || undefined}
          className={cn(entry, "aria-[current=true]:bg-app-sel")}
          data-apart={r.key}
          key={r.key}
          title={titleOf(r)}
          {...link(openAt(address, r))}
        >
          <span className="mx-0.5 flex h-4.5 shrink-0 items-center">
            <StateIcon standing={standingOfKind("failed")} />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate font-medium">{titleOf(r)}</span>
            <span className="block truncate text-app-mut text-app-sm">
              {[r.day && short.format(dateOf(r.day)), r.again ? t("history.again.short") : whyWords(r.why) || whyText(r.why)].filter(Boolean).join(" · ")}
            </span>
          </span>
        </a>
      ))}
    </section>
  );
}

export function Rail({ className, go, ...props }: DaysProps & { className?: string; go: (filter: Filter) => void }) {
  return (
    <aside className={cn("w-app-rail shrink-0 overflow-y-auto border-app-line border-s px-5 pt-5 pb-7 [scrollbar-width:none]", className)} data-rail="">
      <Month {...props} />
      <Waits data={props.data} go={go} today={props.today} />
      <NotOut data={props.data} />
    </aside>
  );
}
