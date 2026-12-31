import { asks, cardsOf, groups, ofProject, shownIn, type Board, type Column, type Group, type Placed } from "~/data/board";
import type { AutoItem } from "~/data/auto";
import type { FrameData } from "~/data/frame";
import type { HistoryRow } from "~/data/history";
import { boardHome, workAddress, workOf } from "~/data/whole";
import { t } from "~/i18n";
import { standingOf, titleOf } from "./BoardBits";
import { actionsOf, type Action } from "./boardActions";
import type { AppPage } from "./pages";
import type { Standing } from "./StateIcon";

// Place is a work as the page it opens beside has it.
export interface Place {
  id: string;
  // alias is the other name of the same work: a task by its pull request.
  alias?: string;
  title: string;
  project?: string;
  standing?: Standing;
  // where is the column or the group it is in.
  where?: string;
  actions?: () => Action[];
  // placed is its card, on the board, and row its line in the history, with the day the address needs to find it.
  placed?: Placed;
  row?: HistoryRow;
  day?: string;
  // change is which of the changes of a note it is, where the same note is there once for each.
  change?: number;
  // auto is the scheduled task or the guard, on the page of what is automatic.
  auto?: AutoItem;
}

// Beside is what a page gives the work that opens beside it: its name, what is next to it and where it goes.
export interface Beside {
  page: AppPage["name"];
  // known says the page has its data, and at is the open work in it.
  known: boolean;
  at?: Place;
  // list is what J and K go through, and review what waits for the user, one after another.
  list: Place[];
  // total is how many there are when list has only those brought so far.
  total?: number;
  review: Place[];
  address: (p: Place, reviewing: boolean) => string;
  closed: string;
  // seen finds the row or the card of the open work, to bring it into sight.
  seen: string;
  // split says the page is a list with what is open at its side, which takes all the rest and is always there.
  split?: boolean;
}

// Around is what the shell knows of what is open.
export interface Around {
  id: string;
  // column is the one of the board it was opened from.
  column?: string;
  // reviewing says the user goes through what waits.
  reviewing: boolean;
  project: string;
  frame: FrameData;
  address: string;
}

export const isPlace = (p: Place, id: string) => p.id === id || p.alias === id;

const order: Column[] = ["waiting", "working", "issues", "ideas", "ended"];

// cardOf is the card of a work: in the column it was opened from, or else in the one it is now.
export function cardOf(board: Board | undefined, id: string, column?: string): Placed | undefined {
  if (!board) return undefined;
  for (const c of [...order].sort((x, y) => Number(y === column) - Number(x === column))) {
    const found = cardsOf(board, c).find((p) => workOf(p) === id);
    if (found) return found;
  }
  return undefined;
}

// boardPlace is a card as a place, with the group of the board it is in when it is opened there.
export const boardPlace = (placed: Placed, all: Board, frame: FrameData, group?: Group): Place => ({
  id: workOf(placed)!,
  title: titleOf(placed),
  project: placed.card.project,
  standing: standingOf(placed),
  where: t(`board.${group ?? placed.column}`),
  actions: () => actionsOf(placed, { frame, group, first: all.issues[0] === placed.card || all.ideas[0] === placed.card }),
  placed,
});

// onBoard is a work as the board has it, whatever page it is open beside.
export function onBoard(all: Board | undefined, id: string, frame: FrameData): Place | undefined {
  const card = cardOf(all, id);
  return card && boardPlace(card, all!, frame);
}

// shownAs is a work as the board shows it, with its group: the one it was opened from while it is still there.
function shownAs(board: Board | undefined, id: string, column?: string) {
  if (!board) return undefined;
  for (const group of [...groups].sort((x, y) => Number(y === column) - Number(x === column))) {
    const card = shownIn(board, group).find((p) => workOf(p) === id);
    if (card) return { card, group };
  }
  return undefined;
}

const isGroup = (column?: string): column is Group => groups.includes(column as Group);

// boardBeside is the board as the page a work opens beside: next to it are those of its group.
export function boardBeside(all: Board | undefined, { id, column, project, frame }: Around): Beside {
  const board = all && ofProject(all, project);
  const shown = shownAs(board, id, column) ?? shownAs(all, id, column);
  const card = shown?.card ?? cardOf(all, id, column);
  const its = shown?.group ?? (card?.column === "waiting" ? "working" : (card?.column ?? column));
  const group = isGroup(its) ? its : undefined;
  const place = (p: Placed) => boardPlace(p, all!, frame, group);
  // What asks is under way too, but it opens in the inbox.
  const here = (p: Placed) => !!workOf(p) && !(p.column === "waiting" && asks(p.card));
  const list = board && group ? shownIn(board, group).filter(here).map(place) : [];
  return {
    page: "board",
    known: !!board,
    at: card && place(card),
    list: list.filter((p, i) => list.findIndex((o) => o.id === p.id) === i),
    review: [],
    address: (p) => workAddress(p.id, group),
    closed: boardHome,
    seen: '[data-board] [aria-current="true"]',
  };
}
