import { CalendarClock, Check, CircleX, Ellipsis, Eye, LoaderCircle, Minus, Plus, type LucideIcon } from "lucide-react";
import { useEffect } from "react";
import { closeMenu, contextMenu, openMenu } from "~/components/work/ContextMenu";
import { again } from "~/data/api";
import { autoAddress, editAddress, idOf, ofProject, type Auto, type AutoDay, type AutoDue, type AutoItem, type AutoSchedule, type Bar } from "~/data/auto";
import type { FrameData } from "~/data/frame";
import { locale, t } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, navigate, useQuery } from "~/router";
import { usePhone } from "~/work/phone";
import { Bars, Dot, Projects, StartChip, Switch } from "./AutoBits";
import { actionsOfAuto, dateOf, dayText, hourOf, runSays, switchOn, whenSays } from "./autoView";
import { BoardMenu } from "./BoardMenu";
import { focus, iconButton, mainButton } from "./look";

const box = "overflow-hidden rounded-app-card border border-app-line bg-app-card shadow-app";
const weekday = new Intl.DateTimeFormat(locale, { weekday: "short", timeZone: "UTC" });

const marks: Record<Bar, [LucideIcon, string]> = {
  good: [Check, "text-app-green"],
  nothing: [Minus, "text-app-mut"],
  flaky: [Check, "text-app-amber"],
  going: [LoaderCircle, "text-app-blue"],
  bad: [CircleX, "text-app-red"],
};

function Due({ due: d, name, daily }: { due: AutoDue; name: string; daily: boolean }) {
  const [work, of] = [useQuery("work"), useQuery("of")];
  const id = "schedule:" + d.schedule;
  const hour = d.every ? t("auto.everyHours", { n: parseInt(d.every, 10) }) : hourOf(d);
  const [Icon, color] = d.run ? marks[d.run.bar] : [];
  return (
    <a
      aria-current={work === id || of === id || undefined}
      className={cn(
        "flex h-5.75 w-full min-w-0 items-center gap-1.25 rounded-[5px] px-1.5 font-medium text-app-xs hover:bg-app-hov aria-[current=true]:ring-1 aria-[current=true]:ring-app-fg phone:h-9",
        d.run || daily ? "text-app-mut" : "bg-app-gray-soft text-app-fg2",
        focus,
      )}
      data-due={d.schedule}
      title={[name, d.run ? `${hourOf(d)}: ${runSays(d.run)}` : hour].join("\n")}
      {...link(autoAddress({ work: id }))}
    >
      {Icon && <Icon aria-hidden="true" className={cn("size-2.75 shrink-0", color)} data-bar={d.run!.bar} />}
      <span className="shrink-0 tabular-nums">{hour}</span>
      <span className="truncate @max-[760px]:sr-only phone:not-sr-only! phone:truncate!">{name}</span>
      {d.run && <span className="sr-only">{runSays(d.run)}</span>}
    </a>
  );
}

function Week({ week, data }: { week: AutoDay[]; data: Auto }) {
  const of = new Map(data.schedules.map((s) => [s.id, s]));
  const daily = ({ when: { kind, days, every } }: AutoSchedule) => (kind === "week" ? days?.length === 7 : kind === "every" && (every === "1d" || !!every?.endsWith("h")));
  return (
    <section aria-label={t("auto.week")} className={cn(box, "grid grid-cols-7 phone:flex phone:overflow-x-auto [scrollbar-width:none]")} data-week="">
      {week.map((d, i) => (
        <div
          className={cn(
            "relative flex min-h-23 min-w-0 flex-col gap-1 border-app-line border-s px-1.75 pt-2 pb-2.25 first:border-s-0 phone:shrink-0 phone:basis-29.5",
            !i && "bg-app-soft",
          )}
          data-day={d.day}
          key={d.day}
        >
          <h3 className="px-0.75 pb-0.5 text-app-mut text-app-xs">
            {i ? weekday.format(dateOf(d.day)) : <b className="font-semibold text-app-fg">{t("auto.today")}</b>} {Number(d.day.slice(8))}
          </h3>
          {d.due.map((e) => {
            const s = of.get(e.schedule);
            return s && <Due daily={daily(s)} due={e} key={e.schedule + e.at} name={s.name} />;
          })}
        </div>
      ))}
    </section>
  );
}

