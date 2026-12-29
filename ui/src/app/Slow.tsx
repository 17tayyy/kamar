import { ChevronRight } from "lucide-react";
import { useEffect, useState, type MouseEvent } from "react";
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
import { box, focus, heading } from "./look";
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

// press unfolds a row, or folds it, and leaves its button where it was as the one over it folds.
function press(e: MouseEvent<HTMLElement>, row?: SlowName) {
  const button = e.currentTarget;
  const { top } = button.getBoundingClientRect();
  flushSync(() => unfold(row));
  const page = button.closest("[data-performance]");
  if (page) page.scrollTop += button.getBoundingClientRect().top - top;
}

function Row({ row: r, data, frame }: { row: SlowRow; data: Performance; frame: FrameData }) {
  const open = viewOf(useAddress()).slow === r.row;
  const n = r.works.length;
  const why = whyOf(r, data.alone_off);
  return (
    <section className="border-app-line border-b last:border-b-0" data-slow={r.row}>
      <div className="flex min-h-9.5 items-center gap-2.25 px-3.5 py-1.75 phone:px-3.25 phone:py-2.75">
        <span className="min-w-5.5 shrink-0 font-semibold text-[15px] tabular-nums" data-n="">
          {n}
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="font-medium phone:text-app-touch" id={`slow-${r.row}-name`}>
            {tn(`perf.slow.${r.row}`, n)}
          </h3>
          <p className="break-words text-app-mut text-app-xs phone:text-app" data-why="">
            {why.charAt(0).toUpperCase() + why.slice(1)}
          </p>
        </div>
        <button
          aria-controls={open ? `slow-${r.row}` : undefined}
          aria-describedby={`slow-${r.row}-name`}
          aria-expanded={open}
          // As wide with either word, or the text beside it would wrap anew as the row unfolds.
          className={cn(
            "h-6.75 min-w-20 shrink-0 cursor-pointer whitespace-nowrap rounded-app-row border border-app-line bg-app-card px-2.25 font-medium text-app-sm shadow-app hover:bg-app-hov phone:h-app-touch phone:min-w-22 phone:px-3",
            focus,
          )}
          data-unfold=""
          onClick={(e) => press(e, open ? undefined : r.row)}
          type="button"
        >
          {t(open ? "perf.slow.close" : "perf.slow.which")}
        </button>
      </div>
      {open && <Works data={data} frame={frame} key={`${data.week} ${data.repo ?? ""}`} row={r} />}
    </section>
  );
}

// Slow is what kept the works of the week from going without the user, a row for each thing that did, with its works in it.
export function Slow({ rows, data, frame }: { rows: SlowRow[]; data: Performance; frame: FrameData }) {
  return (
    <section data-slows="">
      <h2 className={heading}>
        {t("perf.slow")}
        {rows.length > 1 && <span className="font-normal text-app-mut">{t("perf.slow.note")}</span>}
      </h2>
      {rows.length ? (
        <div className={box}>
          {rows.map((r) => (
            <Row data={data} frame={frame} key={r.row} row={r} />
          ))}
        </div>
      ) : (
        <p className="rounded-app-card border border-app-line2 border-dashed px-4 py-5 text-center text-app-mut" data-slow-none="">
          {t("perf.slow.none")}
        </p>
      )}
    </section>
  );
}
