import { ChevronLeft, ChevronRight, CircleCheck, X } from "lucide-react";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import type { FrameData } from "~/data/frame";
import { idOf, isRow, type HistoryRow } from "~/data/history";
import {
  few,
  figureOf,
  followed,
  goals,
  measures,
  notesAddress,
  percent,
  performanceAddress,
  viewOf,
  type Figure,
  type Measure,
  type Performance,
  type Share,
  type ShareRow,
  type Week,
} from "~/data/performance";
import { locale, t, tn } from "~/i18n";
import { projectKey, store } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, useAddress, useQuery } from "~/router";
import { shortRepo, usd } from "~/work/format";
import { usePhone } from "~/work/phone";
import { Agents } from "./Agents";
import { Rounds } from "./BoardBits";
import { BoardMenu } from "./BoardMenu";
import { Mark, Said } from "./History";
import { box, focus, heading, iconButton } from "./look";
import { actionsOfTop, askedWeek, goTo, pickRepo, step, useSlowGone } from "./performanceView";
import { ProjectMark } from "./ProjectMark";
import { Slow } from "./Slow";

const dateOf = (week: string) => new Date(week + "T00:00:00Z");
const long = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", timeZone: "UTC" });
const longYear = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
const short = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });

// weekName is a week by its Monday, with its year when it is not that of now, and "so far" for the one that goes on.
export function weekName(week: string, now: string) {
  const day = (week.slice(0, 4) === now.slice(0, 4) ? long : longYear).format(dateOf(week));
  return t(week === now ? "perf.weekNow" : "perf.week", { day });
}

// hours says how long an issue takes: in minutes, hours or, from three days on, days.
export function hours(n: number) {
  if (n < 1) return t("perf.minutes", { n: Math.round(n * 60) });
  return n < 72 ? t("perf.hours", { n: Math.round(n) }) : t("perf.days", { n: (n / 24).toLocaleString(locale, { maximumFractionDigits: 1 }) });
}

const shareText = (s: Share) => (!s.of ? "–" : s.of < few ? t("perf.few", { n: s.n, of: s.of }) : `${percent(s)} %`);
const said = (m: Measure, f: Figure) => (f.value === undefined ? "–" : m === "lead" ? hours(f.value) : shareText(f));
// whole keeps a value in one line where a phone breaks what it is in.
const whole = (value: string) => value.replaceAll(" ", "\u00a0");
const goalText = (m: Measure) => t("perf.goal", { goal: m === "lead" ? t("perf.hours", { n: goals.lead }) : `${goals[m]} %` });

const high = 52;

// Line is a measure in the eight weeks with its goal across: a week with nothing breaks it, and one with few works has a
// hollow point. A week pressed is chosen, but on a phone, where each is too narrow for a finger.
function Line({ data, m }: { data: Performance; m: Measure }) {
  const phone = usePhone();
  const figures = data.weeks.map((w) => figureOf(w, m));
  const values = figures.flatMap((f) => f.value ?? []);
  const low = Math.min(...values, goals[m]) * 0.9;
  const top = Math.max(...values, goals[m]) * 1.05;
  const y = (v: number) => high - 6 - ((v - low) / (top - low)) * (high - 10);
  const x = (i: number) => ((i + 0.5) / figures.length) * 100;
  const runs: number[][] = [];
  figures.forEach((f, i) => {
    if (f.value === undefined) return;
    if (i && figures[i - 1].value !== undefined) runs.at(-1)!.push(i);
    else runs.push([i]);
  });
  const line = { vectorEffect: "non-scaling-stroke" } as const;
  return (
    <div className="relative mt-2 h-13" data-line={m}>
      <svg aria-hidden="true" className="block size-full overflow-visible" preserveAspectRatio="none" viewBox={`0 0 100 ${high}`}>
        <line className="stroke-app-line2" data-goal="" strokeDasharray="3 3" x1="0" x2="100" y1={y(goals[m])} y2={y(goals[m])} {...line} />
        {runs.map((run) => (
          <polyline
            className="fill-none stroke-app-chart"
            key={run[0]}
            points={run.map((i) => `${x(i)},${y(figures[i].value!)}`).join(" ")}
            strokeLinecap="round"
            strokeLinejoin="round"
            strokeWidth="2"
            {...line}
          />
        ))}
      </svg>
      <div className="absolute inset-0 flex">
        {data.weeks.map((w, i) => {
          const f = figures[i];
          const chosen = w.week === data.week;
          const alone = runs.some((run) => run.length === 1 && run[0] === i);
          const point = f.value !== undefined && (
            <i
              aria-hidden="true"
              className={cn(
                "absolute start-[calc(50%-4px)] size-2 rounded-full ring-2 ring-app-card",
                f.small ? "border-2 border-app-chart bg-app-card" : "bg-app-chart",
                !chosen && !f.small && !alone && "opacity-0 group-hover:opacity-100",
              )}
              data-point={f.small ? "hollow" : "full"}
              style={{ top: y(f.value) - 4 }}
            />
          );
          if (phone) return <span className="relative flex-1" data-week={w.week} key={w.week} children={point} />;
          const says = [weekName(w.week, data.now), f.value === undefined ? t("perf.nothing") : said(m, f), goalText(m)].join(" · ");
          return (
            <button
              aria-label={`${t(`perf.${m}`)}: ${says}`}
              aria-pressed={chosen}
              className={cn(
                "group relative flex-1 cursor-pointer rounded-app-badge hover:before:absolute hover:before:inset-y-0 hover:before:start-1/2 hover:before:w-px hover:before:bg-app-line2",
                focus,
              )}
              data-week={w.week}
              key={w.week}
              onClick={() => goTo(data, w.week)}
              title={says}
              type="button"
            >
              {point}
            </button>
          );
        })}
      </div>
    </div>
  );
}

