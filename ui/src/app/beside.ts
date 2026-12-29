import { cardsOf, goesIn, ofProject, type Board, type Column, type Placed } from "~/data/board";
import type { AutoItem } from "~/data/auto";
import type { FrameData } from "~/data/frame";
import type { HistoryRow } from "~/data/history";
import { workAddress, workOf } from "~/data/whole";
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
const opened = (board: Board, column: Column) => cardsOf(board, column).filter(workOf);
const waits = (board: Board) => opened(board, "waiting").filter((p) => p.column !== "waiting" || !goesIn(p.card));

// cardOf is the card of a work: in the column it was opened from, or else in the one it is now.
function cardOf(board: Board | undefined, id: string, column?: string): Placed | undefined {
  if (!board) return undefined;
  for (const c of [...order].sort((x, y) => Number(y === column) - Number(x === column))) {
    const found = opened(board, c).find((p) => workOf(p) === id);
    if (found) return found;
  }
  return undefined;
}

// firstWait is where going through what waits on the board starts; none when nothing of it opens here.
export function firstWait(board: Board): string | undefined {
  const first = waits(board)[0];
  return first && workAddress(workOf(first)!, "waiting", true);
}

const placeOf = (placed: Placed, all: Board, frame: FrameData): Place => ({
  id: workOf(placed)!,
  title: titleOf(placed),
  project: placed.card.project,
  standing: standingOf(placed),
  where: t(`board.${placed.column}`),
  actions: () => actionsOf(placed, { frame, first: all.issues[0] === placed.card || all.ideas[0] === placed.card }),
  placed,
});

// onBoard is a work as the board has it, whatever page it is open beside.
export function onBoard(all: Board | undefined, id: string, frame: FrameData): Place | undefined {
  const card = cardOf(all, id);
  return card && placeOf(card, all!, frame);
}

// boardBeside is the board as the page a work opens beside: next to it are those of its column.
export function boardBeside(all: Board | undefined, { id, column, project, frame }: Around): Beside {
  const board = all && ofProject(all, project);
  const place = (p: Placed) => placeOf(p, all!, frame);
  const card = cardOf(board, id, column) ?? cardOf(all, id, column);
  const next = card?.column ?? column;
  const list = board && next && order.includes(next as Column) ? opened(board, next as Column).map(place) : [];
  const review = board ? waits(board).map(place) : [];
  return {
    page: "board",
    known: !!board,
    at: card && place(card),
    list: list.filter((p, i) => list.findIndex((o) => o.id === p.id) === i),
    review,
    address: (p, reviewing) => workAddress(p.id, p.placed!.column, reviewing),
    closed: "/",
    seen: '[data-board] [aria-current="true"]',
  };
}
