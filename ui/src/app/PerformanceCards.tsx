import { CircleCheck } from "lucide-react";
import type { FrameData } from "~/data/frame";
import { changeOf, figureOf, goals, steps, type Figure, type Measure, type Performance, type Week } from "~/data/performance";
import { t, tn } from "~/i18n";
import { projectKey, store } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { shortRepo, usd } from "~/work/format";
import { usePhone } from "~/work/phone";
import { box, draws, focus, glide, grows } from "./look";
import { goTo, pickRepo } from "./performanceView";
import { changeText, dateOf, goalText, hours, minutes, nameOf, said, short, weekName, whole } from "./performanceWords";
import { ProjectMark } from "./ProjectMark";

// The cards at the top of the performance page.

export const card = cn(box, "flex min-w-0 flex-col px-4 pt-3.5 pb-4 phone:px-3.5");
const small = "min-w-0 font-medium text-app-fg2 text-app-sm";
export const cardTitle = small + " phone:text-app-touch";

// runsOf are the weeks with something, by their place, broken where one has nothing.
function runsOf(figures: Figure[]) {
  const runs: number[][] = [];
  figures.forEach((f, i) => {
    if (f.value === undefined) return;
    if (i && figures[i - 1].value !== undefined) runs.at(-1)!.push(i);
    else runs.push([i]);
  });
  return runs;
}

const still = { vectorEffect: "non-scaling-stroke" } as const;
const wide = 100;