function Tile({ data, now, m }: { data: Performance; now: Week; m: Measure }) {
  const f = figureOf(now, m);
  const was = figureOf(data.before, m);
  const off = m === "alone" && !!data.alone_off;
  const { stretch, stretch_seconds: most = 0 } = now.lead;
  let of = t("perf.nothing");
  if (m === "lead" ? f.n : f.of) of = m === "lead" ? tn("perf.ofLead", f.n) : m === "alone" ? tn("perf.ofPulls", f.of, { k: f.n }) : tn("perf.ofWorks", f.of, { k: f.n });
  return (
    <section className={cn(box, "flex min-w-0 flex-col gap-0.75 px-3.5 pt-3.25 pb-3")} data-tile={m}>
      <h3 className="font-medium text-app-mut text-app-xs">{t(`perf.${m}`)}</h3>
      <p className="flex flex-wrap items-baseline gap-x-1.75">
        <span className="flex-1 whitespace-nowrap font-semibold text-[25px] leading-[1.2] tracking-[-0.03em] tabular-nums" data-value="">
          {off ? t("perf.off") : said(m, f)}
        </span>
        {!off && f.value !== undefined && !f.small && (
          <span className={cn("flex items-center gap-1 whitespace-nowrap font-medium text-app-xs", f.met ? "text-app-green" : "text-app-mut")} data-met={f.met}>
            {f.met && <CircleCheck aria-hidden="true" className="size-3.5" />}
            {f.met ? t("perf.met") : goalText(m)}
          </span>
        )}
      </p>
      <p className="text-app-mut text-app-xs tabular-nums" data-of="">
        {of}
      </p>
      {m === "lead" && stretch && (
        <p className="text-app-mut text-app-xs tabular-nums" data-stretch={stretch}>
          {t(`perf.stretch.${stretch}`, { time: whole(hours(most / 3600)) })}
        </p>
      )}
      <p className="text-app-mut text-app-xs tabular-nums" data-before="">
        {was.value === undefined ? t("perf.beforeNone") : t("perf.before", { value: whole(said(m, was)) })}
      </p>
      <span className="flex-1" />
      <Line data={data} m={m} />
    </section>
  );
}

const cell = "border-app-line border-b px-3.5 py-2.25 text-end group-last:border-b-0 phone:px-3 phone:py-0 @max-[480px]:px-2";
// With as little room as a phone has, the same two columns leave the table.
const spare = "@max-[480px]:hidden";

