import { ChevronLeft, ChevronRight, Clock, FileText, GitMerge, LoaderCircle, PencilLine, ShieldCheck, Tag } from "lucide-react";
import { useContext, useMemo, useState, type ReactNode } from "react";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { Placed } from "~/data/board";
import { historyAddress, type DayText, type History, type HistoryDay, type HistoryHead, type HistoryRow } from "~/data/history";
import { inboxHome, workAddress, workOf } from "~/data/whole";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress } from "~/router";
import { took, usd, whyWords } from "~/work/format";
import { usePhone } from "~/work/phone";
import { gistOf, Lines, titleOf as askedBy } from "./BoardBits";
import { CardFacts, CardTop, cover, keyOf, workTitle } from "./BoardCard";
import { awaySays } from "./historyAway";
import { plainText, shotsOf, sumOf } from "./historyBands";
import { awayDay, dateName, isAside, Marked, openAt, unfold, useListed, useView, waitKey, waitsShut, type Look } from "./historyView";
import { Bands, Heading, titleOf } from "./HistoryRows";
import { moreOf } from "./inboxView";
import { focus, iconButton, plainButton, reviewLink, rise } from "./look";
import { Mark } from "./ProjectMark";
import { StateIcon, standingOfKind } from "./StateIcon";

// A day of the history: what it was about, what it adds up to, its captures and all that ended in it. What ended while the
// user was away goes the same way, with what waits for them first.

// Stat is one of the figures of a day. With to it opens what it counts.
function Stat({ is, icon, children, says, hint, to }: { is: string; icon?: ReactNode; children: ReactNode; says: string; hint?: string; to?: string }) {
  const looks = "grid min-w-0 gap-px whitespace-nowrap";
  const all = (
    <>
      <span className="flex items-center gap-1.75 font-medium tabular-nums">
        {icon && <span className="flex shrink-0 text-app-mut [&>svg]:size-3.75">{icon}</span>}
        {children}
      </span>
      <span className="text-app-mut text-app-sm">{says}</span>
    </>
  );
  return to ? (
    <a
      className={cn(looks, "content-center rounded-app-badge phone:-my-0.75 phone:min-h-app-touch hover:[&>span:last-child]:text-app-fg", focus)}
      data-stat={is}
      title={hint}
      {...link(to)}
    >
      {all}
    </a>
  ) : (
    <div className={looks} data-stat={is} title={hint}>
      {all}
    </div>
  );
}

// Stats are what some rows add up to: only what there is.
function Stats({ of: d, waits = 0 }: { of: Omit<HistoryHead, "day">; waits?: number }) {
  const { merged = 0, alone, failed, reviews = 0, reports = 0, versions = [], worked = 0, additions = 0, deletions = 0, cost_usd, unpriced = 0 } = d;
  if (!waits && !d.works && !reviews && !reports && !versions.length) return null;
  return (
    <div className="mx-3 mt-4.5 flex flex-wrap gap-x-11 gap-y-3 border-app-line border-y py-3.5 @max-[760px]:gap-x-6.5 phone:mx-2 phone:mt-3.5 phone:gap-x-6" data-stats="">
      {waits > 0 && (
        <Stat icon={<StateIcon standing={{ state: "review", place: "waiting" }} />} is="waits" says={t("history.stat.waits")} to={inboxHome}>
          {waits}
        </Stat>
      )}
      {merged > 0 && (
        <Stat hint={alone ? t("history.aloneHint") : undefined} icon={<GitMerge />} is="merged" says={alone ? tn("history.stat.alone", alone) : t("history.stat.merged")}>
          {tn("history.prs", merged)}
        </Stat>
      )}
      {failed > 0 && (
        <Stat icon={<StateIcon standing={standingOfKind("failed")} />} is="failed" says={t("history.stat.failed")} to={historyAddress({ filter: "failed" })}>
          {tn("history.works", failed)}
        </Stat>
      )}
      {reviews > 0 && (
        <Stat icon={<ShieldCheck />} is="reviews" says={t("history.stat.reviews")}>
          {tn("history.prs", reviews)}
        </Stat>
      )}
      {reports > 0 && (
        <Stat icon={<FileText />} is="reports" says={t("history.stat.reports")} to={historyAddress({ filter: "report" })}>
          {tn("history.sum.report", reports)}
        </Stat>
      )}
      {versions.length > 0 && (
        <Stat icon={<Tag />} is="versions" says={t("history.stat.versions")}>
          {versions.length > 1 ? tn("history.sum.versions", versions.length) : versions[0]}
        </Stat>
      )}
      {worked > 0 && (
        <Stat icon={<Clock />} is="worked" says={t("history.stat.worked")}>
          {took(worked)}
        </Stat>
      )}
      {additions + deletions > 0 && (
        <Stat is="lines" says={t("history.stat.lines")}>
          <Lines added={additions} taken={deletions} tinted />
        </Stat>
      )}
      {(cost_usd !== undefined || unpriced > 0) && (
        <Stat hint={t("history.cost")} is="cost" says={cost_usd !== undefined && unpriced ? tn("history.stat.costBut", unpriced) : t("history.stat.cost")}>
          {cost_usd === undefined ? t("history.stat.unknown") : usd(cost_usd)}
        </Stat>
      )}
    </div>
  );
}

