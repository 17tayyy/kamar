import type { Change } from "./live";
import type { FrameData } from "./frame";
import type { Part, PullQuestions, TaskLine, TaskState, WaitsTurn } from "./work";

// The board of the new app, as GET /board answers it whole. internal/api/board.go says what each field is.
export interface Board {
  ideas: BoardIdea[];
  issues: BoardIssue[];
  working: BoardWork[];
  waiting: BoardWait[];
  ended: BoardEnded[];
  // resolved is what the user settled today, the latest first. A kamar of before does not say it.
  resolved?: BoardResolved[];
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
  // issue_kind is the source of its issue: a reference may read the same in kamar and in Linear.
  issue_kind?: "kamar" | "github" | "linear";
  // machine is "server" for kamar's server and "any" for the first that can.
  machine?: string;
  // gist is what it is about, or what it did once ended, already cut to what a card has room for.
  gist?: string;
}

export interface BoardIdea extends BoardCard {
  id: string;
  text: string;
  // files is how many captures it has.
  files?: number;
  from: "app" | "session";
  session?: string;
  at: string;
}

// After is what an issue goes behind: a task, or an issue of kamar's own.
export interface After {
  task?: string;
  issue?: string;
  title?: string;
}

// afterKey is what kamar knows one of those by.
export const afterKey = (a: After) => a.issue ?? a.task ?? "";

export interface BoardIssue extends BoardCard {
  // kind is the source of its issue, none for a task of no issue.
  kind?: "kamar" | "github" | "linear";
  // defined says one of kamar's own has a definition, and files how many captures it has.
  defined?: boolean;
  files?: number;
  url?: string;
  labels?: string[];
  priority?: number;
  priority_label?: string;
  starts: "alone" | "person" | "after";
  after?: After[];
  waits?: string;
  until?: string;
  at?: string;
  // points is how many things have to be so for it to be done; parts how many open issues are a part of it, and part_of the
  // one it is a part of; behind how many go after it.
  points?: number;
  parts?: number;
  part_of?: After;
  behind?: number;
  // by is who opened it, unless it was the user, and opened when.
  by?: string;
  opened?: string;
}

// BoardResolved is something that waited for the user and was settled today.
export interface BoardResolved {
  title: string;
  project?: string;
  task?: string;
  pull?: string;
  proposal?: string;
  how: "merged" | "answered" | "changes" | "again" | "approved" | "dropped" | "left";
  // missing is how many issues of a proposal were left uncreated.
  missing?: number;
  at: string;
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
  // round, additions and deletions are how far a task that asks got.
  round?: number;
  additions?: number;
  deletions?: number;
  no_agent?: boolean;
  secret?: string;
  pull?: BoardPull;
  decisions?: PullQuestions;
  proposal?: string;
  // more is how many things a proposal has beside the one its title says.
  more?: number;
  // missing says the proposal was accepted and waits again: how many of its issues were not created, and how many may be there.
  missing?: { failed?: number; unsure?: number };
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
  // counts says it is one that waits for the user, unless it goes in on its own; auto, pending and red are those of its line
  // in the history.
  counts?: boolean;
  auto?: "user" | "kamar";
  pending?: boolean;
  red?: boolean;
  // waits_turn says it waits for its turn to catch up with its base, with nothing for the user to do.
  waits_turn?: WaitsTurn;
  image?: { round: number; name: string; url: string };
}

export interface BoardEnded extends BoardCard {
  kind: "failed" | "report" | "production" | "merged" | "closed" | "done";
  state?: TaskState;
  ended?: string;
  why?: string;
  why_code?: string;
  // after_merge says that its pull request went in, and what did not work out came after.
  after_merge?: boolean;
  can_go_on?: boolean;
  // lacks is what kamar could not publish of it: its pull request or its branch. publishing says its computer does it.
  lacks?: "pull" | "branch";
  publishing?: boolean;
  rounds?: number;
  worked?: number;
  additions?: number;
  deletions?: number;
  files?: number;
  pull?: string;
  url?: string;
}

