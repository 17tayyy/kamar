import { ArrowRight, ChevronDown, ListChecks, Plus, SquareKanban, TriangleAlert } from "lucide-react";
import { useCallback, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { groups, ofProject, shownIn, type Board, type Group, type Placed } from "~/data/board";
import type { FrameData } from "~/data/frame";
import { t, tn } from "~/i18n";
import { boardShutKey, boardViewKey, projectKey, store, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { usePhone } from "~/work/phone";
import { Card, keyOf, type Drag, type Setting } from "./BoardCard";
import { BoardRow } from "./BoardRow";
import { startIssue } from "./boardActions";
import { focus, glide, iconButton, touchButton } from "./look";
import { note, type Noting } from "./noting";
import { ideaToIssue } from "./ownActions";
import { Pill } from "./Pill";
import { StateIcon, type Standing } from "./StateIcon";

// Side by side they go as the work does, from an idea to its end.
const columns: Group[] = ["ideas", "issues", "working", "review", "ended"];
const headed: Record<Group, Standing> = {
  ideas: { state: "idea", place: "ideas" },
  issues: { state: "issue", place: "issues" },
  working: { state: "running", place: "running", phase: "gates" },
  review: { state: "review", place: "waiting" },
  ended: { state: "production", place: "done" },
};

const nameOf = (group: Group) => t(group === "ended" ? "board.today" : `board.${group}`);

// What a long list draws at first, and what each step adds before its end is in sight.
const step = 60;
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
interface BoardSetting extends Omit<Setting, "first" | "group"> {
  next: unknown[];
}

function useSetting(frame: FrameData, phone: boolean, { ideas, issues }: Board): BoardSetting {
  return useMemo(() => ({ frame, phone, next: [ideas[0], issues[0]] }), [frame, phone, ideas, issues]);
}

// The board is a list unless this device has it in columns.
const inColumns = "columns";

// morph has the board pass from one view to the other with each card in sight going to its place there, where the browser
// can. They have their names only while they go.
function morph(change: () => void) {
  if (!document.startViewTransition || matchMedia("(prefers-reduced-motion: reduce)").matches) return change();
  const cards = () => [...document.querySelectorAll<HTMLElement>("[data-board] [data-card]")];
  const name = () => {
    const taken = new Set<string>();
    for (const el of cards()) {
      const { top, bottom } = el.getBoundingClientRect();
      const its = "card-" + (el.dataset.card || "").replace(/[^\w-]/g, "_");
      if (bottom < 0 || top > innerHeight || taken.has(its)) continue;
      taken.add(its);
      el.style.viewTransitionName = its;
    }
  };
  name();
  const going = document.startViewTransition(() => {
    flushSync(change);
    name();
  });
  void going.finished.finally(() => cards().forEach((el) => el.style.removeProperty("view-transition-name")));
}

// BoardTop is what the header says of the board, and how to see it.
export function BoardTop({ data }: { data: Board }) {
  const phone = usePhone();
  const project = useStored(projectKey);
  const cols = useStored(boardViewKey) === inColumns;
  const { working } = ofProject(data, project);
  const queued = working.filter((w) => w.state === "queued").length;
  const running = working.length - queued;
  const views = [
    { on: !cols, to: "", label: t("board.list"), icon: ListChecks },
    { on: cols, to: inColumns, label: t("board.columns"), icon: SquareKanban },
  ];
  if (phone) {
    const other = views.find((v) => !v.on)!;
    return (
      <button
        aria-label={other.label}
        className={cn(touchButton, focus)}
        data-board-view={other.to || "list"}
        onClick={() => morph(() => store(boardViewKey, other.to))}
        type="button"
      >
        <other.icon />
      </button>
    );
  }
  const says = [running && t("frame.running", { n: running }), queued && t("board.inQueue", { n: queued })].filter(Boolean).join(" · ");
  return (
    <>
      <span className="ms-0.5 min-w-0 truncate text-app-md text-app-mut" data-slot="board-summary">
        {says || t("board.none.working")}
      </span>
      <span className="flex-1" />
      <span aria-label={t("board.view")} className="relative isolate flex shrink-0 rounded-app-row bg-app-soft p-0.5" role="group">
        <Pill at={cols ? inColumns : ""} className="-z-1 rounded-app-badge bg-app-card shadow-app ring-1 ring-app-line" of="[aria-pressed=true]" />
        {views.map((v) => (
          <button
            aria-pressed={v.on}
            className={cn(
              "flex h-7 cursor-pointer items-center gap-1.5 rounded-app-badge px-2.5 text-app-md text-app-mut hover:text-app-fg aria-pressed:font-medium aria-pressed:text-app-fg [&>svg]:size-3.5",
              focus,
            )}
            data-board-view={v.to || "list"}
            key={v.label}
            onClick={() => v.on || morph(() => store(boardViewKey, v.to))}
            type="button"
          >
            <v.icon />
            {v.label}
          </button>
        ))}
      </span>
    </>
  );
}

// BoardPage is the board: a line for each work, in its group, or the groups side by side.
export function BoardPage({ data, frame }: { data: Board; frame: FrameData }) {
  const project = useStored(projectKey);
  const cols = useStored(boardViewKey) === inColumns;
  const phone = usePhone();
  const board = useMemo(() => ofProject(data, project), [data, project]);
  const setting = useSetting(frame, phone, data);
  return cols ? <Columns board={board} setting={setting} /> : <Listed board={board} setting={setting} />;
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
  const all = columns.map((group) => ({ group, cards: shownIn(board, group) }));
  return (
    <div
      className="flex min-h-0 flex-1 gap-3 overflow-x-auto overflow-y-hidden p-3 phone:snap-x phone:snap-mandatory phone:scroll-px-4 phone:px-4 phone:[scrollbar-width:none]"
      data-board="columns"
    >
      {all.map(({ group, cards }) => {
        // One that goes after another is taken here too, to say why it does not start.
        const drop =
          dragged?.column === "ideas" && group === "issues"
            ? () => ideaToIssue(dragged.card, setting.frame.projects)
            : dragged?.column === "issues" && group === "working"
              ? () => startIssue(dragged.card, setting.frame.projects)
              : undefined;
        const takes = !!drop;
        return (
          <section
            aria-label={nameOf(group)}
            className={cn(
              "@container flex min-h-0 min-w-55 max-w-85 flex-1 flex-col overflow-hidden rounded-app-main bg-app-band transition-colors duration-150 phone:snap-start",
              // On a phone, where one takes the whole page, an empty one lets the next be seen.
              cards.length ? "phone:min-w-[84vw]" : "phone:min-w-[44vw] phone:flex-none",
              takes && over && "bg-app-gray-soft outline outline-app-line2 -outline-offset-1",
            )}
            data-board-column={group}
            key={group}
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
            <header className="flex h-10 shrink-0 items-center gap-2 ps-3.5 pe-1.5">
              <span aria-hidden="true">
                <StateIcon standing={headed[group]} />
              </span>
              <h2 className="whitespace-nowrap font-semibold text-app-md">{nameOf(group)}</h2>
              {cards.length > 0 && <span className="text-app-mut text-app-sm tabular-nums">{cards.length}</span>}
              <span className="flex-1" />
              <NoteOne group={group} />
            </header>
            <ColumnBody board={board} cards={cards} drag={drag} group={group} setting={setting} />
          </section>
        );
      })}
    </div>
  );
}

function ColumnBody({ board, cards, group, setting, drag }: Whole & { cards: Placed[]; group: Group; drag: Drag }) {
  const { ref, shown, onScroll } = useGrowing(cards.length);
  return (
    <div
      className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto overscroll-y-contain px-2 pt-px pb-3 text-app [scrollbar-width:none]"
      data-scrolls={group}
      onScroll={onScroll}
      ref={ref}
    >
      {group === "issues" && <Sources board={board} />}
      {!cards.length && <Nothing>{t(`board.none.${group}`)}</Nothing>}
      {cards.slice(0, shown).map((p) => (
        <Card drag={drag} key={keyOf(p)} placed={p} setting={{ ...setting, group, first: setting.next.includes(p.card) }} />
      ))}
      {group === "ended" && shown >= cards.length && <Yesterday n={board.ended_yesterday} />}
    </div>
  );
}

const notes: Partial<Record<Group, { what: Noting; label: "frame.idea" | "own.newIssue" }>> = {
  ideas: { what: "idea", label: "frame.idea" },
  issues: { what: "issue", label: "own.newIssue" },
};

// NoteOne writes one more down in the group it is of.
function NoteOne({ group }: { group: Group }) {
  const one = notes[group];
  if (!one) return null;
  return (
    <button aria-label={t(one.label)} className={cn(iconButton, "phone:size-app-touch", focus)} onClick={() => note(one.what)} title={t(one.label)} type="button">
      <Plus />
    </button>
  );
}

function Nothing({ children }: { children: ReactNode }) {
  return <p className="shrink-0 px-3 py-6 text-center text-app-md text-app-mut">{children}</p>;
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

// Yesterday leads to that day of the history.
function Yesterday({ n }: { n: number }) {
  if (!n) return null;
  return (
    <a
      className={cn(
        "flex h-8 shrink-0 items-center justify-center gap-1.5 rounded-app-row text-app-md text-app-mut hover:bg-app-hov hover:text-app-fg phone:h-app-touch [&>svg]:size-3.5",
        focus,
      )}
      data-slot="yesterday"
      {...link("/tasks?day=yesterday")}
    >
      {tn("board.yesterday", n)}
      <ArrowRight />
    </a>
  );
}

// Listed is the board as a list: a line for each work, under the group it is in, which folds.
function Listed({ board, setting }: Whole) {
  const shut = useStored(boardShutKey).split(",").filter(Boolean);
  const all = groups.map((group) => ({ group, cards: shownIn(board, group), open: !shut.includes(group) }));
  const { ref, shown, onScroll } = useGrowing(all.reduce((n, g) => n + (g.open ? g.cards.length : 0), 0));
  let left = shown;
  return (
    <div className="@container min-h-0 flex-1 overflow-y-auto px-2 pb-8 text-app" data-board="list" onScroll={onScroll} ref={ref}>
      <div className="px-3 empty:hidden [&>*]:pt-3">
        <Sources board={board} />
      </div>
      {all.map(({ group, cards, open }) => {
        // What is folded keeps the first ones drawn, for them to fold out of sight and back.
        const drawn = open ? cards.slice(0, Math.max(0, left)) : cards.slice(0, step);
        if (open) left -= cards.length;
        const yesterday = group === "ended" && open && drawn.length === cards.length ? board.ended_yesterday : 0;
        return (
          <section aria-label={nameOf(group)} data-board-column={group} key={group}>
            <div className="sticky top-0 z-10 bg-app-bg pt-2">
              <div className="flex h-9 items-center rounded-app-row bg-app-band pe-1.5 phone:h-app-touch phone:pe-0">
                <h2 className="flex h-full min-w-0 flex-1">
                  <button
                    aria-expanded={open}
                    className={cn(
                      "group flex h-full min-w-0 flex-1 cursor-pointer items-center gap-2.5 rounded-app-row ps-3 text-start font-medium text-app-md",
                      focus,
                      "focus-visible:-outline-offset-2",
                    )}
                    onClick={() => store(boardShutKey, (open ? [...shut, group] : shut.filter((g) => g !== group)).join(","))}
                    type="button"
                  >
                    <ChevronDown aria-hidden="true" className={cn("mx-px size-3.5 shrink-0 text-app-mut group-aria-[expanded=false]:-rotate-90", glide)} />
                    {nameOf(group)}
                    {cards.length > 0 && <span className="font-normal text-app-mut tabular-nums">{cards.length}</span>}
                  </button>
                </h2>
                <NoteOne group={group} />
              </div>
            </div>
            <div className={cn("grid", open ? "grid-rows-[1fr]" : "grid-rows-[0fr]", glide)} data-fold={open ? "open" : "shut"} inert={!open}>
              <div className="min-h-0 overflow-hidden pt-1 pb-1">
                {!cards.length && <p className="flex h-10 items-center ps-9.5 text-app-md text-app-mut">{t(`board.none.${group}`)}</p>}
                {drawn.map((p) => (
                  <BoardRow key={keyOf(p)} placed={p} setting={{ ...setting, group, first: setting.next.includes(p.card) }} />
                ))}
                <Yesterday n={yesterday} />
              </div>
            </div>
          </section>
        );
      })}
    </div>
  );
}