function Shot({ row: r }: { row: HistoryRow }) {
  const address = useAddress();
  const [broken, setBroken] = useState(false);
  if (broken) return null;
  const ref = r.issue || (r.pull ? t("history.pull", { n: r.pull.split("#")[1] }) : "");
  return (
    <a
      className={cn("min-w-0 rounded-app-card @max-[640px]:nth-[n+4]:hidden not-phone:@max-[900px]:nth-[n+5]:hidden phone:w-55 phone:shrink-0 phone:nth-[n+4]:block", focus)}
      data-shot={r.key}
      title={titleOf(r)}
      {...link(openAt(address, r))}
    >
      <img
        alt=""
        className="aspect-[1.6] w-full rounded-app-card border border-app-line2 bg-white object-cover object-top"
        loading="lazy"
        onError={() => setBroken(true)}
        src={r.image!.url}
      />
      <span className="mt-1.75 flex gap-2 text-app-fg2 text-app-sm">
        <span className="min-w-0 truncate">{titleOf(r)}</span>
        <span className="ms-auto shrink-0 text-app-mut @max-[640px]:hidden">{ref}</span>
      </span>
    </a>
  );
}

const Shots = ({ rows }: { rows: HistoryRow[] }) =>
  rows.length ? (
    <div
      className="mx-3 mt-4.5 mb-1.5 grid grid-cols-5 gap-3 @max-[640px]:grid-cols-3 not-phone:@min-[640px]:@max-[900px]:grid-cols-4 phone:mx-0 phone:mt-3.5 phone:flex phone:overflow-x-auto phone:px-2 phone:[scrollbar-width:none]"
      data-shots=""
    >
      {rows.map((r) => (
        <Shot key={r.key} row={r} />
      ))}
    </div>
  ) : null;

// ask has an agent write the text of a day. It is said at once, before kamar takes it.
const ask = (day: string) =>
  act(() => api("/history/text", { day }), {
    change: (path, data) => {
      if (path.split("?")[0] !== "/history") return data;
      const all = data as History;
      return { ...all, days: all.days?.map((d) => (d.day === day ? { ...d, asks: false, text: { ...d.text, writing: true, error: undefined } } : d)) };
    },
  });

