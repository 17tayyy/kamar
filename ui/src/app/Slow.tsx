import { ChevronRight } from "lucide-react";
import { useEffect, useState } from "react";
import { flushSync } from "react-dom";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import type { FrameData } from "~/data/frame";
import { idOf, isRow } from "~/data/history";
import { followed, performanceAddress, viewOf, type Performance, type SlowName, type SlowRow, type SlowWork } from "~/data/performance";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { shortRepo, usd, whysText, whyWords } from "~/work/format";
import { usePhone } from "~/work/phone";
import { BoardMenu } from "./BoardMenu";
import { Mark } from "./History";
import { standingOfKind } from "./historyView";
import { box, draws, focus, glide, rise, smallButton } from "./look";
import { card, cardTitle } from "./PerformanceCards";
import { actionsOfTop, unfold } from "./performanceView";
import { lower, missOf } from "./Prs";
import { StateIcon } from "./StateIcon";

// How many works a row shows until the rest are asked for.
const most = 8;

const last = ["unknown", "other"];

// groupsOf are the works by what each gives, the largest group first, and what nothing is known of last.
function groupsOf(works: SlowWork[], keysOf: (w: SlowWork) => string[]) {
  const all = new Map<string, SlowWork[]>();
  for (const w of works) for (const key of keysOf(w)) all.set(key, [...(all.get(key) ?? []), w]);
  return [...all].sort(([x, a], [y, b]) => Number(last.includes(x)) - Number(last.includes(y)) || b.length - a.length);
}

function median(all: number[]) {
  const sorted = [...all].sort((x, y) => x - y);
  const half = Math.floor(sorted.length / 2);
  return sorted.length % 2 ? sorted[half] : (sorted[half - 1] + sorted[half]) / 2;
}

const timesOf = (w: SlowWork) => (w.ways ?? []).reduce((sum, way) => sum + way.n, 0);

// lackOf is what a pull request lacked, in the words of the page of the pull requests.
function lackOf({ lacked, repo = "" }: SlowWork): string {
  if (!lacked) return t("perf.slow.unknown");
  if (!lacked.code) return t("perf.slow.person");
  return lacked.code === "off" ? t("perf.slow.offIn", { repo: shortRepo(repo) }) : lower(missOf(lacked));
}

// ofEach are what a pull request lacks with a detail that is only its own: a path, a number of lines or a test.
const ofEach = ["protected", "size", "tests"] as const;

// lackKey is the group of a pull request by what it lacked: those of a repository that merges none go by it, and those of
// ofEach by what they lacked alone.
function lackKey({ lacked, repo = "" }: SlowWork): string {
  if (!lacked) return "unknown";
  if (lacked.code === "off") return "off " + repo;
  return ofEach.find((code) => code === lacked.code) ?? `${lacked.code} ${lacked.detail ?? ""}`;
}

const failOf = (w: SlowWork) => whyWords(w.why) || t("perf.slow.other");

// The reasons that say something of their work, such as its rounds or its pull request.
const particular = [
  "gates",
  "proofs",
  "workMap",
  "reviewer",
  "workerStopped",
  "workerStoppedByHand",
  "computerPaused",
  "computerNoRoom",
  "conflicts",
  "conflictsStill",
  "failsMerged",
  "baseBroken",
] as const;

// sharedOf is why several works failed, without what is of each.
function sharedOf(code: string): string {
  const one = particular.find((c) => c === code);
  return (one ? t(`perf.slow.fails.${one}`) : whysText(code, "")) || t("perf.slow.other");
}

const each = (n: number, why: string) => t("perf.slow.in", { n, why });

// whyOf says in words why the works of a row are in it. A work may count in more than one reason.
function whyOf({ row, works }: SlowRow, off?: boolean): string {
  switch (row) {
    case "rounds": {
      const n = median(works.map((w) => w.rounds ?? 0)).toLocaleString(locale);
      const why = groupsOf(works, (w) => (w.causes ?? []).map((c) => t(`perf.slow.cause.${c.of}`))).map(([cause, of]) => t("perf.slow.for", { n: of.length, why: cause }));
      return [t("perf.slow.median", { n }), why.join(", ")].join(" · ");
    }
    case "user": {
      const ways = new Map<NonNullable<SlowWork["ways"]>[number]["of"], number>();
      for (const way of works.flatMap((w) => w.ways ?? [])) ways.set(way.of, (ways.get(way.of) ?? 0) + way.n);
      const how = [...ways].sort(([, x], [, y]) => y - x).map(([way, n]) => t(`perf.slow.way.${way}`, { n }));
      return [
        tn(
          "perf.slow.times",
          works.reduce((sum, w) => sum + timesOf(w), 0),
        ),
        how.join(", "),
      ].join(" · ");
    }
    case "pulls":
      if (off) return t("perf.slow.off");
      return groupsOf(works, (w) => [lackKey(w)])
        .map(([key, of]) => {
          const [first] = of;
          if (first.lacked?.code === "off") return t("perf.slow.offAt", { n: of.length, repo: shortRepo(first.repo ?? "") });
          const shared = ofEach.find((code) => code === key);
          return each(of.length, of.length > 1 && shared ? t(`perf.slow.${shared}`) : lackOf(first));
        })
        .join(" · ");
    case "failed":
      return groupsOf(works, (w) => [whyWords(w.why) ? w.why_code || w.why! : "other"])
        .map(([code, of]) => {
          const same = of.every((w) => failOf(w) === failOf(of[0]));
          return each(of.length, same ? failOf(of[0]) : sharedOf(code));
        })
        .join(" · ");
  }
}