function TableRow({ row: r, by, chosen, frame }: { row: ShareRow; by: "project" | "repo"; chosen: boolean; frame: FrameData }) {
  const phone = usePhone();
  const name = r.gone ? t("perf.gone") : by === "repo" ? shortRepo(r.name!) : r.name!;
  const at = frame.projects.findIndex((p) => p.name === r.name);
  const shown = (
    <>
      {by === "project" && !r.gone && <ProjectMark at={Math.max(0, at)} name={name} />}
      <span className={cn("min-w-0", !r.gone && "truncate")}>{name}</span>
    </>
  );
  return (
    <tr className={cn("group relative", !r.gone && "hover:bg-app-hov", chosen && "bg-app-sel")} data-of-row={r.gone ? "gone" : r.name}>
      <td className={cn(cell, "w-full max-w-0 text-start")}>
        {r.gone ? (
          <span className="flex min-w-0 items-center gap-2 text-app-mut phone:min-h-app-touch">{shown}</span>
        ) : (
          <button
            aria-pressed={chosen}
            className={cn("flex w-full min-w-0 cursor-pointer items-center gap-2 text-start font-medium after:absolute after:inset-0 phone:min-h-app-touch", focus)}
            onClick={() => (by === "project" ? store(projectKey, r.name!) : pickRepo(chosen ? undefined : r.name))}
            type="button"
          >
            {shown}
          </button>
        )}
      </td>
      <td className={cell}>{r.untouched.of}</td>
      <td className={cn(cell, "whitespace-nowrap")}>{shareText(r.untouched)}</td>
      {!phone && <td className={cn(cell, spare, "whitespace-nowrap")}>{shareText(r.first)}</td>}
      <td className={cn(cell, "whitespace-nowrap")}>{r.off ? t("perf.off") : shareText(r.alone)}</td>
      {!phone && <td className={cn(cell, spare, "whitespace-nowrap")}>{usd(r.cost_usd)}</td>}
    </tr>
  );
}