// A card with the column it is in, which says what its other fields are.
export type Placed =
  | { column: "ideas"; card: BoardIdea }
  | { column: "issues"; card: BoardIssue }
  | { column: "working"; card: BoardWork }
  | { column: "waiting"; card: BoardWait }
  | { column: "ended"; card: BoardEnded };

export type Column = Placed["column"];

// forNobody says whether a pull request goes in on its own, or waits for its turn to catch up with its base.
const forNobody = (p?: BoardPull) => !!p?.auto || !!p?.waits_turn;
// goesIn says whether what waits is a pull request that waits for nobody: it is under the others. One whose work asks for
// something else waits for that.
export const goesIn = (w: BoardWait) => forNobody(w.pull) && w.kind === "pull" && !w.decisions;
export const waitsFor = (board: Board) => board.waiting.filter((w) => !goesIn(w));
// cardsOf are the cards of a column of the board's answer, as it came.
export const cardsOf = (board: Board, column: Column) => board[column].map((card) => ({ column, card }) as Placed);

// asks says whether what waits is a work halfway, which goes on once the user answers it or gives it its key.
export const asks = (w: BoardWait) => !!w.task && (w.kind === "question" || w.kind === "secret");

const dayOf = (when?: string) => (when ? new Date(when).toDateString() : "");

// isReview says whether what waits is an open pull request for the user to review.
export const isReview = (w: BoardWait) => w.kind === "pull" && !!w.pull && !goesIn(w);

// waitedSince is when a card started to wait for the user, or did not work out.
export const waitedSince = (p: Placed) => Date.parse((p.column === "waiting" ? p.card.since : p.column === "ended" ? p.card.ended : undefined) ?? "") || 0;
const latestFirst = (x: Placed, y: Placed) => waitedSince(y) - waitedSince(x);

// groups are those the board shows, in the order of its list, and shownIn what is in each, in the order it is seen: a work
// is in one alone. Under way are what runs, what asks the user, what is in the queue and the pull requests that go in on
// their own or wait for their turn to catch up with their base. To review are the rest of the pull requests the inbox has.
// What else waits for the user is in the inbox alone, and so is what did not work out on another day with no pull request
// to review, until one is being opened.
export const groups = ["working", "review", "issues", "ideas", "ended"] as const;
export type Group = (typeof groups)[number];

export function shownIn(board: Board, group: Group): Placed[] {
  if (group === "ended") {
    const today = dayOf(new Date().toISOString());
    const going = new Set(board.waiting.filter(goesIn).map((w) => w.task));
    return cardsOf(board, "ended").filter(
      (p) => p.column === "ended" && (p.card.kind !== "failed" || p.card.publishing || (dayOf(p.card.ended) === today && !going.has(p.card.task))),
    );
  }
  if (group === "review") {
    // One whose work did not make it says so and why, as it did the day it ended, and that day it is with what ended.
    const failed = new Map(cardsOf(board, "ended").flatMap((p) => (p.column === "ended" && p.card.kind === "failed" && p.card.task ? [[p.card.task, p] as const] : [])));
    const ended = new Set(shownIn(board, "ended").map((p) => p.card.task));
    return cardsOf(board, "waiting")
      .filter((p) => p.column === "waiting" && isReview(p.card) && !(p.card.task && ended.has(p.card.task)))
      .map((p) => (p.card.task && failed.get(p.card.task)) || p)
      .sort(latestFirst);
  }
  if (group !== "working") return cardsOf(board, group);
  const [work, wait] = [cardsOf(board, "working"), cardsOf(board, "waiting")];
  const queued = (p: Placed) => p.column === "working" && p.card.state === "queued";
  return [
    ...work.filter((p) => !queued(p)),
    ...wait.filter((p) => p.column === "waiting" && asks(p.card)),
    ...work.filter(queued),
    ...wait.filter((p) => p.column === "waiting" && goesIn(p.card)),
  ];
}

