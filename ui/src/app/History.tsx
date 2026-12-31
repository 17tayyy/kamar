import { ArrowLeft, CalendarDays, ListFilter, SearchIcon } from "lucide-react";
import { useLayoutEffect, useRef, useState, type MouseEvent } from "react";
import type { FrameData } from "~/data/frame";
import { dayOf, filterOf, historyAddress, type History } from "~/data/history";
import { isPrsNarrowed, prsOf } from "~/data/prs";
import { t } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, navigate, query, useAddress, useQuery } from "~/router";
import { usePhone } from "~/work/phone";
import { FilterTop, Words } from "./Filter";
import { useSeen } from "./historyAway";
import { AwayPage, DayArrows, DayPage } from "./HistoryDay";
import { HistoryDays } from "./HistoryDays";
import { FoundPage, go, Nothing } from "./HistoryFound";
import { goPulls, PullsPage } from "./HistoryPulls";
import { awayDay, dayIn, dayName, isNarrowed, Marked, pressRow, showFilter, showMonth, todayOf, useHold, useLook, useMarked, useView } from "./historyView";
import { focus, iconButton, touchButton } from "./look";
import { showFiltering, useFiltering } from "./prsView";

// press notes which row was pressed, as another may open the same.
function press(e: MouseEvent) {
  const at = e.target as Element;
  const [row, to] = [at.closest<HTMLElement>("[data-row]"), at.closest("a")];
  if (row && to) pressRow(row.dataset.row, new URL(to.href).searchParams.get("work") ?? "");
}

// HistoryPage is a diary of what kamar did: its days, and beside them the one chosen, whole, what ended while the user was
// away, or what they look for. On a phone the days are a page, and each of them another.
export function HistoryPage({ data, frame }: { data: History; frame: FrameData }) {
  const project = useStored(projectKey);
  const address = useAddress();
  const phone = usePhone();
  const work = useQuery("work");
  const look = useLook(data, address, project);
  const { filtering } = useView();
  // Who comes for one thing, such as from a notification, has not been at the history until they leave it, nor who looks for
  // a pull request.
  const [came] = useState(work);
  useSeen(!look.pulls && (!work || work !== came));
  const marked = useMarked(look, data, work);
  const today = todayOf(data);
  const page = useRef<HTMLDivElement>(null);
  const shown = look.is + (look.is === "day" ? look.day : "") + JSON.stringify(look.pulls?.filter ?? (look.is === "found" || look.is === "waits" ? filterOf(address) : ""));
  const scrolled = useHold(page, look.pulls ? look.pulls.data : look.is === "found" ? look.found.days : (data.releases ?? look.bands), shown);
  // Another day, or another filter, is seen from its top.
  useLayoutEffect(() => {
    page.current?.scrollTo?.({ top: 0 });
  }, [shown]);

  const narrowed = isNarrowed(address);
  if (!narrowed && !project && !data.pulls && !look.pulls && !data.days.length && !data.next && !look.waits.length && !data.recent?.some((d) => d.things))
    return <Nothing hint={t("history.emptyHint")}>{t("history.empty")}</Nothing>;
  const listed = phone && !narrowed && !filtering && !dayOf(address) && !look.pulls;
  const days = <HistoryDays className={cn(!!work && !phone && "@max-[760px]/page:hidden")} data={data} look={look} project={project} today={today} />;
  if (listed)
    return (
      <div className="flex min-h-0 flex-1" data-history="">
        {days}
      </div>
    );
  const props = { data, project, look, today };
  return (
    <div className="@container/page flex min-h-0 flex-1">
      {!phone && days}
      <div
        // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
        className="@container relative flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto px-2 pb-10 text-app phone:pb-6 [overflow-anchor:none]"
        data-history=""
        onClickCapture={press}
        onScroll={scrolled}
        ref={page}
      >
        <Marked value={marked}>
          {look.pulls ? (
            <PullsPage frame={frame} project={project} pulls={look.pulls} />
          ) : look.is === "found" || look.is === "waits" || (phone && filtering) ? (
            <FoundPage {...props} frame={frame} />
          ) : look.is === "new" ? (
            <AwayPage look={look} />
          ) : (
            <DayPage {...props} phone={phone} />
          )}
        </Marked>
      </div>
    </div>
  );
}

