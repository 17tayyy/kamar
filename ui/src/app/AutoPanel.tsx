import { ArrowUpRight, ChevronRight, FileQuestion, Play, RotateCw } from "lucide-react";
import { useEffect, useState } from "react";
import { answers } from "~/data/api";
import { autoAddress, idOf, isNew, type Auto, type AutoGuard, type AutoItem, type AutoRun, type AutoSchedule } from "~/data/auto";
import type { AlertFix } from "~/data/work";
import { t } from "~/i18n";
import { useShortcuts } from "~/lib/keyboard";
import { cn } from "~/lib/utils";
import { link, navigate } from "~/router";
import { shortRepo } from "~/work/format";
import { stepOf } from "~/work/notices";
import { Dot, Switch } from "./AutoBits";
import { editGuard, editSchedule } from "./autoEdit";
import { GuardFields, ScheduleFields } from "./AutoFields";
import { AutoNew } from "./AutoNew";
import { aboutSays, dayText, opens, retry, runNow, runSays, switchOn } from "./autoView";
import { isPlace, type Beside } from "./beside";
import { Answered, Editable } from "./Editable";
import { Loading } from "./Loading";
import { aside, focus, headline, mainButton, plainButton, roomyText, splitFoot } from "./look";
import { leaveField, PanelTop, useFocusBack } from "./PanelTop";
import { usePressed } from "./pressed";
import { settingsLink } from "./settingsNav";
import { Missing, type Unanswered } from "./ThingPanel";
import { box, H3, item as line } from "./WorkParts";

interface Props {
  id: string;
  beside: Beside;
  data?: Auto;
  failed?: Unanswered;
  phone: boolean;
  wide: boolean;
  setWide: (wide: boolean) => void;
}

// AutoPanel is a scheduled task or a guard, open beside the page: what it says, what can be done with it and how its last
// times went.
export function AutoPanel({ id, data, failed, beside: { page, known, at: place, list, address, closed, seen, split }, phone, wide, setWide }: Props) {
  const at = list.findIndex((p) => isPlace(p, id));
  const step = (by: number) => {
    const next = at < 0 ? undefined : list[at + by];
    if (next) navigate(address(next, false), true);
  };
  const close = () => navigate(closed);
  const full = (wide || !!split) && !phone;
  useShortcuts([
    { keys: "j", run: () => step(1) },
    { keys: "k", run: () => step(-1) },
    { keys: "f", run: () => !phone && !split && setWide(!wide) },
    { keys: "escape", run: close },
  ]);
  useEffect(() => {
    if (!full && !phone && known) document.querySelector(seen)?.scrollIntoView?.({ block: "nearest" });
  }, [id, full, phone, known, seen]);
  useFocusBack();
  const item = place?.auto;
  const fresh = isNew(id);
  const presses = usePressed();
  return (
    <aside
      aria-label={fresh ? t("auto.new") : place?.title || t("frame.auto")}
      className={cn("flex min-w-0 flex-col bg-app-bg text-app text-app-fg", aside(phone, full))}
      data-panel="work"
      data-split={(split && !phone) || undefined}
      data-wide={full || undefined}
      data-work={id}
      onKeyDown={leaveField}
    >
      <PanelTop
        actions={place?.actions?.() ?? []}
        at={at}
        close={close}
        n={list.length}
        page={page}
        phone={phone}
        setWide={setWide}
        split={split && !phone}
        step={step}
        where={fresh ? t("auto.new") : item ? t(item.is === "schedule" ? "auto.schedules" : "auto.guards") : t("frame.auto")}
        wide={wide}
      />
      {fresh && data ? (
        <AutoNew data={data} full={full} is={id === "new" ? undefined : id === "schedule:new" ? "schedule" : "watch"} />
      ) : item && data ? (
        <>
          <div className="min-h-0 flex-1 overflow-y-auto" {...presses}>
            <div className={cn("relative px-5 pt-1.5 pb-7 phone:px-4", full && roomyText)}>
              <Answered value={answers("/auto", data)}>
                <Shown all={data} item={item} key={id} />
              </Answered>
            </div>
          </div>
          {item.is === "schedule" && <Foot full={full} schedule={item.of} />}
        </>
      ) : known && !fresh ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center text-app-mut" role="alert">
          <FileQuestion className="size-5" />
          <p>{t("auto.gone")}</p>
        </div>
      ) : failed && !data ? (
        <Missing retry={failed.retry} says={failed.why} />
      ) : (
        <Loading />
      )}
    </aside>
  );
}