// inboxOf is what the user has to settle, the latest first: what waits for them and what did not work out, once for each
// work. What kamar is publishing by itself waits for nobody.
export function inboxOf(board: Board): Placed[] {
  const waits: Placed[] = waitsFor(board).map((card) => ({ column: "waiting", card }));
  const works = new Set(waits.map((p) => p.card.task).filter(Boolean));
  const failed: Placed[] = board.ended.filter((c) => c.kind === "failed" && !c.publishing && !works.has(c.task)).map((card) => ({ column: "ended", card }));
  return [...waits, ...failed].sort(latestFirst);
}

// ofTask says whether a card is where its task stands: a pull request that waits only names the task that opened it.
const ofTask = (p: Placed) => p.column !== "waiting" || p.card.kind === "question" || p.card.kind === "secret" || p.card.kind === "scheduled";

function stateOf(p: Placed): TaskState {
  switch (p.column) {
    case "ideas":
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

const queued = ({ task, title, repo, project, issue, issue_kind, machine, gist }: BoardCard): BoardWork => ({
  task,
  title,
  repo,
  project,
  issue,
  issue_kind,
  machine,
  gist,
  state: "queued",
  additions: 0,
  deletions: 0,
});

// deciding is what still waits of a work that goes on: the decisions of its pull request, which its agent hears as it works.
// The pull request is to review once that ends.
const deciding = ({ decisions, ...card }: BoardWait): BoardWait[] =>
  decisions ? [{ ...card, decisions, kind: "decisions", key: "decisions:" + decisions.pull, question: undefined, options: undefined, pull: undefined }] : [];

// withTasks is the board once a change is made to these tasks: one that goes to the queue goes to its end, with its pull
// request, and one that is cancelled or taken out leaves.
export function withTasks(board: Board, ids: string[], to: (t: TaskLine) => TaskLine | undefined): Board {
  const starting: BoardWork[] = [];
  const starts = (card: BoardCard) => {
    if (![...board.working, ...starting].some((w) => w.task === card.task)) starting.push(queued(card));
  };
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
      if (now.state !== "queued") return [card];
      starts({ ...card, machine });
      return column === "waiting" ? (deciding(card as BoardWait) as P["card"][]) : [];
    });
  }
  // The card of a pull request is not where its task stands: all it does with it is leave once that goes on.
  const ofPull = (card: BoardWait) => {
    if (card.kind !== "pull" || !card.task || !ids.includes(card.task)) return [card];
    if (to({ id: card.task, state: "done", repo: card.repo ?? "", task: card.title, created: "" })?.state !== "queued") return [card];
    same = false;
    starts(card);
    return deciding(card);
  };
  const next = {
    ...board,
    issues: changed<Extract<Placed, { column: "issues" }>>("issues", board.issues),
    working: changed<Extract<Placed, { column: "working" }>>("working", board.working),
    ended: changed<Extract<Placed, { column: "ended" }>>("ended", board.ended),
    waiting: changed<Extract<Placed, { column: "waiting" }>>("waiting", board.waiting).flatMap(ofPull),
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
    return { ...board, issues: board.issues.filter((i) => i !== issue), working: [...board.working, queued({ ...issue, issue_kind: kind })] };
  };
}

const onBoard =
  (to: (board: Board) => Board): Change =>
  (path, data) =>
    path.split("?")[0] === "/board" ? to(data as Board) : data;

// noted is an idea as the user keeps it, first of all.
export const noted = (idea: BoardIdea): Change => onBoard((b) => ({ ...b, ideas: [idea, ...b.ideas] }));

// made is an issue of kamar's own as the user makes it, out of an idea when it comes from one. It has no reference until
// kamar gives it one.
export const made = (issue: BoardIssue, idea?: string): Change => onBoard((b) => ({ ...b, ideas: b.ideas.filter((i) => i.id !== idea), issues: [issue, ...b.issues] }));

export const withoutIdea = (id: string): Change => onBoard((b) => ({ ...b, ideas: b.ideas.filter((i) => i.id !== id) }));

