import { type RefObject, useLayoutEffect, useRef, useState } from "react";
import type { FrameData } from "~/data/frame";
import { dayOf, filterOf, historyAddress, type HistoryHead, type HistoryStrip, type Kind } from "~/data/history";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { usd } from "~/work/format";
import { usePhone } from "~/work/phone";
import { chooseDay, dateOf, dayMinutes, dayName, drawnBy, least, spanOf, standingOfKind, touch } from "./historyView";
import { focus, glide, rise } from "./look";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";

const short = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });
const clock = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit", timeZone: "UTC" });
const hourAt = (minute: number) => clock.format(new Date(minute * 60_000));

const sideways = "relative overflow-x-auto [scrollbar-width:none]";

// useInSight brings what is marked into sight in a box that goes sideways: when what it is of changes, and when the box does,
// such as when a work opens beside.
function useInSight(box: RefObject<HTMLDivElement | null>, marked: string, of: string) {
  useLayoutEffect(() => {
    const el = box.current!;
    const see = () => {
      const it = el.querySelector<HTMLElement>(marked);
      if (!it) return;
      const from = it.offsetLeft - el.scrollLeft;
      if (from < 0 || from + it.offsetWidth > el.clientWidth) el.scrollLeft = it.offsetLeft - (el.clientWidth - it.offsetWidth) / 2;
    };
    see();
    if (typeof ResizeObserver === "undefined") return;
    const sizes = new ResizeObserver(see);
    sizes.observe(el);
    return () => sizes.disconnect();
  }, [box, marked, of]);
}

const Legend = ({ color, children }: { color: string; children: string }) => (
  <span className="flex items-center gap-1.25">
    <i aria-hidden="true" className={cn("size-2 rounded-[2px]", color)} />
    {children}
  </span>
);

// Bars are the last two weeks, those of the project of the bar when there is one. A day pressed is the one chosen. They go
// sideways where they do not fit, from the last ones or from where the one chosen is seen.
export function Bars({ bars, day }: { bars: HistoryHead[]; day: string }) {
  const most = Math.max(...bars.map((b) => b.works), 1);
  const high = (n: number) => `${(n / most) * 64}px`;
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = box.current!;
    const pressed = el.querySelector<HTMLElement>('[aria-pressed="true"]');
    el.scrollLeft = pressed ? pressed.offsetLeft - (el.clientWidth - pressed.offsetWidth) / 2 : el.scrollWidth;
  }, []);
  useInSight(box, '[aria-pressed="true"]', day);
  return (
    <section className="px-4.5 pt-4 phone:px-4 phone:pt-1" data-bars="">
      <div className="mb-2 flex flex-wrap items-center gap-x-3.5 gap-y-1">
        <h2 className="flex-1 whitespace-nowrap font-semibold phone:text-app-touch">{t("history.twoWeeks")}</h2>
        <span className="flex gap-3.5 text-app-mut text-app-sm">
          <Legend color="bg-app-chart">{t("history.wentOut")}</Legend>
          <Legend color="bg-app-chart-red">{t("history.notOut")}</Legend>
        </span>
      </div>
      <div className={sideways} ref={box}>
        <div aria-label={t("history.chart")} className="flex h-27 min-w-182" role="group">
          {bars.map((b, i) => {
            const name = dayName(b.day, bars.at(-1)!.day);
            const says = t(b.failed ? "history.bar.failed" : "history.bar", { day: name, n: b.works - b.failed, failed: b.failed });
            return (
              <button
                aria-label={says}
                aria-pressed={b.day === day}
                className={cn(
                  "group flex min-w-0 flex-1 cursor-pointer flex-col items-center rounded-app-badge hover:bg-app-hov aria-pressed:bg-app-sel",
                  focus,
                  "focus-visible:-outline-offset-2",
                )}
                data-bar={b.day}
                key={b.day}
                onClick={() => chooseDay(b.day)}
                title={says}
                type="button"
              >
                <span className="flex w-full flex-1 flex-col items-center justify-end border-app-line border-b">
                  {b.works > 0 && (
                    <span className="mb-px font-medium text-2xs text-app-fg2 tabular-nums" data-total="">
                      {b.works}
                    </span>
                  )}
                  {b.failed > 0 && (
                    <i aria-hidden="true" className={cn("block w-[62%] rounded-t bg-app-chart-red", rise, glide)} data-out="no" style={{ height: `max(3px, ${high(b.failed)})` }} />
                  )}
                  {b.works > b.failed && (
                    <i
                      aria-hidden="true"
                      className={cn("block w-[62%] bg-app-chart", b.failed ? "mt-0.5" : "rounded-t", rise, glide)}
                      data-out="yes"
                      style={{ height: high(b.works - b.failed) }}
                    />
                  )}
                </span>
                <span className="whitespace-nowrap py-0.75 text-2xs text-app-mut tabular-nums group-aria-pressed:font-semibold group-aria-pressed:text-app-fg" data-under="">
                  {i > 11 ? name : short.format(dateOf(b.day))}
                </span>
              </button>
            );
          })}
        </div>
      </div>
    </section>
  );
}