function standsAt(item: AutoItem, today: string): string {
  if (!item.of.on) return t("auto.off");
  if (item.is === "watch") return t(item.of.stopped ? "auto.stopped" : "auto.watching");
  return item.of.next ? t("auto.nextIs", { at: dayText(item.of.next, today) }) : "";
}

function Shown({ item, all }: { item: AutoItem; all: Auto }) {
  const { of } = item;
  const { today } = all;
  const edit = item.is === "schedule" ? editSchedule(item.of, all) : editGuard(item.of, all);
  const waiting = item.is === "watch" ? item.of.waiting : undefined;
  const from = idOf(item);
  return (
    <>
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <Editable
            className={headline}
            draft={edit.draft!("name")}
            line
            name={t("auto.f.name")}
            needed
            onSave={async (name) => (await edit.set({ name })) === "took"}
            value={of.name}
          >
            <h2 className={headline}>{of.name}</h2>
          </Editable>
        </div>
        <span className="mt-0.75 flex">
          <Switch label={of.name} on={of.on} set={(on) => void switchOn(item, on)} />
        </span>
      </div>
      <p className={cn("mt-1 mb-3 text-app-sm", item.is === "watch" && item.of.stopped ? "font-medium text-app-red" : "text-app-mut")} data-stands="">
        {standsAt(item, today)}
      </p>
      {item.is === "watch" && <Trouble guard={item.of} today={today} />}
      {item.is === "schedule" ? (
        <ScheduleFields edit={editSchedule(item.of, all)} options={all.options}>
          <Long text={item.of.text} />
        </ScheduleFields>
      ) : (
        <GuardFields edit={editGuard(item.of, all)} options={all.options} />
      )}
      {!!waiting?.length && (
        <div data-waiting="">
          <H3 more={waiting.length}>{t("auto.waits")}</H3>
          <Runs from={from} runs={waiting} today={today} />
        </div>
      )}
      <H3>{t("auto.last")}</H3>
      {of.runs.length ? <Runs from={from} runs={of.runs} today={today} /> : <p className="text-app-mut">{t(`auto.never.${item.is}`)}</p>}
    </>
  );
}

// Trouble is why a guard does not look, and what can be done about it.
function Trouble({ guard: g, today }: { guard: AutoGuard; today: string }) {
  const why = g.stopped?.why ?? g.problem;
  if (!why) return null;
  return (
    <div className={cn("mb-3 rounded-app-card px-3.5 py-3", g.stopped ? "bg-app-red-soft" : "bg-app-amber-soft")} data-trouble={g.stopped ? "stopped" : "problem"} role="status">
      <p className="wrap-anywhere">{g.stopped ? t("auto.stopped.why", { n: g.stopped.times, since: dayText(g.stopped.since, today) }) : t("auto.problem.why")}</p>
      {g.stopped && <Step fix={g.stopped.fix} source={g.stopped.source} />}
      <p className="mt-2 text-app-fg2 text-app-sm">{t("auto.stopped.error")}</p>
      <p className="mt-0.5 font-mono text-app-fg2 text-app-xs wrap-anywhere">{why}</p>
      {g.stopped && (
        <button className={cn(plainButton, "mt-3", focus)} data-deed="retry" onClick={() => void retry(g)} type="button">
          <RotateCw />
          {t("auto.retry")}
        </button>
      )}
    </div>
  );
}