// Told is what an agent wrote of a day, or else what its works say in a sentence and how to have it written.
function Told({ of: d }: { of: HistoryDay }) {
  const { summary, writing, error, why }: DayText = d.text ?? {};
  const says = summary || plainText(d.rows);
  return (
    <div className="mt-1.5 max-w-190" data-told={summary ? "written" : "plain"}>
      {says && <p className="text-pretty leading-5.5 wrap-anywhere">{says}</p>}
      {writing && (
        <p className="mt-2 flex items-center gap-2 text-app-md text-app-mut" role="status">
          <LoaderCircle className="size-3.5 animate-spin motion-reduce:animate-none" />
          {t("history.text.writing")}
        </p>
      )}
      {!writing && error && (
        <p className="mt-2 text-app-md text-app-mut wrap-anywhere" data-text-failed="" title={error}>
          {why ? t(`history.text.failed.${why}`) : whyWords(error) ? t("history.text.failedFor", { why: whyWords(error) }) : t("history.text.failed")}
        </p>
      )}
      {d.asks && (
        <button className={cn(plainButton, "mt-2.5", focus)} data-deed="day-text" onClick={() => void ask(d.day)} title={t("history.text.hint")} type="button">
          <PencilLine />
          {t(error ? "history.text.again" : "history.text.write")}
        </button>
      )}
    </div>
  );
}

export const None = ({ says }: { says: string }) => (
  <p className="px-3 py-3 text-app-mut phone:px-2" data-none="" role="status">
    {says}
  </p>
);

// Beside are the arrows to the day before and the one after, of those with something.
export function DayArrows({ data, project, day, className }: { data: History; project: string; day: string; className?: string }) {
  const { heads } = useListed(data, project, day);
  const before = heads.find((d) => d.day < day);
  const after = heads.findLast((d) => d.day > day);
  const arrow = cn(iconButton, "phone:size-app-touch", focus);
  return (
    <span className={cn("flex", className)}>
      {([before, after] as const).map((d, i) => {
        const [says, Icon] = i ? ([t("history.day.after"), ChevronRight] as const) : ([t("history.day.before"), ChevronLeft] as const);
        return d ? (
          <a aria-label={says} className={arrow} data-turn={d.day} key={i} title={says} {...link(historyAddress({}, { day: d.day }))}>
            <Icon />
          </a>
        ) : (
          <span aria-hidden="true" className={cn(arrow, "pointer-events-none opacity-35")} key={i}>
            <Icon />
          </span>
        );
      })}
    </span>
  );
}

// Failed is why what was asked for did not come, and how to ask again.
export const Failed = ({ why, retry }: { why: string; retry: () => void }) => (
  <div className="flex flex-wrap items-center gap-3 px-3 py-4 text-app-mut phone:px-2" role="alert">
    <span className="wrap-anywhere">{why}</span>
    <button className={cn(plainButton, focus)} onClick={retry} type="button">
      {t("gate.retry")}
    </button>
  </div>
);

export const Top = ({ title, beside, end, children }: { title: string; beside?: string; end?: ReactNode; children?: ReactNode }) => (
  <header className="px-3 pt-6 phone:px-2 phone:pt-3.5">
    <h2 className="flex items-center gap-2.5 font-semibold text-app-xl phone:flex-wrap">
      {title}
      {beside && <span className="font-normal text-app-md text-app-mut tracking-normal">{beside}</span>}
      {end}
    </h2>
    {children}
  </header>
);

interface Props {
  data: History;
  project: string;
  look: Look;
  today: string;
  phone: boolean;
}

export function DayPage({ data, project, look, today, phone }: Props) {
  const { day, head, whole, failed, bands } = look;
  const shots = useMemo(() => shotsOf(bands, 5), [bands]);
  const [first, rest] = [bands.filter((b) => b.is === "reports"), bands.filter((b) => b.is !== "reports")];
  return (
    <section className={rise} data-day={day} data-look="day" key={day}>
      <Top end={!phone && <DayArrows className="-me-1 ms-auto" data={data} day={day} project={project} />} title={dateName(day, today)}>
        {whole && <Told of={whole} />}
      </Top>
      {head && <Stats of={head} />}
      {whole ? (
        <>
          <Bands bands={first} cards where={day} />
          <Shots rows={shots} />
          <Bands bands={rest} where={day} />
          {!whole.rows.length && <None says={t("history.noneDay")} />}
        </>
      ) : failed ? (
        <Failed {...failed} />
      ) : (
        <None says={t("frame.loading")} />
      )}
    </section>
  );
}