const Figure = ({ is, says, name, red, title }: { is: string | number; says: string; name: string; red?: boolean; title?: string }) => (
  <div className="flex flex-col-reverse" data-figure={name} title={title}>
    <dt className="text-app-mut text-app-sm">{says}</dt>
    <dd className={cn("font-semibold text-lg tabular-nums leading-tight", red && "text-app-red")}>{is}</dd>
  </div>
);

// Figures are what a day adds up to, whatever the filter. A cost that is not known is said, and is never 0.
export function Figures({ head: d }: { head: HistoryHead }) {
  if (!d.works) return null;
  const unknown = d.unpriced ? (d.cost_usd === undefined ? t("history.sum.unpricedAll") : tn("history.sum.unpriced", d.unpriced)) : "";
  return (
    <dl className="mt-2 flex flex-wrap gap-x-8 gap-y-2.5" data-figures="">
      <Figure is={d.works} name="works" says={tn("history.sum.works", d.works)} />
      <Figure is={d.failed} name="failed" red={d.failed > 0} says={tn("history.sum.failed", d.failed)} />
      {(d.cost_usd !== undefined || unknown) && (
        <Figure
          is={d.cost_usd === undefined ? "–" : usd(d.cost_usd)}
          name="cost"
          says={[d.cost_usd !== undefined && t("history.sum.cost"), unknown].filter(Boolean).join(", ")}
          title={t("history.cost")}
        />
      )}
      {d.alone > 0 && <Figure is={d.alone} name="alone" says={tn("history.sum.alone", d.alone)} />}
    </dl>
  );
}

const colorOf = (kind: Kind) => (kind === "failed" ? "bg-app-chart-red" : kind === "cancelled" ? "bg-app-mut" : "bg-app-chart");

// whenOf is when a strip goes, by kamar's clock, and what the cut at midnight leaves out.
function whenOf(s: HistoryStrip, today: string) {
  const from = hourAt(s.from);
  const to = hourAt(s.to);
  const says = s.before && s.after ? t("history.strip.all") : s.before ? t("history.strip.before", { to }) : s.after ? t("history.strip.after", { from }) : `${from} – ${to}`;
  return s.day ? `${says} · ${t("history.strip.counts", { day: dayName(s.day, today) })}` : says;
}

const part = (minutes: number) => (minutes / dayMinutes) * 100;
const hours = [0, 3, 6, 9, 12, 15, 18, 21];

