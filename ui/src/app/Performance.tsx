import { ChevronLeft, ChevronRight, X } from "lucide-react";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import { idOf, isRow, type HistoryRow, type Kind } from "~/data/history";
import { followed, measures, notesAddress, performanceAddress, viewOf, type Performance, type ShareRow } from "~/data/performance";
import { locale, t, tn } from "~/i18n";
import { projectKey, store } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, useAddress, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { shortRepo, took, usd } from "~/work/format";
import { usePhone } from "~/work/phone";
import { Agents } from "./Agents";
import { Rounds } from "./BoardBits";
import { BoardMenu } from "./BoardMenu";
import { standingOfKind } from "./historyView";
import { box, draws, focus, glide, grows, heading, iconButton } from "./look";
import { ProjectCosts, Steps, Tile } from "./PerformanceCards";
import { actionsOfTop, askedWeek, goTo, pickRepo, step, useSlowGone } from "./performanceView";
import { dateOf, shareText, short, weekName } from "./performanceWords";
import { Mark, ProjectMark } from "./ProjectMark";
import { Slow } from "./Slow";
import { StateIcon } from "./StateIcon";

const cell = "border-app-line border-b px-3.5 py-2.25 text-end group-last:border-b-0 phone:px-3 phone:py-0 @max-[480px]:px-2";
// With as little room as a phone has, the same two columns leave the table.
const spare = "@max-[480px]:hidden";