export const ideaFirst = (id: string): Change => onBoard((b) => ({ ...b, ideas: [...b.ideas.filter((i) => i.id === id), ...b.ideas.filter((i) => i.id !== id)] }));

export const onIdea = (id: string, to: (idea: BoardIdea) => BoardIdea): Change => onBoard((b) => ({ ...b, ideas: b.ideas.map((i) => (i.id === id ? to(i) : i)) }));

const isOwn = (ref: string) => (i: BoardIssue) => i.kind === "kamar" && i.issue === ref && !i.task;

// onOwn changes an open issue of kamar's own, or takes it off the board when to gives nothing.
export const onOwn = (ref: string, to: (issue: BoardIssue) => BoardIssue | undefined): Change =>
  onBoard((b) => ({ ...b, issues: b.issues.flatMap((i) => (isOwn(ref)(i) ? (to(i) ?? []) : [i])) }));

export const ownFirst = (ref: string): Change => onBoard((b) => ({ ...b, issues: [...b.issues.filter(isOwn(ref)), ...b.issues.filter((i) => !isOwn(ref)(i))] }));

// startsOnce is how a card starts once that or what it goes behind changes. One that a person starts waits for them all
// the same, whatever it goes behind.
export function startsOnce(c: BoardIssue, { after = c.after, start_mode }: { after?: After[]; start_mode?: "manual" | "auto" }): BoardIssue["starts"] {
  if (start_mode ? start_mode === "manual" : c.starts === "person") return "person";
  return after?.length ? "after" : "alone";
}

// onWaiting changes the card of a task that waits to start, in Issues or for the user's OK; inIssues, only that of Issues.
export const onWaiting = (task: string, to: <C extends BoardCard>(card: C) => C, inIssues: (issue: BoardIssue) => BoardIssue = (i) => i): Change =>
  onBoard((b) => ({
    ...b,
    issues: b.issues.map((i) => (i.task === task ? inIssues(to(i)) : i)),
    waiting: b.waiting.map((w) => (w.task === task && w.kind === "scheduled" ? to(w) : w)),
  }));

// leftBehind has those behind a task that is not to get in wait for the user, as kamar leaves them.
export const leftBehind = (task: string): Change =>
  onBoard((b) => ({ ...b, issues: b.issues.map((i) => (i.starts === "after" && i.after?.some((a) => a.task === task) ? { ...i, starts: "person" } : i)) }));

// anew has another task that asks the same as one that did not work out go to the queue. It has no id until kamar gives it.
export const anew = (task: string): Change =>
  onBoard((b) => {
    const card = b.ended.find((e) => e.task === task);
    return card ? { ...b, working: [...b.working, queued({ ...card, task: undefined })] } : b;
  });

// oneLess has the frame count one thing less that waits for the user.
export const oneLess: Change = (path, data) => {
  if (path !== "/frame") return data;
  const frame = data as FrameData;
  return { ...frame, waiting: Math.max(0, frame.waiting - 1) };
};

// answeredOne is oneLess for a question, unless its pull request still has something to decide. With an answer that ends its
// task its pull request waits from then on, if it is for the user.
export const answeredOne = (wait: Pick<BoardWait, "decisions" | "pull">, ends = false): Change =>
  wait.decisions || (ends && wait.pull && !forNobody(wait.pull)) ? (_, data) => data : oneLess;

// onEnded changes the card of a task that ended, or takes it off when to gives nothing.
export const onEnded =
  (task: string, to: (card: BoardEnded) => BoardEnded | undefined): Change =>
  (path, data) =>
    path.split("?")[0] === "/board" ? { ...(data as Board), ended: (data as Board).ended.flatMap((c) => (c.task === task ? (to(c) ?? []) : c)) } : data;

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
    resolved: board.resolved?.filter((r) => r.project === project),
    ideas: of(board.ideas),
    issues: of(board.issues),
    working: of(board.working),
    waiting: of(board.waiting),
    ended: of(board.ended),
    ended_yesterday: board.yesterday_by?.[project] ?? 0,
  };
}
