import { ArrowRight, ListChecks, Plus, SquareKanban, TriangleAlert } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { Board, Column, Placed } from "~/data/board";
import { cardsOf, goesIn, ofProject, waitsFor } from "~/data/board";
import type { FrameData } from "~/data/frame";
import { t, tn } from "~/i18n";
import { boardViewKey, projectKey, store, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { usePhone } from "~/work/phone";
import { Card, type Drag, type Setting } from "./BoardCard";
import { BoardRow } from "./BoardRow";
import { startIssue } from "./boardActions";
import { focus, iconButton } from "./look";
import { note, type Noting } from "./noting";
import { ideaToIssue } from "./ownActions";
import { StateIcon, type Standing } from "./StateIcon";
import { firstWait } from "./beside";

const columns: Column[] = ["ideas", "issues", "working", "waiting", "ended"];
const headed: Record<Column, Standing> = {
  ideas: { state: "idea", place: "ideas" },
  issues: { state: "issue", place: "issues" },
  working: { state: "running", place: "running", phase: "gates" },
  waiting: { state: "review", place: "waiting" },
  ended: { state: "production", place: "done" },
};

// A task may wait twice, as with a question and with its pull request: what waits has a key of its own.
const keyOf = ({ card }: Placed) =>
  ("key" in card && card.key) ||
  ("from" in card && card.id) ||
  card.task ||
  ("issue" in card && card.issue && ("kind" in card ? card.kind + " " : "") + card.issue) ||
  ("pull" in card && String(card.pull)) ||
  String(card.title);
// isUnder says a card goes at the end of its column, under a heading: a task in the queue, and a pull request that goes in on
// its own, which waits for nobody.
const isUnder = (p: Placed) => (p.column === "working" && p.card.state === "queued") || (p.column === "waiting" && goesIn(p.card));

// What a long column draws at first, and what each step adds before its end is in sight.
const step = 40;
const near = 900;

// useGrowing says how many of the things of a list to draw: more as the user goes down it.
function useGrowing(total: number) {
  const [shown, setShown] = useState(step);
  const ref = useRef<HTMLDivElement>(null);
  const grow = useCallback(() => {
    const el = ref.current;
    if (el && el.scrollHeight - el.scrollTop - el.clientHeight < near) setShown((n) => (n < total ? n + step : n));
  }, [total]);
  // A tall window may have room for more than the first ones.
  useLayoutEffect(grow, [grow, shown]);
  return { ref, shown, onScroll: grow };
}

// BoardSetting is what the cards need to know of the rest. next are the first of all the ideas and of all the issues,
// whatever project is shown.
interface BoardSetting extends Omit<Setting, "first"> {
  next: unknown[];
}

function useSetting(frame: FrameData, phone: boolean, { ideas, issues }: Board): BoardSetting {
  return useMemo(() => ({ frame, places: frame.projects.map((p) => p.name), phone, next: [ideas[0], issues[0]] }), [frame, phone, ideas, issues]);
}

function counts(board: Board) {
  return {
    ideas: board.ideas.length,
    issues: board.issues.length,
    working: board.working.filter((w) => w.state !== "queued").length,
    waiting: waitsFor(board).length,
    ended: board.ended.length,
  };
}

// BoardTop is what the header says of the board, and how to see it.
export function BoardTop({ data }: { data: Board }) {
  const project = useStored(projectKey);
  const list = useStored(boardViewKey) === "list";
  const { working, waiting } = counts(ofProject(data, project));
  const views = [
    { on: !list, to: "", label: t("board.columns"), icon: SquareKanban },
    { on: list, to: "list", label: t("board.list"), icon: ListChecks },
  ];
  return (
    <>
      <span className="min-w-0 truncate text-app-mut text-app-sm" data-slot="board-summary">
        {t("board.summary", { n: working, waits: waiting ? tn("board.waits", waiting) : t("board.none.waiting").toLowerCase() })}
      </span>
      <span className="flex-1" />
      <span aria-label={t("board.view")} className="flex shrink-0 gap-px rounded-app-row bg-app-soft p-0.5" role="group">
        {views.map((v) => (
          <button
            aria-label={v.label}
            aria-pressed={v.on}
            className={cn(
              "grid h-6 w-7 cursor-pointer place-items-center rounded-app-badge text-app-mut hover:text-app-fg aria-pressed:bg-app-card aria-pressed:text-app-fg aria-pressed:shadow-app [&>svg]:size-3.75",
              focus,
            )}
            key={v.label}
            onClick={() => store(boardViewKey, v.to)}
            title={v.label}
            type="button"
          >
            <v.icon />
          </button>
        ))}
      </span>
    </>
  );
}

// BoardPage is the board: its columns side by side, one at a time on a phone, or the same as a list.
export function BoardPage({ data, frame }: { data: Board; frame: FrameData }) {
  const project = useStored(projectKey);
  const list = useStored(boardViewKey) === "list";
  const phone = usePhone();
  const board = useMemo(() => ofProject(data, project), [data, project]);
  const setting = useSetting(frame, phone, data);
  if (phone) return <PhoneColumns board={board} setting={setting} />;
  return list ? <Listed board={board} setting={setting} /> : <Columns board={board} setting={setting} />;
}

interface Whole {
  board: Board;
  setting: BoardSetting;
}

function Columns({ board, setting }: Whole) {
  const [dragged, setDragged] = useState<Placed>();
  const [over, setOver] = useState(false);
  const drag: Drag = {
    onDragStart: setDragged,
    onDragEnd: () => {
      setDragged(undefined);
      setOver(false);
    },
  };
  const n = counts(board);
  return (
    <div className="flex min-h-0 flex-1 gap-0.5 overflow-x-auto overflow-y-hidden px-2 pt-1.5 [scrollbar-width:thin]" data-board="columns">
      {columns.map((column) => {
        // One that goes after another is taken here too, to say why it does not start.
        const drop =
          dragged?.column === "ideas" && column === "issues"
            ? () => ideaToIssue(dragged.card, setting.frame.projects)
            : dragged?.column === "issues" && column === "working"
              ? () => startIssue(dragged.card, setting.frame.projects)
              : undefined;
        const takes = !!drop;
        return (
          <section
            aria-label={t(`board.${column}`)}
            className={cn(
              "@container flex min-h-0 min-w-61.5 max-w-110 flex-1 flex-col rounded-[10px]",
              takes && over && "bg-app-soft outline outline-app-line2 -outline-offset-1",
            )}
            data-board-column={column}
            key={column}
            {...(takes && {
              onDragOver: (e: React.DragEvent) => {
                e.preventDefault();
                setOver(true);
              },
              onDragLeave: (e: React.DragEvent) => !e.currentTarget.contains(e.relatedTarget as Node | null) && setOver(false),
              onDrop: (e: React.DragEvent) => {
                e.preventDefault();
                drag.onDragEnd();
                void drop();
              },
            })}
          >
            <header className="flex h-9 shrink-0 items-center gap-1.75 ps-2.5 pe-1.5">
              <span aria-hidden="true">
                <StateIcon standing={headed[column]} />
              </span>
              <h2 className="font-semibold text-app">{t(`board.${column}`)}</h2>
              {n[column] > 0 && <span className="text-app-mut text-app-sm tabular-nums">{n[column]}</span>}
              <span className="flex-1" />
              {column === "waiting" && <Review board={board} />}
              <NoteOne column={column} />
            </header>
            <ColumnBody board={board} column={column} drag={drag} setting={setting} />
          </section>
        );
      })}
    </div>
  );
}

function ColumnBody({ board, column, setting, drag, children }: Whole & { column: Column; drag?: Drag; children?: ReactNode }) {
  const all = cardsOf(board, column);
  const { ref, shown, onScroll } = useGrowing(all.length);
  const cards = all.slice(0, shown);
  const queue = cards.filter(isUnder);
  const draw = (p: Placed) => <Card drag={drag} key={keyOf(p)} placed={p} setting={{ ...setting, first: setting.next.includes(p.card) }} />;
  return (
    <div
      className="flex min-h-0 flex-1 flex-col gap-1.75 overflow-y-auto overscroll-y-contain px-1.5 pt-0.5 pb-6 text-app [scrollbar-width:none] phone:gap-2.25 phone:px-4 phone:pt-1 phone:pb-10"
      data-scrolls={column}
      onScroll={onScroll}
      ref={ref}
    >
      {children}
      {column === "issues" && <Sources board={board} />}
      {!all.length && <Nothing>{t(`board.none.${column}`)}</Nothing>}
      {cards.filter((p) => !isUnder(p)).map(draw)}
      {queue.length > 0 && (
        <h3 className="flex shrink-0 items-center gap-1.75 px-1 pt-2.25 pb-px font-medium text-app-mut text-app-xs after:h-px after:flex-1 after:bg-app-line phone:text-app">
          {t(column === "waiting" ? "prs.working" : "board.queue")}
          <span className="tabular-nums">{all.filter(isUnder).length}</span>
        </h3>
      )}
      {queue.map(draw)}
      {column === "ended" && cards.length === all.length && <Yesterday n={board.ended_yesterday} />}
    </div>
  );
}

const notes: Partial<Record<Column, { what: Noting; label: "frame.idea" | "own.newIssue" }>> = {
  ideas: { what: "idea", label: "frame.idea" },
  issues: { what: "issue", label: "own.newIssue" },
};

// NoteOne writes one more down in the column it is of.
function NoteOne({ column }: { column: Column }) {
  const one = notes[column];
  if (!one) return null;
  return (
    <button aria-label={t(one.label)} className={cn(iconButton, focus)} onClick={() => note(one.what)} title={t(one.label)} type="button">
      <Plus />
    </button>
  );
}

// Review goes through what waits, one at a time.
function Review({ board }: { board: Board }) {
  const first = firstWait(board);
  if (!first) return null;
  return (
    <a
      className={cn(
        "flex h-6 shrink-0 items-center rounded-app-badge px-2 font-medium text-app-fg2 text-app-sm hover:bg-app-hov hover:text-app-fg phone:h-app-touch phone:border phone:border-app-line phone:px-3 phone:text-sm",
        focus,
      )}
      data-slot="review"
      {...link(first)}
    >
      {t("detail.review")}
    </a>
  );
}

function Nothing({ children }: { children: ReactNode }) {
  return <p className="shrink-0 rounded-app-card border border-app-line2 border-dashed px-3.5 py-5 text-center text-app-mut">{children}</p>;
}

// Sources says that the issues are not all here, as when GitHub does not let kamar read them.
function Sources({ board }: { board: Board }) {
  return (["github", "linear"] as const).map((key) => {
    const source = key === "github" ? "GitHub" : "Linear";
    const { state, problem } = board[key];
    if (state !== "error" && state !== "reading") return null;
    return (
      <p className="flex shrink-0 items-start gap-1.5 px-1 wrap-anywhere text-app-mut text-app-sm" key={key} role="status">
        {state === "error" && <TriangleAlert className="mt-0.5 size-3.5 shrink-0 text-app-amber" />}
        {state === "error" ? t("board.sourceFailed", { source, why: problem || "" }) : t("board.reading", { source })}
      </p>
    );
  });
}

// Yesterday leads to what ended before, in the page of tasks until the history has its own.
function Yesterday({ n }: { n: number }) {
  if (!n) return null;
  return (
    <a
      className={cn(
        "flex h-8.5 shrink-0 items-center justify-center gap-1.5 rounded-lg font-medium text-app-mut hover:bg-app-hov hover:text-app-fg phone:h-app-touch [&>svg]:size-3.5",
        focus,
      )}
      data-slot="yesterday"
      {...link("/tasks#done")}
    >
      {tn("board.yesterday", n)}
      <ArrowRight />
    </a>
  );
}

// PhoneColumns are the columns one per screen: a swipe or a tab goes to another. It opens on what ended, under what waits.
function PhoneColumns({ board, setting }: Whole) {
  const [column, setColumn] = useState<Column>("ended");
  const scroller = useRef<HTMLDivElement>(null);
  const tabs = useRef<HTMLDivElement>(null);
  const settled = useRef<number>(undefined);
  const n = counts(board);
  const go = (to: Column, behavior?: ScrollBehavior) => {
    const el = scroller.current;
    if (!el) return;
    const left = columns.indexOf(to) * el.clientWidth;
    if (behavior && !matchMedia("(prefers-reduced-motion: reduce)").matches) el.scrollTo?.({ left, behavior });
    else el.scrollLeft = left;
  };
  useLayoutEffect(() => go("ended"), []);
  useEffect(() => () => window.clearTimeout(settled.current), []);
  useEffect(() => {
    const el = tabs.current?.querySelector<HTMLElement>('[aria-selected="true"]');
    if (el && tabs.current) tabs.current.scrollLeft = el.offsetLeft - tabs.current.offsetLeft - 60;
  }, [column]);
  const onScroll = () => {
    window.clearTimeout(settled.current);
    settled.current = window.setTimeout(() => {
      const el = scroller.current;
      if (el?.clientWidth) setColumn(columns[Math.round(el.scrollLeft / el.clientWidth)] || "ended");
    }, 60);
  };
  const waiting = cardsOf(board, "waiting").filter((p) => !isUnder(p));
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-board="phone">
      <div className="-mt-1.25 flex shrink-0 gap-1.5 overflow-x-auto px-4 pb-1.25 [scrollbar-width:none]" ref={tabs} role="tablist">
        {columns.map((c) => (
          <button
            aria-selected={column === c}
            className={cn(
              "group grid h-app-touch shrink-0 cursor-pointer items-center rounded-app-card font-medium text-[13.5px] text-app-fg2 aria-selected:text-app-primary-fg",
              focus,
            )}
            data-tab={c}
            key={c}
            onClick={() => {
              setColumn(c);
              go(c, "smooth");
            }}
            role="tab"
            type="button"
          >
            <span className="flex h-8.5 items-center gap-1.5 rounded-app-card bg-app-soft px-3 group-aria-selected:bg-app-primary">
              {t(`board.${c}`)}
              {n[c] > 0 && <span className="tabular-nums opacity-60">{n[c]}</span>}
            </span>
          </button>
        ))}
      </div>
      <div className="flex min-h-0 flex-1 snap-x snap-mandatory overflow-x-auto overflow-y-hidden [scrollbar-width:none]" onScroll={onScroll} ref={scroller}>
        {columns.map((c) => (
          <section aria-label={t(`board.${c}`)} className="@container flex min-h-0 w-full shrink-0 snap-start snap-always flex-col" data-board-column={c} key={c}>
            <ColumnBody board={board} column={c} setting={setting}>
              {c === "ended" && waiting.length > 0 && (
                <>
                  <div className="flex shrink-0 items-center justify-between gap-2 px-0.5">
                    <h2 className="font-semibold text-[15px]">{tn("board.waitsHead", waiting.length)}</h2>
                    <Review board={board} />
                  </div>
                  {waiting.map((p) => (
                    <Card key={keyOf(p)} placed={p} setting={{ ...setting, first: false }} />
                  ))}
                  <h2 className="shrink-0 px-0.5 pt-2.5 font-semibold text-[15px]">{t("board.today")}</h2>
                </>
              )}
            </ColumnBody>
          </section>
        ))}
      </div>
    </div>
  );
}