function TableRow({ row: r, by, chosen }: { row: ShareRow; by: "project" | "repo"; chosen: boolean }) {
  const phone = usePhone();
  const name = r.gone ? t("perf.gone") : by === "repo" ? shortRepo(r.name!) : r.name!;
  const shown = (
    <>
      {by === "project" && !r.gone && <ProjectMark name={name} />}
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

function Table({ data }: { data: Performance }) {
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
              <TableRow by={data.by!} chosen={!!data.repo && r.name === data.repo} key={r.gone ? "gone" : r.name} row={r} />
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
                  {(chosen || cost === most) && <span className="mb-px whitespace-nowrap font-medium text-app-sm text-app-fg2 tabular-nums">{dollars.format(cost)}</span>}
                  <i aria-hidden="true" className={cn("block w-[min(22px,58%)] rounded-t bg-app-chart", grows, glide)} style={{ height: `max(2px, ${(cost / most) * 78}px)` }} />
                </>
              )}
            </span>
            <span className={cn("whitespace-nowrap py-1 text-app-sm text-app-mut tabular-nums", i % 2 === 0 && "not-phone:@max-[480px]:invisible")}>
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
                <dt className="text-app-mut text-app-sm">{name}</dt>
                <dd className="font-semibold text-app-xl tracking-[-0.02em]">{value}</dd>
              </div>
            ))}
          </dl>
          <h3 className="mt-5 mb-2 font-semibold text-app-sm">{t("perf.parts")}</h3>
          <ul className={box}>
            {parts.map((p, place) => (
              <li
                className="flex min-h-9 items-center gap-3 border-app-line border-b px-3.5 py-1.5 tabular-nums last:border-b-0 phone:min-h-app-touch phone:px-3 not-phone:@max-[480px]:gap-2"
                data-part={p.part}
                key={place}
              >
                <span className="min-w-0 flex-1">{t(`perf.part.${p.part}`)}</span>
                <span aria-hidden="true" className="h-1.5 w-[28%] shrink-0 overflow-hidden rounded-full bg-app-track phone:hidden @max-[480px]:hidden">
                  <i className={cn("block h-full rounded-full bg-app-chart", draws, glide)} style={{ width: `${(p.usd / total) * 100}%` }} />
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

const chips: Record<Kind, string> = {
  production: "bg-app-gray-soft text-app-done",
  to_release: "bg-app-gray-soft text-app-done",
  merged: "bg-app-gray-soft text-app-done",
  failed: "bg-app-red-soft text-app-red",
  report: "bg-app-gray-soft text-app-fg2",
  cancelled: "bg-app-gray-soft text-app-fg2",
  done: "bg-app-green-soft text-app-green",
};

// Beside something open its icon alone says it, and the title keeps the room.
const KindChip = ({ kind }: { kind: Kind }) => (
  <span className={cn("not-phone:@max-[480px]:hidden inline-flex h-5 shrink-0 items-center rounded-app-badge px-1.5 font-medium text-app-sm phone:h-5.75", chips[kind])}>
    {t(`history.kind.${kind}`)}
  </span>
);

// Said is what ended and how: on a phone under it, with its project and what it took.
function Said({ r }: { r: HistoryRow }) {
  const phone = usePhone();
  const kind = r.kind!;
  return (
    <>
      <span className="grid shrink-0 phone:mt-1">
        <StateIcon standing={standingOfKind(kind)} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="flex min-w-0 items-center gap-2">
          <span className="truncate font-medium phone:line-clamp-2 phone:whitespace-normal" data-title="">
            {unmarked(r.title)}
          </span>
          {!phone && kind !== "production" && <KindChip kind={kind} />}
          {!phone && r.type === "pull" && r.author && <span className="shrink-0 text-app-mut text-app-sm @max-[480px]:hidden">{r.author}</span>}
        </span>
        {phone && (
          <span className="mt-0.75 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.75 text-app-mut text-app">
            <Mark name={r.project} />
            {kind !== "production" && <KindChip kind={kind} />}
            <span className="tabular-nums">{[kind === "production" && t("history.kind.production"), !!r.worked && took(r.worked)].filter(Boolean).join(" · ")}</span>
          </span>
        )}
      </span>
    </>
  );
}

function TopRow({ row: r, data }: { row: HistoryRow; data: Performance }) {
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
      <Said r={r} />
      <span className="flex shrink-0 text-app-mut text-app-sm tabular-nums phone:hidden @max-[760px]:hidden">
        <Rounds n={r.rounds} />
      </span>
      <span className="phone:hidden">
        <Mark name={r.project} />
      </span>
      <span className="min-w-16 shrink-0 text-end text-app-sm tabular-nums">{usd(r.cost_usd)}</span>
    </a>
  );
}

// Weeks says which week the page shows, with what takes it to another, and the repository it is of, which a press takes off.
// On a phone the curve stays under the finger that chooses a week, since the lines over it are as high in every one: what comes
// back to today's goes beside the title, a long week breaks beside the arrows, which take 88 px, and the repository goes under.
function Weeks({ data }: { data: Performance }) {
  const asked = askedWeek(data, useAddress());
  const phone = usePhone();
  const arrow = cn(iconButton, "disabled:cursor-default disabled:opacity-35 disabled:hover:bg-transparent phone:size-app-touch", focus);
  const back = asked !== data.now && (
    <button
      className={cn("h-7 cursor-pointer rounded-app-badge px-2 font-medium text-app-mut text-app-sm hover:bg-app-hov hover:text-app-fg phone:h-app-touch", focus)}
      data-this-week=""
      onClick={() => goTo(data, data.now)}
      type="button"
    >
      {t("perf.thisWeek")}
    </button>
  );
  return (
    <div className="mb-2.25 flex min-h-7 flex-wrap items-center gap-x-2 gap-y-1">
      <div className="flex items-center justify-between gap-x-2 phone:min-h-app-touch phone:w-full">
        <h2 className="font-semibold">{t("perf.title")}</h2>
        {phone && back}
      </div>
      <span className="text-app-mut phone:w-[calc(100%-6rem)]" data-shown={data.week} role="status">
        {weekName(data.week, data.now)}
      </span>
      {data.repo && (
        <button
          aria-label={t("perf.unrepo", { repo: data.repo })}
          className={cn(
            "flex h-5 min-w-0 cursor-pointer items-center gap-1 rounded-app-badge border border-app-line px-1.5 font-medium text-app-fg2 text-app-sm hover:bg-app-hov phone:order-1 phone:h-app-touch phone:px-3",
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
      {!phone && <span className="flex-1" />}
      {!phone && back}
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
export function PerformancePage({ data }: { data: Performance }) {
  const now = data.weeks.find((w) => w.week === data.week) ?? data.weeks.at(-1)!;
  useSlowGone(data);
  const empty = data.weeks.every((w) => !w.untouched.of && !w.lead.n && w.cost_usd === undefined);
  const costs = !!data.by && data.rows.some((r) => r.cost_usd);
  const agents = data.agents && <Agents data={data} rows={data.agents} />;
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
            <div className="rounded-app-main border border-app-line2 border-dashed px-4 py-8 text-center text-app-mut" data-empty="">
              <p>{t(data.first < data.week ? "perf.emptyWeeks" : "perf.empty")}</p>
              <p className="mt-1 text-app-sm">{t("perf.emptyHint")}</p>
            </div>
            {agents}
          </>
        ) : (
          <>
            <div className="grid grid-cols-3 gap-3 phone:gap-2 @max-[860px]:grid-cols-1">
              <div className="col-span-2 min-w-0 @max-[860px]:col-span-1">
                <Tile data={data} large m="untouched" now={now} />
              </div>
              <Slow data={data} idle={!now.untouched.of} />
            </div>
            <div className="mt-3 grid grid-cols-4 gap-3 phone:mt-2 phone:gap-2 @max-[860px]:grid-cols-2">
              {measures.slice(1).map((m) => (
                <Tile data={data} key={m} m={m} now={now} />
              ))}
            </div>
            {(now.untouched.of > 0 || costs) && (
              <div className="mt-3 grid grid-cols-3 gap-3 phone:mt-2 phone:gap-2 @max-[860px]:grid-cols-1">
                <div className={cn("@container min-w-0", costs ? "col-span-2 @max-[860px]:col-span-1" : "col-span-full")}>
                  <Steps data={data} />
                </div>
                {costs && <ProjectCosts data={data} />}
              </div>
            )}
            {agents}
            <Table data={data} />
            <Cost data={data} />
            {data.top.length > 0 && (
              <section data-top="">
                <h2 className={heading}>{t("perf.top")}</h2>
                <div className={box}>
                  {data.top.map((r) => (
                    <TopRow data={data} key={r.key} row={r} />
                  ))}
                </div>
              </section>
            )}
          </>
        )}
        <a
          className={cn("mt-7 inline-flex items-center gap-1 rounded-app-badge font-medium text-app-mut hover:text-app-fg phone:min-h-app-touch [&>svg]:size-3.5", focus)}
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