function Row({ item, today, frame }: { item: AutoItem; today: string; frame: FrameData }) {
  const [work, from] = [useQuery("work"), useQuery("of")];
  const phone = usePhone();
  const { is, of } = item;
  const id = idOf(item);
  const to = autoAddress({ work: id });
  const menu = () => <BoardMenu actions={actionsOfAuto(item)} close={closeMenu} />;
  const last = of.runs[0];
  const next = is === "schedule" && of.next ? t("auto.next", { at: dayText(of.next, today) }) : "";
  const stopped = is === "watch" && !!of.stopped;
  const unable = is === "watch" && !stopped && !!of.problem;
  const dim = !of.on && "opacity-55";
  return (
    <div
      aria-current={work === id || from === id || undefined}
      className="relative grid w-full cursor-pointer grid-cols-[34px_minmax(0,1.5fr)_84px_minmax(0,1fr)_28px] items-center gap-3 border-app-line border-b py-2.75 ps-3.5 pe-2.5 last:border-b-0 hover:bg-app-hov aria-[current=true]:bg-app-sel @max-[760px]:grid-cols-[34px_minmax(0,1fr)_84px_28px] phone:grid-cols-[38px_minmax(0,1fr)_44px]! phone:gap-2.75 phone:py-2 phone:ps-3.25 phone:pe-1"
      data-row={id}
      {...contextMenu(menu)}
      onClick={(e) => {
        if (!(e.target as Element).closest("a, button")) navigate(to);
      }}
    >
      <Switch label={of.name} on={of.on} set={(on) => void switchOn(item, on)} />
      <div className={cn("min-w-0", dim)}>
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.75">
          <a className={cn("min-w-0 font-medium wrap-anywhere phone:text-app-touch", focus)} data-title="" {...link(to)}>
            {of.name}
          </a>
          {!phone && <Projects frame={frame} names={is === "watch" ? of.projects : of.project ? [of.project] : []} repos={is === "watch" ? of.repos : [of.repo]} />}
          {!phone && <StartChip start={of.start} />}
        </div>
        <p className={cn("mt-0.5 text-app-sm wrap-anywhere phone:text-app", stopped ? "font-medium text-app-red" : unable ? "text-app-amber" : "text-app-mut")} data-when="">
          {stopped ? t("auto.stopped.row") : unable ? t("auto.problem.row") : whenSays(item)}
        </p>
      </div>
      {!phone && (
        <>
          <span className={cn("flex justify-end", dim)}>
            <Bars runs={of.runs} />
          </span>
          <div className={cn("min-w-0 text-app-sm @max-[760px]:hidden", dim)} data-last="">
            {last ? (
              <p className="flex min-w-0 items-center gap-1.5">
                <Dot run={last} />
                <span className="truncate" title={runSays(last)}>
                  {runSays(last)}
                </span>
              </p>
            ) : (
              <p className="ps-3 text-app-mut">{t(`auto.never.${is}`)}</p>
            )}
            {(last || next) && <p className="text-pretty ps-3 text-app-mut tabular-nums">{[last && dayText(last, today), next].filter(Boolean).join(" · ")}</p>}
          </div>
        </>
      )}
      <button
        aria-haspopup="menu"
        aria-label={t("board.more")}
        className={cn(iconButton, "phone:size-app-touch", focus)}
        data-more=""
        onClick={(e) => openMenu(e.currentTarget, menu)}
        title={t("board.more")}
        type="button"
      >
        <Ellipsis />
      </button>
    </div>
  );
}

function List({ title, sub, items, today, frame }: { title: string; sub: string; items: AutoItem[]; today: string; frame: FrameData }) {
  if (!items.length) return null;
  return (
    <section>
      <h2 className="mt-7 mb-2.25 flex items-center gap-2 font-semibold phone:text-app-touch">
        {title}
        <span className="font-normal text-app-mut">{sub}</span>
      </h2>
      <div className={box}>
        {items.map((x) => (
          <Row frame={frame} item={x} key={idOf(x)} today={today} />
        ))}
      </div>
    </section>
  );
}

const late = 30_000;

// AutoPage is what kamar does on its own: what comes due this week, the scheduled tasks and the guards, drawn whole from
// one answer.
export function AutoPage({ data: all, frame }: { data: Auto; frame: FrameData }) {
  const project = useStored(projectKey);
  const data = ofProject(all, project);
  // At midnight today is another day, and nothing of kamar's changes to say so.
  useEffect(() => {
    let timer = 0;
    const wait = (ms: number) => {
      timer = window.setTimeout(() => {
        again("/auto");
        wait(late);
      }, ms);
    };
    wait(Math.max(1_000, Date.parse(all.turns) - Date.now() + 1_000));
    return () => window.clearTimeout(timer);
  }, [all.turns]);
  const none = !data.schedules.length && !data.guards.length;
  return (
    <div
      // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
      className="relative flex min-h-0 flex-1 flex-col overflow-y-auto text-app [scrollbar-color:var(--app-track)_transparent] [scrollbar-width:thin]"
      data-auto=""
    >
      <div className="@container mx-auto w-full max-w-270 px-8 pt-6.5 pb-17.5 phone:px-4 phone:pt-1 phone:pb-10">
        {data.schedules.some((s) => s.on) && <Week data={data} week={data.week} />}
        <List frame={frame} items={data.schedules.map((of) => ({ is: "schedule", of }))} sub={t("auto.schedules.sub")} title={t("auto.schedules")} today={all.today} />
        <List frame={frame} items={data.guards.map((of) => ({ is: "watch", of }))} sub={t("auto.guards.sub")} title={t("auto.guards")} today={all.today} />
        {none && (
          <div className="rounded-app-card border border-app-line2 border-dashed px-4 py-8 text-center text-app-mut" data-empty="">
            <p>{t(project ? "auto.emptyProject" : "auto.empty")}</p>
            {!project && <p className="mt-1 text-app-sm">{t("auto.emptyHint")}</p>}
          </div>
        )}
      </div>
    </div>
  );
}

const kinds = [
  ["schedule", CalendarClock],
  ["watch", Eye],
] as const;

// AutoTop makes a new one, of either sort.
export function AutoTop() {
  const menu = () =>
    kinds.map(([is, Icon]) => (
      <button
        className="whitespace-nowrap phone:h-app-touch"
        data-new={is}
        key={is}
        onClick={() => {
          closeMenu();
          navigate(editAddress(is));
        }}
        role="menuitem"
        type="button"
      >
        <Icon size={14} /> {t(`auto.new.${is}`)}
      </button>
    ));
  return (
    <button
      aria-haspopup="menu"
      className={cn(mainButton, "relative ms-auto h-7 shrink-0 px-2.5 text-app after:absolute after:-inset-1 phone:h-9! phone:px-2.5", focus)}
      data-new-auto=""
      onClick={(e) => openMenu(e.currentTarget, menu)}
      type="button"
    >
      <Plus />
      {t("auto.new")}
    </button>
  );
}