// Drawing is a day by the hour: a line for each project, and in it a strip for each task of kamar's, one under the other when
// they went at once.
export function Drawing({ strips, day, today, frame }: { strips: HistoryStrip[]; day: string; today: string; frame: FrameData }) {
  const address = useAddress();
  const work = useQuery("work");
  const phone = usePhone();
  const [over, setOver] = useState<HistoryStrip>();
  const box = useRef<HTMLDivElement>(null);
  const first = Math.min(...strips.map((s) => s.from));
  useLayoutEffect(() => {
    const el = box.current!;
    // From the hour written before the first strip, for it not to be cut.
    el.scrollLeft = (Math.floor(first / 180) * 180 * el.scrollWidth) / dayMinutes;
  }, [day, first]);
  useInSight(box, '[aria-current="true"]', `${day} ${first} ${work}`);
  const names = frame.projects.map((p) => p.name);
  const projects = drawnBy(strips, names, phone ? touch : least);
  const line = phone ? 30 : 21;
  const tall = (lines: number) => ({ height: lines * line + 9 });
  const said = over && strips.includes(over) ? over : undefined;
  return (
    <section aria-label={t("history.hours")} className="mt-3.5" data-drawing={day}>
      <p aria-hidden="true" className="flex h-5 min-w-0 items-center gap-2 text-app-mut text-app-sm phone:hidden" data-over={said?.task || ""}>
        {said ? (
          <>
            <StateIcon standing={standingOfKind(said.kind)} />
            <span className="min-w-0 truncate font-medium text-app-fg">{unmarked(said.title)}</span>
            <span className="shrink-0 tabular-nums">{whenOf(said, today)}</span>
          </>
        ) : (
          t("history.hours")
        )}
      </p>
      <div className="flex">
        <div className="w-32 shrink-0 pt-5 @max-[600px]:w-6.5">
          {projects.map((p) => (
            <div className="flex items-start gap-2 border-app-line/60 border-t pt-1.25 pe-2" data-drawn-project={p.name} key={p.name} style={tall(p.lines)} title={p.name}>
              <ProjectMark at={Math.max(0, names.indexOf(p.name))} name={p.name} />
              <span className="min-w-0 truncate font-medium text-app-fg2 text-app-sm @max-[600px]:hidden">{p.name}</span>
            </div>
          ))}
        </div>
        <div className={cn(sideways, "min-w-0 flex-1")} ref={box}>
          <div className="relative min-w-160 overflow-hidden">
            {hours.map((h) => (
              <span
                aria-hidden="true"
                className="absolute inset-y-0 border-app-line/60 border-s ps-1 text-2xs text-app-mut leading-5 tabular-nums"
                key={h}
                style={{ insetInlineStart: `${part(h * 60)}%` }}
              >
                {hourAt(h * 60)}
              </span>
            ))}
            <div className="relative pt-5" key={day}>
              {projects.map((p) => (
                <div className="relative border-app-line/60 border-t" data-drawn={p.name} key={p.name} style={tall(p.lines)}>
                  {p.strips.map(({ strip: s, line: n }) => {
                    const { from, to } = spanOf(s, least);
                    const room = spanOf(s, touch);
                    // A strip is drawn 1 px narrower than its minutes.
                    const ofStrip = (minutes: number) => {
                      const times = minutes / (to - from);
                      return `calc(${times * 100}% + ${times}px)`;
                    };
                    const says = `${unmarked(s.title)} · ${p.name} · ${t(`history.kind.${s.kind}`)} · ${whenOf(s, today)}`;
                    return (
                      <a
                        aria-current={s.task === work || undefined}
                        aria-label={says}
                        className={cn(
                          "absolute cursor-pointer rounded-[3px] hover:brightness-110 aria-[current=true]:outline-2 aria-[current=true]:outline-app-fg aria-[current=true]:outline-solid",
                          colorOf(s.kind),
                          s.before && "rounded-s-none",
                          s.after && "rounded-e-none",
                          s.off && "opacity-20",
                          rise,
                          glide,
                          focus,
                        )}
                        data-line={n}
                        data-off={s.off || undefined}
                        data-strip={s.task}
                        key={s.task}
                        onBlur={() => setOver(undefined)}
                        onFocus={() => setOver(s)}
                        onMouseEnter={() => setOver(s)}
                        onMouseLeave={() => setOver(undefined)}
                        style={{
                          insetInlineStart: `${part(from)}%`,
                          width: `calc(${part(to - from)}% - 1px)`,
                          top: n * line + 5,
                          height: line - 4,
                        }}
                        {...link(historyAddress(filterOf(address), { day: dayOf(address), work: s.task }))}
                      >
                        {phone && (
                          <i
                            aria-hidden="true"
                            className="absolute -inset-y-0.5"
                            data-touch=""
                            style={{ insetInlineStart: ofStrip(room.from - from), width: ofStrip(room.to - room.from) }}
                          />
                        )}
                      </a>
                    );
                  })}
                </div>
              ))}
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
