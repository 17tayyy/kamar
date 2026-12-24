import type { Change } from "./live";
import type { FrameData } from "./frame";
import type { Part, PullQuestions, TaskLine, TaskState } from "./work";

// The board of the new app, as GET /board answers it whole. internal/api/board.go says what each field is.
export interface Board {
  issues: BoardIssue[];
  working: BoardWork[];
  waiting: BoardWait[];
  ended: BoardEnded[];
  ended_yesterday: number;
  yesterday_by?: Record<string, number>;
  github: { state: string; problem?: string };
  linear: { state: string; problem?: string };
}

export interface BoardCard {
  task?: string;
  title: string;
  repo?: string;
  project?: string;
  issue?: string;
  // machine is "server" for kamar's server and "any" for the first that can.
  machine?: string;
}

export interface BoardIssue extends BoardCard {
  // kind is the source of its issue, none for a task of no issue: a reference may read the same in kamar and in Linear.
  kind?: "kamar" | "github" | "linear";
  url?: string;
  labels?: string[];
  priority?: number;
  priority_label?: string;
  starts: "alone" | "person" | "after";
  after?: { task: string; title?: string }[];
  waits?: string;
  until?: string;
}

export interface BoardWork extends BoardCard {
  state: "running" | "stopping" | "queued";
  phase?: TaskLine["phase"];
  round?: number;
  since?: string;
  additions: number;
  deletions: number;
  doing?: Part;
  waits?: string;
  until?: string;
}

export interface BoardOption {
  option: number;
  label: string;
  effect?: string;
  does?: string;
}

export interface BoardWait extends BoardCard {
  key: string;
  kind: "question" | "secret" | "scheduled" | "proposal" | "decisions" | "setup" | "pull";
  since?: string;
  question?: string;
  context?: string;
  options?: BoardOption[];
  recommended?: number;
  no_agent?: boolean;
  secret?: string;
  pull?: BoardPull;
  decisions?: PullQuestions;
  proposal?: string;
  setup?: string;
}

export interface BoardPull {
  pull: string;
  number: number;
  url: string;
  author: string;
  state: string;
  additions: number;
  deletions: number;
  head_sha?: string;
  rounds?: number;
  risk?: "high" | "medium" | "low";
  // counts says the number beside the page of the pull requests has it, unless it goes in on its own; auto, pending and red
  // are those of its line there.
  counts?: boolean;
  auto?: "user" | "kamar";
  pending?: boolean;
  red?: boolean;
  image?: { round: number; name: string; url: string };
}

export interface BoardEnded extends BoardCard {
  kind: "failed" | "report" | "production" | "merged" | "closed" | "done";
  state?: TaskState;
  ended?: string;
  why?: string;
  why_code?: string;
  can_go_on?: boolean;
  rounds?: number;
  worked?: number;
  pull?: string;
  url?: string;
}

// A card with the column it is in, which says what its other fields are.
export type Placed =
  { column: "issues"; card: BoardIssue } | { column: "working"; card: BoardWork } | { column: "waiting"; card: BoardWait } | { column: "ended"; card: BoardEnded };

export type Column = Placed["column"];

// goesIn says whether what waits is a pull request that goes in on its own, which waits for nobody: it is under the others.
export const goesIn = (w: BoardWait) => !!w.pull?.auto;
export const waitsFor = (board: Board) => board.waiting.filter((w) => !goesIn(w));
// cardsOf are the cards of a column in the order they are seen.
export const cardsOf = (board: Board, column: Column) =>
  (column === "waiting" ? [...waitsFor(board), ...board.waiting.filter(goesIn)] : board[column]).map((card) => ({ column, card }) as Placed);

// ofTask says whether a card is where its task stands: a pull request that waits only names the task that opened it.
const ofTask = (p: Placed) => p.column !== "waiting" || p.card.kind === "question" || p.card.kind === "secret" || p.card.kind === "scheduled";