// ownOf is what a row says of one of its works.
function ownOf(row: SlowName, w: SlowWork): string {
  if (row === "rounds") return (w.causes ?? []).map((c) => `${t(`perf.slow.cause.${c.of}`)} ${c.n}`).join(", ");
  if (row === "pulls") return lackOf(w);
  return row === "failed" ? failOf(w) : w.said ? t("perf.slow.said", { said: w.said }) : "";
}

function Work({ row, work: w, open, frame }: { row: SlowName; work: SlowWork; open: boolean; frame: FrameData }) {
  const phone = usePhone();
  const view = viewOf(useAddress());
  const own = ownOf(row, w);
  const mark = <Mark frame={frame} name={w.project} />;
  return (
    <a
      aria-current={open || undefined}
      className={cn(
        "flex min-h-10 w-full min-w-0 items-center gap-2.5 border-app-line border-b px-3.5 py-1.75 text-start last:border-b-0 hover:bg-app-hov aria-[current=true]:bg-app-sel phone:min-h-13 phone:items-start phone:px-3.25 phone:py-2.75",
        focus,
        "focus-visible:-outline-offset-2",
      )}
      data-row={w.key}
      {...link(performanceAddress(view, idOf(w), row))}
      {...contextMenu(() => <BoardMenu actions={actionsOfTop(w)} close={closeMenu} />)}
    >
      <span className="grid shrink-0 phone:mt-1">
        <StateIcon standing={standingOfKind(w.kind!)} />
      </span>
      <span className="flex min-w-0 flex-1 items-center gap-3 @max-[760px]:flex-col @max-[760px]:items-stretch @max-[760px]:gap-0.5">
        <span className="min-w-0 flex-1 truncate font-medium phone:line-clamp-2 phone:whitespace-normal phone:text-app-touch" data-title="">
          {unmarked(w.title)}
        </span>
        <span className="flex min-w-0 max-w-[58%] shrink-0 items-center gap-1.5 text-app-mut text-app-sm tabular-nums @max-[760px]:max-w-none" data-own="">
          {phone && mark}
          {own && (
            <span className="min-w-0 truncate" title={own}>
              {own}
            </span>
          )}
          {row === "user" && (
            <span className="shrink-0" data-times="">
              {own && "· "}
              {tn("perf.slow.times", timesOf(w))}
            </span>
          )}
        </span>
      </span>
      {!phone && (
        <>
          {mark}
          <span className="min-w-16 shrink-0 text-end text-app-sm tabular-nums" data-cost="">
            {usd(w.cost_usd)}
          </span>
        </>
      )}
    </a>
  );
}

const foot =
  "flex min-h-9.5 w-full cursor-pointer items-center gap-1 border-app-line border-b px-3.5 font-medium text-app-mut text-app-sm last:border-b-0 hover:text-app-fg phone:min-h-app-touch phone:px-3.25";

// Works are those of an unfolded row: the first ones, and all of them once asked for or once J reaches one of the rest.
function Works({ row: { row, works }, data, frame }: { row: SlowRow; data: Performance; frame: FrameData }) {
  const work = useQuery("work");
  const here = followed(data, useAddress()).from === row;
  const at = here ? works.findIndex((w) => isRow(w, work)) : -1;
  const [whole, setWhole] = useState(false);
  const all = whole || at >= most;
  useEffect(() => {
    if (all) setWhole(true);
  }, [all]);
  return (
    <div className="border-app-line border-t bg-app-soft" data-slow-works={row} id={`slow-${row}`}>
      {(all ? works : works.slice(0, most)).map((w, i) => (
        <Work frame={frame} key={w.key} open={i === at} row={row} work={w} />
      ))}
      {!all && works.length > most && (
        <button className={cn(foot, focus, "focus-visible:-outline-offset-2")} data-slow-more="" onClick={() => setWhole(true)} type="button">
          {t("perf.slow.more", { n: works.length - most })}
        </button>
      )}
      {row === "pulls" && (
        <a className={cn(foot, focus, "focus-visible:-outline-offset-2 [&>svg]:size-3.5")} data-slow-rule="" {...link("/settings/automerge")}>
          {t("perf.slow.rule")}
          <ChevronRight aria-hidden="true" />
        </a>
      )}
    </div>
  );
}