function Table({ data, frame }: { data: Performance; frame: FrameData }) {
  const phone = usePhone();
  if (!data.by || !data.rows.length) return null;
  const head = [
    t(`perf.${data.by}`),
    t("perf.works"),
    t(phone ? "perf.untouchedShort" : "perf.untouched"),
    ...(phone ? [] : [t("perf.first")]),
    t("perf.aloneShort"),
    ...(phone ? [] : [t("perf.cost")]),
  ];
  return (
    <section data-table={data.by}>
      <h2 className={heading}>{t(`perf.by.${data.by}`)}</h2>
      <div className={box}>
        <table className="w-full border-collapse tabular-nums">
          <thead>
            <tr>
              {head.map((h, i) => (
                <th
                  className={cn(
                    "border-app-line border-b px-3.5 py-2 font-medium text-app-mut text-app-sm phone:px-3 @max-[480px]:px-2 @min-[700px]:whitespace-nowrap",
                    i ? "text-end" : "text-start",
                    !phone && (i === 3 || i === 5) && spare,
                  )}
                  key={h}
                  scope="col"
                >
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {data.rows.map((r) => (
              <TableRow by={data.by!} chosen={!!data.repo && r.name === data.repo} frame={frame} key={r.gone ? "gone" : r.name} row={r} />
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

const dollars = new Intl.NumberFormat(locale, { style: "currency", currency: "USD", maximumFractionDigits: 0 });

function CostBars({ data }: { data: Performance }) {
  const most = Math.max(...data.weeks.map((w) => w.cost_usd ?? 0));
  return (
    <div aria-label={t("perf.costChart")} className="flex h-32" data-cost-bars="" role="group">
      {data.weeks.map((w, i) => {
        const cost = w.cost_usd;
        const chosen = w.week === data.week;
        const says = `${weekName(w.week, data.now)}: ${cost === undefined ? t("perf.nothing") : usd(cost)}`;
        return (
          <button
            aria-label={says}
            aria-pressed={chosen}
            className={cn("flex min-w-0 flex-1 cursor-pointer flex-col items-center rounded-app-badge hover:bg-app-hov aria-pressed:bg-app-sel", focus)}
            data-bar={w.week}
            key={w.week}
            onClick={() => goTo(data, w.week)}
            title={says}
            type="button"
          >
            <span className="flex w-full flex-1 flex-col items-center justify-end border-app-line border-b">
              {cost !== undefined && (
                <>
                  {(chosen || cost === most) && <span className="mb-px whitespace-nowrap font-medium text-2xs text-app-fg2 tabular-nums">{dollars.format(cost)}</span>}
                  <i aria-hidden="true" className="block w-[min(22px,58%)] rounded-t bg-app-chart" style={{ height: `max(2px, ${(cost / most) * 78}px)` }} />
                </>
              )}
            </span>
            <span className={cn("whitespace-nowrap py-1 text-2xs text-app-mut tabular-nums", i % 2 === 0 && "not-phone:@max-[480px]:invisible")}>
              {short.format(dateOf(w.week))}
            </span>
          </button>
        );
      })}
    </div>
  );
}

// part says what part of a cost this is: one that rounds to nothing is not 0 %.
const part = (usd: number, of: number) => (usd / of < 0.005 ? "<1 %" : `${Math.round((usd / of) * 100)} %`);

function Cost({ data }: { data: Performance }) {
  const { usd: total, median_usd: median, works, parts, reads, reads_usd: read } = data.cost;
  return (
    <section data-cost="">
      <h2 className={heading}>
        {t("perf.costTitle")}
        <span className="font-normal text-app-mut">{t("perf.costNote")}</span>
      </h2>
      <CostBars data={data} />
      {total === undefined ? (
        <p className="mt-3 text-app-mut" data-no-cost="">
          {t("perf.noCost", { week: weekName(data.week, data.now) })}
        </p>
      ) : (
        <>
          <dl className="mt-4 flex flex-wrap gap-x-8 gap-y-2 tabular-nums">
            {[
              ["total", t("perf.total"), usd(total)],
              ["median", tn("perf.median", works), usd(median)],
            ].map(([is, name, value]) => (
              <div data-sum={is} key={is}>
                <dt className="text-app-mut text-app-xs">{name}</dt>
                <dd className="font-semibold text-[19px] tracking-[-0.02em]">{value}</dd>
              </div>
            ))}
          </dl>
          <h3 className="mt-5 mb-2 font-semibold text-app-sm phone:text-app-touch">{t("perf.parts")}</h3>
          <ul className={box}>
            {parts.map((p) => (
              <li
                className="flex min-h-9 items-center gap-3 border-app-line border-b px-3.5 py-1.5 tabular-nums last:border-b-0 phone:min-h-app-touch phone:px-3 not-phone:@max-[480px]:gap-2"
                data-part={p.part}
                key={p.part}
              >
                <span className="min-w-0 flex-1">{t(`perf.part.${p.part}`)}</span>
                <span aria-hidden="true" className="h-1.5 w-[28%] shrink-0 overflow-hidden rounded-full bg-app-track phone:hidden @max-[480px]:hidden">
                  <i className="block h-full rounded-full bg-app-chart" style={{ width: `${(p.usd / total) * 100}%` }} />
                </span>
                <span className="w-11 shrink-0 text-end text-app-mut not-phone:@max-[480px]:w-auto">{part(p.usd, total)}</span>
                <span className="min-w-24 shrink-0 text-end not-phone:@max-[480px]:min-w-0">{usd(p.usd)}</span>
              </li>
            ))}
          </ul>
        </>
      )}
      {!!reads && (
        <p className="mt-2.5 text-app-mut text-app-sm" data-reads="">
          {tn("perf.reads", reads, { usd: usd(read) })}
        </p>
      )}
    </section>
  );
}

function TopRow({ row: r, data, frame }: { row: HistoryRow; data: Performance; frame: FrameData }) {
  const work = useQuery("work");
  const address = useAddress();
  const view = viewOf(address);
  return (
    <a
      aria-current={(isRow(r, work) && !followed(data, address).from) || undefined}
      className={cn(
        "flex min-h-10 w-full min-w-0 items-center gap-2.5 border-app-line border-b px-3.5 py-1.75 text-start last:border-b-0 hover:bg-app-hov aria-[current=true]:bg-app-sel phone:min-h-13 phone:items-start phone:px-3.25 phone:py-2.75",
        focus,
        "focus-visible:-outline-offset-2",
      )}
      data-row={r.key}
      {...link(performanceAddress(view, idOf(r)))}
      {...contextMenu(() => <BoardMenu actions={actionsOfTop(r)} close={closeMenu} />)}
    >
      <Said frame={frame} r={r} title={r.title} />
      <span className="flex shrink-0 text-app-mut text-app-sm tabular-nums phone:hidden @max-[760px]:hidden">
        <Rounds n={r.rounds} />
      </span>
      <span className="phone:hidden">
        <Mark frame={frame} name={r.project} />
      </span>
      <span className="min-w-16 shrink-0 text-end text-app-sm tabular-nums">{usd(r.cost_usd)}</span>
    </a>
  );
}

// Weeks says which week the page shows, with what takes it to another, and the repository it is of, which a press takes off.
function Weeks({ data }: { data: Performance }) {
  const asked = askedWeek(data, useAddress());
  const arrow = cn(iconButton, "disabled:cursor-default disabled:opacity-35 disabled:hover:bg-transparent phone:size-app-touch", focus);
  return (
    <div className="mb-2.25 flex min-h-7 flex-wrap items-center gap-x-2 gap-y-1">
      <h2 className="font-semibold phone:w-full phone:text-app-touch">{t("perf.title")}</h2>
      <span className="text-app-mut" data-shown={data.week} role="status">
        {weekName(data.week, data.now)}
      </span>
      {data.repo && (
        <button
          aria-label={t("perf.unrepo", { repo: data.repo })}
          className={cn(
            "flex h-5 min-w-0 cursor-pointer items-center gap-1 rounded-app-badge border border-app-line px-1.5 font-medium text-app-fg2 text-app-xs hover:bg-app-hov phone:h-app-touch phone:px-3 phone:text-app-sm",
            focus,
          )}
          data-repo={data.repo}
          onClick={() => pickRepo()}
          type="button"
        >
          <span className="min-w-0 truncate">{shortRepo(data.repo)}</span>
          <X aria-hidden="true" className="size-2.75 shrink-0" />
        </button>
      )}
      <span className="flex-1" />
      {asked !== data.now && (
        <button
          className={cn("h-7 cursor-pointer rounded-app-badge px-2 font-medium text-app-mut text-app-sm hover:bg-app-hov hover:text-app-fg phone:h-app-touch", focus)}
          data-this-week=""
          onClick={() => goTo(data, data.now)}
          type="button"
        >
          {t("perf.thisWeek")}
        </button>
      )}
      <span className="flex">
        <button aria-label={t("perf.older")} className={arrow} data-older="" disabled={asked <= data.first} onClick={() => step(data, -1)} title={t("perf.older")} type="button">
          <ChevronLeft />
        </button>
        <button aria-label={t("perf.newer")} className={arrow} data-newer="" disabled={asked >= data.now} onClick={() => step(data, 1)} title={t("perf.newer")} type="button">
          <ChevronRight />
        </button>
      </span>
    </div>
  );
}

// PerformancePage is how far kamar's work goes without the user and what it costs, a week at a time, drawn whole from one
// answer.
export function PerformancePage({ data, frame }: { data: Performance; frame: FrameData }) {
  const now = data.weeks.find((w) => w.week === data.week) ?? data.weeks.at(-1)!;
  useSlowGone(data);
  const empty = data.weeks.every((w) => !w.untouched.of && !w.lead.n && w.cost_usd === undefined);
  const agents = data.agents && <Agents data={data} frame={frame} rows={data.agents} />;
  return (
    <div
      // relative: what only a screen reader reads is out of the flow, and would make the frame around scroll too.
      className="@container relative flex min-h-0 flex-1 flex-col overflow-y-auto text-app"
      data-performance={data.week}
    >
      <div className="@container mx-auto w-full max-w-270 px-8 @max-[544px]:px-4 pt-6.5 pb-17.5 phone:px-4 phone:pt-1 phone:pb-10">
        <Weeks data={data} />
        {empty ? (
          <>
            <div className="rounded-app-card border border-app-line2 border-dashed px-4 py-8 text-center text-app-mut" data-empty="">
              <p>{t(data.first < data.week ? "perf.emptyWeeks" : "perf.empty")}</p>
              <p className="mt-1 text-app-sm">{t("perf.emptyHint")}</p>
            </div>
            {agents}
          </>
        ) : (
          <>
            <div className="grid grid-cols-4 gap-2.25 phone:gap-2 @max-[860px]:grid-cols-2">
              {measures.map((m) => (
                <Tile data={data} key={m} m={m} now={now} />
              ))}
            </div>
            {now.untouched.of > 0 && data.slow && <Slow data={data} frame={frame} rows={data.slow} />}
            {agents}
            <Table data={data} frame={frame} />
            <Cost data={data} />
            {data.top.length > 0 && (
              <section data-top="">
                <h2 className={heading}>{t("perf.top")}</h2>
                <div className={box}>
                  {data.top.map((r) => (
                    <TopRow data={data} frame={frame} key={r.key} row={r} />
                  ))}
                </div>
              </section>
            )}
          </>
        )}
        <a
          className={cn(
            "mt-7 inline-flex items-center gap-1 rounded-app-badge font-medium text-app-mut hover:text-app-fg phone:min-h-app-touch phone:text-app-touch [&>svg]:size-3.5",
            focus,
          )}
          data-notes=""
          {...link(notesAddress)}
        >
          {t("perf.notes")}
          <ChevronRight aria-hidden="true" />
        </a>
      </div>
    </div>
  );
}
