import { ChevronLeft, ChevronRight, FileText, GitMerge, GitPullRequest, Moon, Package, ShieldCheck, Tag, type LucideIcon } from "lucide-react";
import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useData } from "~/data/api";
import { calendarPath, filterOf, historyAddress, type History, type HistoryCalendar, type HistoryHead } from "~/data/history";
import { prsAddress } from "~/data/prs";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { usePhone } from "~/work/phone";
import { count } from "./HistoryFound";
import { awayDay, capital, chooseDay, dateOf, dayName, daysAfter, dayWords, leftOnly, toReleaseName, useListed, useView, type Look } from "./historyView";
import { focus, iconButton } from "./look";
import { Older } from "./Older";
import { Mark } from "./ProjectMark";
import { StateIcon, standingOfKind } from "./StateIcon";

// The days of the history, each with what it was about, to enter any of them, and the month to go to one further back.

const letter = new Intl.DateTimeFormat(locale, { weekday: "narrow", timeZone: "UTC" });
const month = new Intl.DateTimeFormat(locale, { month: "long", timeZone: "UTC" });
const monthAndYear = new Intl.DateTimeFormat(locale, { month: "long", year: "numeric", timeZone: "UTC" });

const monthOf = (day: string, today: string) => capital((day.slice(0, 4) === today.slice(0, 4) ? month : monthAndYear).format(dateOf(day)));
// mondayOf is the first day of the week of a day.
const mondayOf = (day: string) => daysAfter(day, -((dateOf(day).getUTCDay() + 6) % 7));

const shades = ["bg-app-heat-0 text-app-mut", "bg-app-heat-1 text-app-fg", "bg-app-heat-2 text-app-fg", "bg-app-heat-3 text-app-fg", "bg-app-heat-4 text-app-heat-on"];
// shadeOf is how dark a day is beside the one with the most, which has some works at least to be the darkest.
const shadeOf = (works: number, most: number) => (works ? 1 + Math.min(3, Math.floor((4 * works) / (Math.max(most, 8) + 1))) : 0);

interface Props {
  data: History;
  project: string;
  look: Look;
  today: string;
}

function DayCell({ day, head, most, chosen, today }: { day: string; head?: HistoryHead; most: number; chosen: string; today: string }) {
  const { works = 0, failed = 0 } = head ?? {};
  const future = day > today;
  const says = [works > failed && tn("history.bar", works - failed), failed > 0 && tn("history.failed", failed)].filter(Boolean).join(", ");
  const label = [dayName(day, today), says].filter(Boolean).join(": ");
  return (
    <button
      aria-label={label}
      aria-pressed={day === chosen}
      className={cn(
        "relative grid h-7.5 cursor-pointer place-items-center rounded-app-badge text-app-sm tabular-nums disabled:cursor-default phone:h-app-touch phone:text-app",
        future ? "text-app-mut opacity-60" : cn(shades[shadeOf(works, most)], "hover:shadow-[0_0_0_1.5px_var(--app-mut)]"),
        "aria-pressed:shadow-[0_0_0_2px_var(--app-bg),0_0_0_3.5px_var(--app-fg)]",
        focus,
        "focus-visible:outline-offset-3",
      )}
      data-day-cell={day}
      data-shade={future ? undefined : shadeOf(works, most)}
      disabled={future}
      onClick={() => chooseDay(day)}
      title={label}
      type="button"
    >
      {Number(day.slice(8))}
      {failed > 0 && <i aria-hidden="true" className="absolute end-0.75 top-0.75 size-1.5 rounded-full bg-app-chart-red ring-[1.5px] ring-app-bg" />}
    </button>
  );
}