// Step is what to do about a guard that is stopped, whose place in the settings opens it.
function Step({ fix, source }: { fix: AlertFix; source?: string }) {
  const { text, where } = stepOf(fix, source);
  const [head, tail] = text.split("{place}");
  return (
    <p className="mt-1.5 font-medium wrap-anywhere">
      {head}
      {where && (
        <a
          className={cn("underline decoration-app-line2 underline-offset-3 hover:decoration-current", focus)}
          data-place=""
          {...settingsLink(where.section, where.row, where.inside)}
        >
          {where.says}
        </a>
      )}
      {tail}
    </p>
  );
}

// A text of more than these, in lines or in characters, comes cut until the user asks for it whole.
const [mostLines, mostText] = [5, 280];

function Long({ text }: { text: string }) {
  const [whole, setWhole] = useState(false);
  const long = text.length > mostText || text.split("\n").length > mostLines;
  return (
    <>
      <p className={cn("whitespace-pre-wrap leading-[1.55]", long && !whole && "line-clamp-5")} data-cut={(long && !whole) || undefined}>
        {text}
      </p>
      {long && (
        <button
          aria-expanded={whole}
          className={cn("mt-1 cursor-pointer font-medium text-app-mut hover:text-app-fg phone:min-h-app-touch", focus)}
          data-whole=""
          onClick={() => setWhole(!whole)}
          type="button"
        >
          {t(whole ? "auto.less" : "auto.whole")}
        </button>
      )}
    </>
  );
}

function Runs({ runs, today, from }: { runs: AutoRun[]; today: string; from: string }) {
  return (
    <ul className={box}>
      {runs.map((r) => (
        <li className="border-app-line border-t first:border-t-0" key={r.key}>
          <Time from={from} run={r} today={today} />
        </li>
      ))}
    </ul>
  );
}

function Time({ run: r, today, from }: { run: AutoRun; today: string; from: string }) {
  const to = opens(r);
  const under = [aboutSays(r), r.repo && shortRepo(r.repo), r.hand && t("auto.byHand")].filter(Boolean).join(" · ");
  const look = cn(line, "border-t-0");
  const says = (
    <>
      <Dot run={r} />
      <span className="min-w-0 flex-1">
        <span className="line-clamp-2 wrap-anywhere">{runSays(r)}</span>
        {under && <span className="block truncate text-app-mut text-app-sm">{under}</span>}
      </span>
      <time className="shrink-0 text-app-mut text-app-sm tabular-nums" dateTime={r.at}>
        {dayText(r, today)}
      </time>
    </>
  );
  if (!to)
    return (
      <div className={cn(look, "pe-8.25")} data-time={r.how}>
        {says}
      </div>
    );
  const pressed = cn(look, "hover:bg-app-hov", focus, "focus-visible:-outline-offset-2");
  if ("url" in to)
    return (
      <a className={pressed} data-time={r.how} href={to.url} rel="noopener noreferrer" target="_blank">
        {says}
        <ArrowUpRight aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />
      </a>
    );
  return (
    <a className={pressed} data-time={r.how} {...link(autoAddress({ work: to.work, of: from }))}>
      {says}
      <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-app-mut" />
    </a>
  );
}

function Foot({ schedule: s, full }: { schedule: AutoSchedule; full: boolean }) {
  return (
    <footer
      className={cn(
        "flex shrink-0 items-center gap-2 border-app-line border-t px-5 py-2.75 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))] [&>*]:flex-1",
        full && "justify-end [&>*]:min-w-30 [&>*]:flex-none",
        splitFoot,
      )}
      data-foot=""
    >
      {s.busy ? (
        <a className={cn(plainButton, focus)} data-busy={s.busy.how} {...link(autoAddress({ work: s.busy.task, of: idOf({ is: "schedule", of: s }) }))}>
          {t(`auto.busy.${s.busy.how}`)}
          <ChevronRight />
        </a>
      ) : (
        <button className={cn(mainButton, focus)} data-deed="run" onClick={() => void runNow(s)} type="button">
          <Play />
          {t("auto.run")}
        </button>
      )}
    </footer>
  );
}