// Listed is the board as a list, what ended first.
function Listed({ board, setting }: Whole) {
  const all = columns.toReversed().map((column) => ({ column, cards: cardsOf(board, column) }));
  const { ref, shown, onScroll } = useGrowing(all.reduce((n, g) => n + g.cards.length, 0));
  let left = shown;
  return (
    <div className="@container min-h-0 flex-1 overflow-y-auto pb-15 text-app [scrollbar-width:thin]" data-board="list" onScroll={onScroll} ref={ref}>
      <div className="px-4.5 empty:hidden [&>*]:py-2">
        <Sources board={board} />
      </div>
      {all.every((g) => !g.cards.length) && (
        <div className="p-4.5">
          <Nothing>{t("board.noneAtAll")}</Nothing>
        </div>
      )}
      {all.map(({ column, cards }) => {
        const drawn = cards.slice(0, Math.max(0, left));
        left -= cards.length;
        const yesterday = column === "ended" && drawn.length === cards.length ? board.ended_yesterday : 0;
        if (!drawn.length && !yesterday) return null;
        return (
          <section aria-label={t(`board.${column}`)} data-board-column={column} key={column}>
            <h2 className="sticky top-0 z-10 flex h-8.5 items-center gap-2 border-app-line border-b bg-app-soft px-4.5 font-semibold">
              <span aria-hidden="true">
                <StateIcon standing={headed[column]} />
              </span>
              {t(`board.${column}`)}
              <span className="flex-1 font-normal text-app-mut text-app-sm tabular-nums">{cards.length - (column === "waiting" ? cards.filter(isUnder).length : 0)}</span>
              {column === "waiting" && <Review board={board} />}
              <NoteOne column={column} />
            </h2>
            {drawn.map((p) => (
              <BoardRow key={keyOf(p)} placed={p} setting={{ ...setting, first: setting.next.includes(p.card) }} />
            ))}
            <Yesterday n={yesterday} />
          </section>
        );
      })}
    </div>
  );
}