// Month is the calendar: each day darker the more ended in it, with a dot when something did not work out.
function Month({ data, project, look, today }: Props) {
  const chosen = look.is === "day" ? look.day : "";
  // It shows the month of the day chosen until the user passes to another.
  const [passed, pass] = useState({ from: "", to: "" });
  const at = passed.to && passed.from === chosen ? passed.to : (chosen || today).slice(0, 7);
  const start = at + "-01";
  const from = mondayOf(start);
  const next = daysAfter(start, 31).slice(0, 7);
  const weeks = Math.ceil((dateOf(next + "-01").getTime() - dateOf(from).getTime()) / 86_400_000 / 7);
  const { data: asked } = useData<HistoryCalendar>(calendarPath(from, daysAfter(from, weeks * 7 - 1), project));
  const [heads, most] = useMemo(() => {
    const all = new Map([...(asked?.days ?? []), ...(data.recent ?? [])].map((d) => [d.day, d]));
    return [all, Math.max(0, ...[...all.values()].map((d) => d.works))];
  }, [asked, data.recent]);
  const days = Array.from({ length: weeks * 7 }, (_, i) => daysAfter(from, i));
  const go = (to: string) => pass({ from: chosen, to });
  const arrow = cn(iconButton, focus, "disabled:cursor-default disabled:opacity-42 phone:size-app-touch");
  return (
    <section aria-label={t("history.calendar")} className="mx-3 mt-1.5 mb-3 border-app-line border-b pb-4 phone:mx-2" data-month={at}>
      <div className="mb-2 flex min-h-5 items-center gap-1.5 font-semibold text-app-md">
        <h3>{monthOf(start, today)}</h3>
        <span className="-my-1 -me-1.5 ms-auto flex">
          <button
            aria-label={t("history.month.before")}
            className={arrow}
            disabled={!!asked && asked.first >= start}
            onClick={() => go(daysAfter(start, -1).slice(0, 7))}
            type="button"
          >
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

const entry = cn("rounded-app-card hover:bg-app-hov aria-[current=true]:bg-app-sel", focus, "focus-visible:-outline-offset-2");

// Place is what the list has besides the days.
function Place({ icon: Icon, name, says, on, to, is, blue }: { icon: LucideIcon; name: string; says?: string; on: boolean; to: string; is: string; blue?: boolean }) {
  return (
    <a aria-current={on || undefined} className={cn("flex h-9 items-center gap-3 px-3 font-medium phone:h-app-touch phone:px-2", entry)} data-place={is} {...link(to)}>
      <Icon aria-hidden="true" className="mx-px size-4 shrink-0 text-app-mut" />
      <span className="min-w-0 truncate">{name}</span>
      {says && <span className={cn("ms-auto shrink-0 text-app-sm tabular-nums", blue ? "text-app-blue" : "font-normal text-app-mut")}>{says}</span>}
    </a>
  );
}

const Count = ({ icon, n, says, red }: { icon: ReactNode; n: string | number; says: string; red?: boolean }) => (
  <span className={cn("inline-flex min-w-0 items-center gap-1 [&>svg]:size-3.25 [&>svg]:shrink-0", red && "text-app-red")} title={says}>
    {icon}
    <span aria-hidden="true" className="truncate">
      {n}
    </span>
    <span className="sr-only">{says}</span>
  </span>
);

// Counts are what a day adds up to, in the room there is for it.
function Counts({ of: d }: { of: HistoryHead }) {
  const { merged = 0, reviews = 0, reports = 0, versions = [], failed } = d;
  return (
    <span className="ms-auto flex min-w-0 items-center gap-2.5" data-counts="">
      {merged > 0 && <Count icon={<GitMerge />} n={merged} says={tn("history.sum.merged", merged)} />}
      {reviews > 0 && <Count icon={<ShieldCheck />} n={reviews} says={tn("history.sum.reviews", reviews)} />}
      {reports > 0 && <Count icon={<FileText />} n={reports} says={tn("history.sum.report", reports)} />}
      {versions.length > 0 && <Count icon={<Tag />} n={versions[0]} says={tn("history.sum.versions", versions.length, { names: versions.join(", ") })} />}
      {failed > 0 && <Count icon={<StateIcon standing={standingOfKind("failed")} />} n={failed} red says={tn("history.failed", failed)} />}
    </span>
  );
}

function DayItem({ head: d, on, today, waits, alone }: { head: HistoryHead; on: boolean; today: string; waits: number; alone: boolean }) {
  const [name] = dayWords(d.day, today);
  const projects = d.projects ?? [];
  const shown = projects.length > 3 ? projects.slice(0, 2) : projects;
  const says = d.about || d.top;
  return (
    <a
      aria-current={on || undefined}
      className={cn("grid grid-cols-[30px_1fr] gap-x-2.5 px-3 pt-2.25 pb-2.5 phone:px-2", entry)}
      data-listed={d.day}
      title={dayName(d.day, today)}
      {...link(historyAddress({}, { day: d.day }))}
    >
      <span className="font-semibold text-app-lg leading-5 tabular-nums">{Number(d.day.slice(8))}</span>
      <span className="min-w-0">
        <span className="flex items-center gap-2 font-medium leading-5">
          {name}
          {waits > 0 && (
            <span className="ms-auto flex items-center gap-1.5 text-app-blue text-app-sm" data-waits="">
              <i aria-hidden="true" className="size-1.75 rounded-full bg-app-blue" />
              {tn("history.waitsYou", waits)}
            </span>
          )}
        </span>
        <span className="block truncate text-app-md text-app-mut" data-about="">
          {says ? unmarked(says) : d.things ? t("history.day.small") : t("history.day.none")}
        </span>
        {!!(d.things || d.works) && (
          <span className="mt-1.5 flex min-h-4.5 items-center gap-1 text-app-mut text-app-sm tabular-nums">
            {!alone && shown.map((p) => <Mark key={p} name={p} />)}
            {!alone && projects.length > shown.length && <span>+{projects.length - shown.length}</span>}
            <Counts of={d} />
          </span>
        )}
      </span>
    </a>
  );
}

// Where the list was, for who goes back to it from a day on a phone.
let listAt = 0;

// HistoryDays is the list of the days, by weeks and then by months, with what ended while the user was away first.
export function HistoryDays({ data, project, look, today, className }: Props & { className?: string }) {
  const { month: showing } = useView();
  const phone = usePhone();
  const { heads, more, bringing, load } = useListed(data, project, look.day);
  const box = useRef<HTMLDivElement>(null);
  const { filter } = filterOf(useAddress());
  // On a phone the list is another page: none of its days is shown.
  const on = phone ? undefined : look.is;
  const chosen = on === "day" ? look.day : "";
  useLayoutEffect(() => {
    if (phone) box.current!.scrollTop = listAt;
  }, [phone]);
  // A day chosen by the month or by an address comes into sight.
  useLayoutEffect(() => {
    if (chosen) box.current!.querySelector(`[data-listed="${chosen}"]`)?.scrollIntoView?.({ block: "nearest" });
  }, [chosen, heads.length]);
  const week = mondayOf(today);
  const groupOf = (day: string) => (day >= week ? t("history.week.this") : day >= daysAfter(week, -7) ? t("history.week.last") : monthOf(day, today));
  const { to_release: toRelease = 0, after_deploy: left = 0 } = data.counts ?? {};
  return (
    <nav
      aria-label={t("history.days")}
      className={cn("overflow-y-auto p-2 pb-6 not-phone:w-76 not-phone:shrink-0 not-phone:border-app-line not-phone:border-e phone:flex-1", className)}
      data-days=""
      onScroll={() => (listAt = box.current!.scrollTop)}
      ref={box}
    >
      {showing && <Month data={data} look={look} project={project} today={today} />}
      {look.news && (
        <Place
          blue
          icon={Moon}
          is="new"
          name={t("history.away")}
          on={on === "new"}
          says={look.waits.length ? tn("history.waitsYou", look.waits.length) : undefined}
          to={historyAddress({}, { day: awayDay })}
        />
      )}
      {(toRelease > 0 || left > 0 || filter === "to_release") && (
        <Place
          icon={Package}
          is="to_release"
          name={toReleaseName(data.counts)}
          on={on === "waits"}
          says={leftOnly(data.counts) ? count.format(left) : [count.format(toRelease), left > 0 && tn("history.left", left)].filter(Boolean).join(" · ")}
          to={historyAddress({ filter: "to_release" })}
        />
      )}
      {(!!data.pulls || on === "pulls") && (
        <Place icon={GitPullRequest} is="pulls" name={t("prs.all")} on={on === "pulls"} says={count.format(data.pulls ?? 0)} to={prsAddress()} />
      )}
      {heads.map((d, i) => {
        const group = groupOf(d.day);
        return (
          <div key={d.day}>
            {(!i || group !== groupOf(heads[i - 1].day)) && <h2 className="px-3 pt-3.5 pb-1.5 font-medium text-app-mut text-app-sm phone:px-2">{group}</h2>}
            <DayItem alone={!!project} head={d} on={d.day === chosen} today={today} waits={d.day === today ? look.waits.length : 0} />
          </div>
        );
      })}
      {more && <Older bringing={bringing} load={load} n={heads.length} />}
    </nav>
  );
}