function stateOf(p: Placed): TaskState {
  switch (p.column) {
    case "issues":
      return "backlog";
    case "working":
      return p.card.state;
    case "waiting":
      return p.card.kind === "scheduled" ? "backlog" : "waiting";
    case "ended":
      return p.card.state || "done";
  }
}

// lineOf is the task of a card as the lists of tasks have it, for what already works on those: the dialogs that stop and
// move a task, and the changes shown before kamar takes them.
export function lineOf(p: Placed): TaskLine | undefined {
  const { task, title, repo = "", issue, machine } = p.card;
  if (!task || !ofTask(p)) return undefined;
  return { id: task, state: stateOf(p), repo, issue, task: title, created: "", machine: machine === "server" ? undefined : machine };
}

const queued = ({ task, title, repo, project, issue, machine }: BoardCard): BoardWork => ({
  task,
  title,
  repo,
  project,
  issue,
  machine,
  state: "queued",
  additions: 0,
  deletions: 0,
});

// withTasks is the board once a change is made to these tasks: one that goes to the queue goes to its end, and one that
// is cancelled or taken out leaves.
export function withTasks(board: Board, ids: string[], to: (t: TaskLine) => TaskLine | undefined): Board {
  const starting: BoardWork[] = [];
  let same = true;
  function changed<P extends Placed>(column: P["column"], cards: P["card"][]): P["card"][] {
    return cards.flatMap((card) => {
      const was = card.task && ids.includes(card.task) ? lineOf({ column, card } as Placed) : undefined;
      if (!was) return [card];
      const now = to(was);
      const machine = now?.machine || "server";
      if (now?.state === was.state && machine === (was.machine || "server")) return [card];
      same = false;
      if (!now || now.state === "cancelled") return [];
      if (now.state === was.state) return [{ ...card, machine }];
      if (column === "working") return [{ ...card, machine, state: now.state }];
      if (now.state === "queued") starting.push(queued({ ...card, machine }));
      return now.state === "queued" ? [] : [card];
    });
  }
  const next = {
    ...board,
    issues: changed<Extract<Placed, { column: "issues" }>>("issues", board.issues),
    working: changed<Extract<Placed, { column: "working" }>>("working", board.working),
    waiting: changed<Extract<Placed, { column: "waiting" }>>("waiting", board.waiting),
    ended: changed<Extract<Placed, { column: "ended" }>>("ended", board.ended),
  };
  return same ? board : { ...next, working: [...next.working, ...starting] };
}

export function withOrder(board: Board, order: (issues: BoardIssue[]) => BoardIssue[]): Board {
  const issues = order(board.issues);
  return issues === board.issues ? board : { ...board, issues };
}

// taken is an issue with no task yet that starts: kamar makes its task.
export function taken({ issue: ref, kind }: Pick<BoardIssue, "issue" | "kind">): Change {
  return (path, data) => {
    if (path.split("?")[0] !== "/board") return data;
    const board = data as Board;
    const issue = board.issues.find((i) => i.issue === ref && i.kind === kind && !i.task);
    if (!issue) return data;
    return { ...board, issues: board.issues.filter((i) => i !== issue), working: [...board.working, queued(issue)] };
  };
}

// oneLess has the frame count one thing less that waits for the user.
export const oneLess: Change = (path, data) => {
  if (path !== "/frame") return data;
  const frame = data as FrameData;
  return { ...frame, waiting: Math.max(0, frame.waiting - 1) };
};

export const both =
  (...changes: Change[]): Change =>
  (path, data) =>
    changes.reduce((now, change) => change(path, now), data);

// ofProject is the board with only what is of a project, or all of it without one.
export function ofProject(board: Board, project: string): Board {
  if (!project) return board;
  const of = <T extends BoardCard>(cards: T[]) => cards.filter((c) => c.project === project);
  return {
    ...board,
    issues: of(board.issues),
    working: of(board.working),
    waiting: of(board.waiting),
    ended: of(board.ended),
    ended_yesterday: board.yesterday_by?.[project] ?? 0,
  };
}