// Curve is a measure in the eight weeks, with its goal across when it has one: a week with nothing breaks it, and one with few
// works has a hollow point. A week pressed is chosen, but in a small one on a phone, too narrow for a finger.
function Curve({ data, m, large }: { data: Performance; m: Measure; large?: boolean }) {
  const pressed = !usePhone() || large;
  const figures = data.weeks.map((w) => figureOf(w, m));
  const values = figures.flatMap((f) => f.value ?? []);
  const goal = goals[m];
  const all = [...values, ...(goal === undefined ? [] : [goal])];
  const [least, most] = [Math.min(...all), Math.max(...all)];
  // The large one has room under its lowest week, for what is under the curve to be seen.
  const low = large ? Math.max(0, least - (most - least) * 0.6 - 8) : least * 0.9;
  const top = large ? most + 6 : most * 1.05 || 1;
  // y is how far down a value is, in hundredths of the height.
  const y = (v: number) => 94 - ((v - low) / (top - low || 1)) * 88;
  const x = (i: number) => ((i + 0.5) / figures.length) * wide;
  const runs = runsOf(figures);
  // Flat at each week, so that between two it never goes over the one or under the other.
  const lineOf = (run: number[]) =>
    run
      .map((i, n) => {
        const here = `${x(i)},${y(figures[i].value!)}`;
        if (!n) return `M${here}`;
        if (!large) return `L${here}`;
        const half = (x(i - 1) + x(i)) / 2;
        return `C${half},${y(figures[i - 1].value!)} ${half},${y(figures[i].value!)} ${here}`;
      })
      .join("");
  return (
    <div className={cn("relative", large ? "mt-4 min-h-52 flex-1 phone:min-h-44" : "mt-2 h-13")} data-line={m}>
      <svg aria-hidden="true" className="absolute inset-0 size-full overflow-visible" preserveAspectRatio="none" viewBox={`0 0 ${wide} 100`}>
        {large && (
          <defs>
            <linearGradient id="performance-under" x1="0" x2="0" y1="0" y2="1">
              <stop className="[stop-color:var(--app-chart)]" offset="0" stopOpacity="0.34" />
              <stop className="[stop-color:var(--app-chart)]" offset="1" stopOpacity="0" />
            </linearGradient>
          </defs>
        )}
        {goal !== undefined && <line className="stroke-app-line2" data-goal="" strokeDasharray="3 3" x1="0" x2={wide} y1={y(goal)} y2={y(goal)} {...still} />}
      </svg>
      <svg aria-hidden="true" className={cn("absolute inset-0 size-full overflow-visible", draws)} preserveAspectRatio="none" viewBox={`0 0 ${wide} 100`}>
        {large && runs.filter((run) => run.length > 1).map((run) => <path d={`${lineOf(run)}V100H${x(run[0])}Z`} data-under="" fill="url(#performance-under)" key={run[0]} />)}
        {runs.map((run) => (
          <path className="fill-none stroke-app-chart" d={lineOf(run)} data-run="" key={run[0]} strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" {...still} />
        ))}
      </svg>
      {large && goal !== undefined && (
        <span aria-hidden="true" className="absolute start-0 text-2xs text-app-mut" style={{ top: `calc(${y(goal)}% - 17px)` }}>
          {goalText(m)}
        </span>
      )}
      <div className="absolute inset-0 flex">
        {data.weeks.map((w, i) => {
          const f = figures[i];
          const chosen = w.week === data.week;
          const alone = runs.some((run) => run.length === 1 && run[0] === i);
          const point = f.value !== undefined && (
            <i
              aria-hidden="true"
              className={cn(
                "absolute size-2 rounded-full ring-2 ring-app-card",
                large && chosen && !f.small ? "start-[calc(50%-5px)] size-2.5" : "start-[calc(50%-4px)]",
                f.small ? "border-2 border-app-chart bg-app-card" : "bg-app-chart",
                !chosen && !f.small && !alone && "opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100",
              )}
              data-point={f.small ? "hollow" : "full"}
              style={{ top: `calc(${y(f.value)}% - ${large && chosen && !f.small ? 5 : 4}px)` }}
            />
          );
          if (!pressed) return <span className="relative flex-1" data-week={w.week} key={w.week} children={point} />;
          const says = [weekName(w.week, data.now), f.value === undefined ? t("perf.nothing") : said(m, f), goalText(m)].filter(Boolean).join(" · ");
          return (
            <button
              aria-label={`${nameOf(m)}: ${says}`}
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

// Change is what a measure changed since the week before, green for the better and red for the worse.
function Change({ data, now, m, large }: { data: Performance; now: Week; m: Measure; large?: boolean }) {
  const change = changeOf(figureOf(now, m), figureOf(data.before, m), m);
  if (!change || (m === "alone" && data.alone_off)) return null;
  const by = changeText(m, change.by);
  const says = by ? t("perf.since", { change: by }) : t("perf.same");
  return (
    <span
      className={cn("shrink-0 whitespace-nowrap font-medium text-app-sm tabular-nums", !by ? "text-app-mut" : change.better ? "text-app-green" : "text-app-red")}
      data-change={by ? (change.better ? "better" : "worse") : "same"}
      title={says}
    >
      <span aria-hidden={!large || undefined}>{large ? says : by || "="}</span>
      {!large && <span className="sr-only">{says}</span>}
    </span>
  );
}

function ofText(m: Measure, f: Figure) {
  if (!(m === "lead" || m === "cost" ? f.n : f.of)) return t("perf.nothing");
  if (m === "cost") return tn("perf.ofCost", f.n);
  if (m === "lead") return tn("perf.ofLead", f.n);
  return m === "alone" ? tn("perf.ofPulls", f.of, { k: f.n }) : tn("perf.ofWorks", f.of, { k: f.n });
}

// Tile is a measure of the week: what it is, its goal, of how many it comes, what it was the week before and its line. The
// large one is that of the works that go out without the user: on a phone what it changed is short and beside its value, since
// beside its name it would take a line more in the weeks that have it, and the curve would go down as one is chosen.
export function Tile({ data, now, m, large }: { data: Performance; now: Week; m: Measure; large?: boolean }) {
  const f = figureOf(now, m);
  const was = figureOf(data.before, m);
  const off = m === "alone" && !!data.alone_off;
  const { stretch, stretch_seconds: most = 0 } = now.lead;
  const line = "text-app-mut text-app-xs tabular-nums";
  const beside = usePhone() && large;
  const change = <Change data={data} large={large && !beside} m={m} now={now} />;
  const chosen = data.weeks.findIndex((w) => w.week === data.week);
  return (
    <section className={cn(card, large && "h-full")} data-tile={m}>
      <div className="flex items-start gap-2">
        <h3 className={cn(large ? cardTitle : small, "flex-1")}>{nameOf(m)}</h3>
        {!beside && change}
      </div>
      <p className="mt-0.5 flex flex-wrap items-baseline gap-x-2">
        <span
          className={cn("whitespace-nowrap font-semibold tabular-nums leading-[1.2] tracking-[-0.03em]", large ? "text-[44px] phone:text-[38px]" : "text-[26px] phone:text-[24px]")}
          data-value=""
        >
          {off ? t("perf.off") : said(m, f)}
        </span>
        {!off && f.value !== undefined && !f.small && goals[m] !== undefined && (
          <span className={cn("flex items-center gap-1 whitespace-nowrap font-medium text-app-xs", f.met ? "text-app-green" : "text-app-mut")} data-met={f.met}>
            {f.met && <CircleCheck aria-hidden="true" className="size-3.5" />}
            {f.met ? t("perf.met") : goalText(m)}
          </span>
        )}
        {beside && <span className="ms-auto">{change}</span>}
      </p>
      <div className={cn("mt-0.5", large && "flex flex-wrap gap-x-1.5")}>
        <p className={line} data-of="">
          {ofText(m, f)}
        </p>
        {large && (
          <span aria-hidden="true" className={line}>
            ·
          </span>
        )}
        {m === "lead" && stretch && (
          <p className={line} data-stretch={stretch}>
            {t(`perf.stretch.${stretch}`, { time: whole(hours(most / 3600)) })}
          </p>
        )}
        <p className={line} data-before="">
          {was.value === undefined ? t("perf.beforeNone") : t("perf.before", { value: whole(said(m, was)) })}
        </p>
      </div>
      {!large && <span className="flex-1" />}
      <Curve data={data} large={large} m={m} />
      {large && (
        <div aria-hidden="true" className="mt-2 flex">
          {data.weeks.map((w, i) => (
            <span
              className={cn(
                "flex-1 whitespace-nowrap text-center text-2xs tabular-nums",
                w.week === data.week ? "font-semibold text-app-fg" : "text-app-mut",
                // Where they would touch, every other one, always with that of the chosen week.
                (i - chosen) % 2 !== 0 && "@max-[350px]:invisible",
              )}
              data-date={w.week}
              key={w.week}
            >
              {short.format(dateOf(w.week))}
            </span>
          ))}
        </div>
      )}
    </section>
  );
}

// Steps is where a work goes: how long each step was at it on average, in bars that stand, or that lie where there is no room.
export function Steps({ data }: { data: Performance }) {
  const { steps: took } = data;
  const most = took ? Math.max(...steps.map((s) => took[s]), 1) : 1;
  return (
    <section className={cn(card, "h-full")} data-steps={took?.works ?? 0}>
      <div className="flex flex-wrap items-baseline gap-x-2">
        <h3 className={cardTitle}>{t("perf.steps")}</h3>
        {took && (
          <span className="text-app-mut text-app-xs" data-steps-of="">
            {tn("perf.steps.of", took.works)}
          </span>
        )}
      </div>
      {took ? (
        <ul className="mt-3 flex min-h-42 flex-1 gap-2.5 @max-[600px]:min-h-0 @max-[600px]:flex-col">
          {steps.map((s) => (
            <li className="flex min-w-0 flex-1 flex-col tabular-nums @max-[600px]:min-h-7 @max-[600px]:flex-row @max-[600px]:items-center @max-[600px]:gap-3" data-step={s} key={s}>
              <span className="truncate text-app-mut text-app-sm @max-[600px]:w-20 @max-[600px]:shrink-0 @max-[600px]:text-app-fg">{t(`perf.step.${s}`)}</span>
              <span
                className="whitespace-nowrap font-semibold text-[19px] tracking-[-0.02em] @max-[600px]:order-last @max-[600px]:min-w-18 @max-[600px]:text-end @max-[600px]:text-app @max-[600px]:tracking-normal"
                data-minutes=""
              >
                {minutes(took[s])}
              </span>
              <span
                aria-hidden="true"
                className="relative mt-2 min-h-0 flex-1 overflow-hidden rounded-app-badge bg-app-soft @max-[600px]:mt-0 @max-[600px]:h-1.5 @max-[600px]:flex-1 @max-[600px]:bg-app-track"
              >
                <i
                  className={cn("absolute inset-x-0 bottom-0 h-(--part) rounded-app-badge bg-app-chart @max-[600px]:h-full @max-[600px]:w-(--part)", grows, glide)}
                  style={{ "--part": `${(took[s] / most) * 100}%` } as React.CSSProperties}
                />
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="mt-3 text-app-mut" data-steps-none="">
          {t("perf.steps.none")}
        </p>
      )}
    </section>
  );
}

// ProjectCosts is what the works of the week cost by project, or by repository, the most first. One pressed is chosen. Each
// line is of its place and not of its project: moved to another, its bar would draw itself again instead of gliding.
export function ProjectCosts({ data, frame }: { data: Performance; frame: FrameData }) {
  const rows = data.rows.filter((r) => r.cost_usd).sort((x, y) => Number(!!x.gone) - Number(!!y.gone) || y.cost_usd! - x.cost_usd!);
  if (!data.by || !rows.length) return null;
  const most = Math.max(...rows.map((r) => r.cost_usd!));
  return (
    <section className={cn(card, "h-full")} data-cost-by={data.by}>
      <h3 className={cardTitle}>{t(`perf.costBy.${data.by}`)}</h3>
      <ul className="mt-2 grid grid-cols-[minmax(0,auto)_minmax(30%,1fr)_auto] gap-x-3">
        {rows.map((r, place) => {
          const name = r.gone ? t("perf.gone") : data.by === "repo" ? shortRepo(r.name!) : r.name!;
          const at = frame.projects.findIndex((p) => p.name === r.name);
          const chosen = !!data.repo && r.name === data.repo;
          const shown = (
            <>
              <span className="flex min-w-0 items-center gap-2">
                {data.by === "project" && !r.gone && <ProjectMark at={Math.max(0, at)} name={name} />}
                <span className="min-w-0 truncate" title={name}>
                  {name}
                </span>
              </span>
              <span aria-hidden="true" className="h-1.5 overflow-hidden rounded-full bg-app-track">
                <i className={cn("block h-full rounded-full bg-app-chart", draws, glide)} style={{ width: `${(r.cost_usd! / most) * 100}%` }} />
              </span>
              <span className="text-end text-app-mut">{usd(r.cost_usd)}</span>
            </>
          );
          const line = "col-span-3 -mx-1.5 grid min-h-7.75 min-w-0 grid-cols-subgrid items-center rounded-app-badge px-1.5 text-start tabular-nums phone:min-h-app-touch";
          return (
            <li className="contents" data-cost-of={r.gone ? "gone" : r.name} key={`${data.by} ${place}`}>
              {r.gone ? (
                <span className={cn(line, "text-app-mut")}>{shown}</span>
              ) : (
                <button
                  aria-pressed={chosen}
                  className={cn(line, "cursor-pointer font-medium hover:bg-app-hov aria-pressed:bg-app-sel", focus)}
                  onClick={() => (data.by === "project" ? store(projectKey, r.name!) : pickRepo(chosen ? undefined : r.name))}
                  type="button"
                >
                  {shown}
                </button>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