// WaitCard is what waits for the user, as the board has it, with what it looks like.
function WaitCard({ placed: p }: { placed: Placed }) {
  const [broken, setBroken] = useState(false);
  const id = workOf(p);
  const on = useContext(Marked) === waitKey(p);
  const image = p.column === "waiting" ? p.card.pull?.image : undefined;
  const pulls = p.column !== "waiting" || p.card.kind === "pull";
  const gist = pulls ? gistOf(p) : moreOf(p);
  return (
    <article
      aria-current={on || undefined}
      className="relative flex min-w-0 flex-col overflow-hidden rounded-app-card border border-app-line bg-app-card shadow-app hover:border-app-line2 aria-[current=true]:border-app-fg aria-[current=true]:ring-1 aria-[current=true]:ring-app-fg has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-app-blue"
      data-row={waitKey(p)}
    >
      {image && !broken && (
        <img
          alt=""
          className="aspect-[1.75] w-full border-app-line border-b bg-white object-cover object-top phone:aspect-[2.3]"
          loading="lazy"
          onError={() => setBroken(true)}
          src={image.url}
        />
      )}
      <div className="flex flex-1 flex-col p-3 pt-2.5">
        <div className="flex items-center gap-2">
          <Mark name={p.card.project} />
          <div className="min-w-0 flex-1">
            <CardTop placed={p} />
          </div>
        </div>
        <h4 className="mt-1.5 line-clamp-3 text-pretty font-medium wrap-anywhere">
          <a className={cover} {...link(!id ? inboxHome : isAside(p) ? workAddress(id, "waiting") : historyAddress({}, { day: awayDay, work: id }))}>
            {pulls ? workTitle(p) : askedBy(p)}
          </a>
        </h4>
        {gist && <p className="mt-1 mb-1 line-clamp-3 text-app-md text-app-mut wrap-anywhere">{gist}</p>}
        <div className="mt-auto">
          <CardFacts placed={p} />
        </div>
      </div>
    </article>
  );
}

// The most that wait shown at once; the rest are in the inbox.
const mostWaits = { phone: 4, other: 8 };

export function AwayPage({ look }: { look: Look }) {
  const { unfolded } = useView();
  const phone = usePhone();
  const { rows, bands, away, waits } = look;
  const sum = useMemo(() => sumOf(rows), [rows]);
  const says = plainText(rows);
  const none = !rows.length && !waits.length;
  return (
    <section className={rise} data-look="new">
      <Top beside={away.since ? awaySays(away) : undefined} title={t("history.away")}>
        {says && (
          <p className="mt-1.5 max-w-190 text-pretty leading-5.5 wrap-anywhere" data-told="plain">
            {says}
          </p>
        )}
      </Top>
      <Stats of={sum} waits={waits.length} />
      {waits.length > 0 && (
        <section data-is="waits">
          <Heading
            end={
              <a className={cn(reviewLink, "-me-2", focus)} data-review="" {...link(inboxHome)}>
                {waits.length > 1 ? t("history.reviewAll", { n: waits.length }) : t("history.review")}
              </a>
            }
            icon={<StateIcon standing={{ state: "review", place: "waiting" }} />}
            name={t("history.band.waits")}
            open={!unfolded.includes(waitsShut)}
            press={() => unfold(waitsShut)}
            says={waits.length}
          />
          {!unfolded.includes(waitsShut) && (
            <div className="grid grid-cols-4 gap-3 px-3 pt-2.5 pb-1 @max-[900px]:grid-cols-3 @max-[640px]:grid-cols-2 @max-[420px]:grid-cols-1 phone:grid-cols-1 phone:px-2">
              {waits.slice(0, mostWaits[phone ? "phone" : "other"]).map((p) => (
                <WaitCard key={keyOf(p)} placed={p} />
              ))}
            </div>
          )}
        </section>
      )}
      <Bands
        bands={bands}
        cards
        dated={
          rows.some((r) => r.day !== rows[0].day)
            ? rows
                .map((r) => r.day!)
                .sort()
                .at(-1)
            : undefined
        }
        where="new"
      />
      {none && <None says={t("history.away.none")} />}
    </section>
  );
}