const MonthButton = ({ className }: { className: string }) => {
  const { month } = useView();
  return (
    <button
      aria-label={t(month ? "history.month.less" : "history.month")}
      aria-pressed={month}
      className={cn(className, focus, "aria-pressed:bg-app-sel aria-pressed:text-app-fg")}
      data-month-button=""
      onClick={() => showMonth(!month)}
      title={t(month ? "history.month.less" : "history.month")}
      type="button"
    >
      <CalendarDays />
    </button>
  );
};

// off takes any filter off, back to the day the page had.
const off = () => navigate(historyAddress({}, { day: query("day"), work: query("work"), on: query("on") }), true);

// HistoryTop is how to look for something in the history, and the month. On a phone the header has room for two buttons.
export function HistoryTop() {
  const { filtering } = useView();
  const phone = usePhone();
  const address = useAddress();
  const filter = filterOf(address);
  const narrowed = isNarrowed(address);
  const pulls = prsOf(address);
  if (phone)
    return (
      <>
        <FilterTop
          clear={off}
          on={narrowed}
          open={filtering}
          show={(open) => {
            showFilter(open);
            if (open && !narrowed) go({ filter: "all" });
            else if (!open) off();
          }}
        />
        {!narrowed && <MonthButton className={touchButton} />}
      </>
    );
  return (
    <>
      <span className="flex-1" />
      <div className="flex min-w-0 shrink-0 items-center gap-1.5" data-filter="" role="search">
        <label className="flex h-app-row w-66 min-w-0 items-center gap-2 rounded-app-row bg-app-soft px-2.5 text-app-mut focus-within:outline-2 focus-within:outline-app-blue">
          <SearchIcon className="size-3.75 shrink-0" />
          <Words
            className="w-full min-w-0 bg-transparent text-app-fg text-app-md outline-none placeholder:text-app-mut"
            go={(q) => (pulls ? goPulls({ ...pulls, q }) : q || filter.filter || filter.repo ? go({ ...filter, q }) : off())}
            key={pulls ? "pulls" : "history"}
            label={t(pulls ? "prs.words" : "history.words")}
            q={(pulls ?? filter).q}
          />
        </label>
        {/* All the pull requests have their filters in sight. */}
        {!pulls && (
          <button
            aria-label={t(narrowed ? "prs.unfilter" : "prs.filter")}
            aria-pressed={narrowed}
            className={cn(iconButton, focus, "aria-pressed:bg-app-sel aria-pressed:text-app-fg")}
            data-filter-button=""
            onClick={() => (narrowed ? off() : go({ filter: "all" }))}
            title={t(narrowed ? "prs.unfilter" : "prs.filter")}
            type="button"
          >
            <ListFilter />
          </button>
        )}
        <MonthButton className={iconButton} />
      </div>
    </>
  );
}

// HistoryHead is the header of a phone in a day, or in all the pull requests, which are pages of their own: the way back to
// the days, and to those beside or to how to look for one.
export function HistoryHead({ data, address }: { data: History; address: string }) {
  const project = useStored(projectKey);
  const day = dayIn(data, address);
  const today = todayOf(data);
  const pulls = prsOf(address);
  const filtering = useFiltering();
  const narrowed = !!pulls && isPrsNarrowed(pulls);
  return (
    <header className="flex h-app-top shrink-0 items-center gap-0.5 ps-1 pe-1" data-day-head="">
      <a aria-label={t("history.back")} className={cn(touchButton, focus)} {...link("/tasks")}>
        <ArrowLeft />
      </a>
      <h1 className="min-w-0 truncate font-semibold text-app-xl">{pulls ? t("prs.all") : dayOf(address) === awayDay ? t("history.away") : dayName(day || today, today)}</h1>
      {pulls ? (
        <span className="ms-auto flex items-center">
          <FilterTop clear={() => goPulls({ state: pulls.state })} on={narrowed} open={filtering} show={showFiltering} />
        </span>
      ) : (
        day && <DayArrows className="ms-auto" data={data} day={day} project={project} />
      )}
    </header>
  );
}

// isApart says whether an address of the history is that of a day, of what is new or of all the pull requests, and not of
// the days.
export const isApart = (address: string) => !!prsOf(address) || (!!dayOf(address) && !isNarrowed(address));