// press unfolds a row, or folds it, and moves the page only when what it unfolds would start out of sight.
function press(row?: SlowName) {
  flushSync(() => unfold(row));
  const works = document.querySelector("[data-slow-open]");
  if (works && works.getBoundingClientRect().top > innerHeight - 120) works.scrollIntoView?.({ block: "center" });
}

function Row({ row: r, most, off }: { row: SlowRow; most: number; off?: boolean }) {
  const open = viewOf(useAddress()).slow === r.row;
  const n = r.works.length;
  return (
    <section data-slow={r.row}>
      <button
        aria-controls={open ? `slow-${r.row}` : undefined}
        aria-expanded={open}
        className={cn("-mx-2 block w-[calc(100%+16px)] cursor-pointer rounded-app-row px-2 py-2 text-start hover:bg-app-hov aria-expanded:bg-app-sel", focus)}
        data-unfold=""
        onClick={() => press(open ? undefined : r.row)}
        type="button"
      >
        <span className="flex items-baseline gap-3">
          <span className="min-w-0 flex-1 font-medium phone:text-app-touch" data-name="">
            {t(`perf.slow.short.${r.row}`)}
          </span>
          <span className="shrink-0 text-app-mut tabular-nums" data-n="">
            {tn(r.row === "pulls" ? "perf.slow.nPulls" : "perf.slow.n", n)}
          </span>
        </span>
        <span aria-hidden="true" className="mt-1.5 block h-1.5 overflow-hidden rounded-full bg-app-track">
          <i className={cn("block h-full rounded-full bg-app-on", draws, glide)} style={{ width: `${(n / most) * 100}%` }} />
        </span>
        <span className="mt-1.5 block truncate text-app-mut text-app-xs" data-why="">
          {whyIn(r, off)}
        </span>
      </button>
    </section>
  );
}

// whyIn is why the works of a row are in it, as a sentence.
function whyIn(r: SlowRow, off?: boolean) {
  const why = whyOf(r, off);
  return why.charAt(0).toUpperCase() + why.slice(1);
}

// fold folds a row from the card of its works, and leaves the focus in the row, since the button that had it goes.
function fold(row: SlowName) {
  press();
  document.querySelector<HTMLElement>(`[data-slow="${row}"] [data-unfold]`)?.focus();
}

// Unfolded is the row that was pressed: what it is, the whole of why, and its works, under the cards and as wide as both.
function Unfolded({ row: r, data, frame }: { row: SlowRow; data: Performance; frame: FrameData }) {
  const name = tn(`perf.slow.${r.row}`, r.works.length);
  return (
    <section className={cn(box, "col-span-full min-w-0", rise)} data-slow-open={r.row}>
      <div className="flex items-start gap-3 px-3.5 py-2.5 phone:px-3.25">
        <div className="min-w-0 flex-1">
          <h3 className="font-medium phone:text-app-touch">{`${r.works.length} ${r.row === "pulls" ? name : lower(name)}`}</h3>
          <p className="break-words text-app-mut text-app-xs phone:text-app" data-whole="">
            {whyIn(r, data.alone_off)}
          </p>
        </div>
        <button className={cn(smallButton, focus)} data-fold="" onClick={() => fold(r.row)} type="button">
          {t("perf.slow.close")}
        </button>
      </div>
      <Works data={data} frame={frame} key={`${r.row} ${data.week} ${data.repo ?? ""}`} row={r} />
    </section>
  );
}

// Slow is what kept the works of the week from going without the user, a bar for each thing that did, the longest first. One
// pressed shows its works under it. In a week with no work it stays and says so, so that the curve at its side is as wide and
// its weeks stay where they are pressed. An answer kept from before kamar gave what slows it down says nothing.
export function Slow({ data, frame, idle }: { data: Performance; frame: FrameData; idle: boolean }) {
  const slow = viewOf(useAddress()).slow;
  const rows = (!idle && data.slow) || [];
  const none = idle ? t("perf.nothing") : data.slow && t("perf.slow.none");
  const open = rows.find((r) => r.row === slow);
  const most = Math.max(...rows.map((r) => r.works.length));
  return (
    <>
      <section className={card} data-slows="">
        <h2 className={cardTitle}>{t("perf.slow")}</h2>
        {rows.length ? (
          <div className="mt-2 flex flex-col gap-1">
            {rows.map((r, place) => (
              // By its place, so that its bar glides to another week's and does not draw itself again as the order changes.
              <Row key={place} most={most} off={data.alone_off} row={r} />
            ))}
          </div>
        ) : (
          none && (
            <p className="mt-3 rounded-app-row border border-app-line2 border-dashed px-4 py-5 text-center text-app-mut" data-slow-none="">
              {none}
            </p>
          )
        )}
      </section>
      {open && <Unfolded data={data} frame={frame} row={open} />}
    </>
  );
}
