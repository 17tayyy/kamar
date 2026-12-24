import { ArrowUpRight, ChevronRight, FileQuestion, Play, RotateCw } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { anyMachine, placeName } from "~/components/work/MachinePicker";
import { autoAddress, idOf, type Auto, type AutoGuard, type AutoItem, type AutoRun, type AutoSchedule } from "~/data/auto";
import { t, tn } from "~/i18n";
import { useShortcuts } from "~/lib/keyboard";
import { cn } from "~/lib/utils";
import { link, navigate } from "~/router";
import { shortRepo } from "~/work/format";
import { Dot, Switch } from "./AutoBits";
import { aboutSays, change, dayText, doesSays, opens, retry, runNow, runSays, switchOn, whenSays } from "./autoView";
import { isPlace, type Beside } from "./beside";
import { Loading } from "./Loading";
import { focus, mainButton, plainButton } from "./look";
import { leaveField, PanelTop, useFocusBack } from "./PanelTop";
import { box, H3, item as line } from "./WorkParts";

interface Props {
  id: string;
  beside: Beside;
  data?: Auto;
  phone: boolean;
  wide: boolean;
  setWide: (wide: boolean) => void;
}

// AutoPanel is a scheduled task or a guard, open beside the page: what it says, what can be done with it and how its last
// times went.
export function AutoPanel({ id, data, beside: { page, known, at: place, list, address, closed, seen }, phone, wide, setWide }: Props) {
  const at = list.findIndex((p) => isPlace(p, id));
  const step = (by: number) => {
    const next = at < 0 ? undefined : list[at + by];
    if (next) navigate(address(next, false), true);
  };
  const close = () => navigate(closed);
  const full = wide && !phone;
  useShortcuts([
    { keys: "j", run: () => step(1) },
    { keys: "k", run: () => step(-1) },
    { keys: "f", run: () => !phone && setWide(!wide) },
    { keys: "escape", run: close },
  ]);
  useEffect(() => {
    if (!full && !phone && known) document.querySelector(seen)?.scrollIntoView?.({ block: "nearest" });
  }, [id, full, phone, known, seen]);
  useFocusBack();
  const item = place?.auto;
  return (
    <aside
      aria-label={place?.title || t("frame.auto")}
      className={cn(
        "flex min-w-0 flex-col bg-app-bg text-app text-app-fg",
        phone ? "fixed inset-0 z-40 text-[15px]" : full ? "flex-1" : "w-app-aside shrink-0 border-app-line border-s",
      )}
      data-panel="work"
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
        step={step}
        where={item ? t(item.is === "schedule" ? "auto.schedules" : "auto.guards") : t("frame.auto")}
        wide={full}
      />
      {item && data ? (
        <>
          <div className="min-h-0 flex-1 overflow-y-auto [scrollbar-color:var(--app-track)_transparent] [scrollbar-width:thin]">
            <div className={cn("relative px-5 pt-1.5 pb-7 phone:px-4", full && "mx-auto w-full max-w-198 px-9 pt-7.5")}>
              <Shown item={item} key={id} today={data.today} />
            </div>
          </div>
          <Foot full={full} item={item} />
        </>
      ) : known ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center text-app-mut" role="alert">
          <FileQuestion className="size-5" />
          <p>{t("auto.gone")}</p>
        </div>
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

function Shown({ item, today }: { item: AutoItem; today: string }) {
  const { of } = item;
  const waiting = item.is === "watch" ? item.of.waiting : undefined;
  const from = idOf(item);
  return (
    <>
      <div className="flex items-start gap-3">
        <h2 className="min-w-0 flex-1 text-pretty font-semibold text-lg leading-[1.32] tracking-[-.016em] wrap-anywhere">{of.name}</h2>
        <span className="mt-0.75 flex">
          <Switch label={of.name} on={of.on} set={(on) => void switchOn(item, on)} />
        </span>
      </div>
      <p className={cn("mt-1 mb-3 text-app-sm", item.is === "watch" && item.of.stopped ? "font-medium text-app-red" : "text-app-mut")} data-stands="">
        {standsAt(item, today)}
      </p>
      {item.is === "watch" && <Trouble guard={item.of} today={today} />}
      <dl data-says="">{item.is === "schedule" ? <ScheduleSays s={item.of} /> : <GuardSays g={item.of} />}</dl>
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
      {g.stopped && <p className="mt-1.5 font-medium wrap-anywhere">{t(`alert.fix.${g.stopped.fix}`, { machine: "", where: "" })}</p>}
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

function Says({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[116px_minmax(0,1fr)] gap-2 py-1.25">
      <dt className="text-app-mut">{label}</dt>
      <dd className="min-w-0 wrap-anywhere">{children}</dd>
    </div>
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

const whereSays = (machine?: string) => (machine ? placeName(machine === anyMachine ? anyMachine : machine) : t("auto.where.settings"));

function ScheduleSays({ s }: { s: AutoSchedule }) {
  return (
    <>
      <Says label={t("auto.f.when")}>{whenSays({ is: "schedule", of: s })}</Says>
      <Says label={t("auto.f.does")}>
        <Long text={s.text} />
      </Says>
      <Says label={t("auto.f.start")}>{t(s.start === "ask" ? "auto.start.ask" : "auto.alone")}</Says>
      <Says label={t("auto.f.ends")}>{t(s.report ? "auto.ends.report" : "auto.ends.pull")}</Says>
      <Says label={t("auto.f.repo")}>{s.repo}</Says>
      <Says label={t("auto.f.where")}>{whereSays(s.machine)}</Says>
    </>
  );
}

function GuardSays({ g }: { g: AutoGuard }) {
  const tells = g.start === "notify";
  return (
    <>
      <Says label={t("auto.f.trigger")}>{whenSays({ is: "watch", of: g })}</Says>
      <Says label={t("auto.f.does")}>{doesSays(g)}</Says>
      <Says label={t("auto.f.start")}>{t(tells ? "auto.tells" : g.start === "ask" ? "auto.start.ask" : "auto.alone")}</Says>
      {!tells && <Says label={t("auto.f.cap")}>{tn("auto.cap", g.cap || 1)}</Says>}
      <Says label={t("auto.f.repos")}>{g.repos.length ? g.repos.join(", ") : t("auto.allRepos")}</Says>
      {!tells && <Says label={t("auto.f.where")}>{whereSays(g.machine)}</Says>}
      {g.kind === "errors" && g.source && <Says label={t("auto.f.source")}>{g.source}</Says>}
      {g.kind === "stale_pulls" && <Says label={t("auto.f.days")}>{tn("auto.days", g.days || 3)}</Says>}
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

function Foot({ item, full }: { item: AutoItem; full: boolean }) {
  const busy = item.is === "schedule" ? item.of.busy : undefined;
  return (
    <footer
      className={cn(
        "flex shrink-0 items-center gap-2 border-app-line border-t px-5 py-2.75 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))] [&>*]:flex-1",
        full && "justify-end [&>*]:min-w-30 [&>*]:flex-none",
      )}
      data-foot=""
    >
      {item.is === "schedule" &&
        (busy ? (
          <a className={cn(plainButton, focus)} data-busy={busy.how} {...link(autoAddress({ work: busy.task, of: idOf(item) }))}>
            {t(`auto.busy.${busy.how}`)}
            <ChevronRight />
          </a>
        ) : (
          <button className={cn(mainButton, focus)} data-deed="run" onClick={() => void runNow(item.of)} type="button">
            <Play />
            {t("auto.run")}
          </button>
        ))}
      <button className={cn(plainButton, focus)} data-deed="change" onClick={() => change(item)} type="button">
        {t("auto.change")}
      </button>
    </footer>
  );
}
