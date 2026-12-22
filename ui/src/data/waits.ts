// What waits for the user in the inbox, by the key they mark it with: the sidebar counts it and the inbox shows it. The
// server counts the same in internal/api/waits.go, and testdata/waits.json there holds the two to the same keys.

interface TaskRead {
  id: string;
  repo?: string;
  state: string;
  ended?: string;
  question?: string;
  secret?: string;
}

interface ProposalRead {
  id: string;
  items: { kind: string }[];
}

interface ChatRead {
  id: string;
  state?: string;
  asks?: { request?: string };
}

interface DecisionsRead {
  pull: string;
  repo: string;
  questions: { id: string }[];
}

interface SetupRead {
  source: string;
  repo: string;
  state: string;
  blocked?: unknown;
  at: string;
}

interface PullRead {
  pull: string;
  state: string;
  additions?: number;
  deletions?: number;
  // waits_turn is there while kamar has yet to have its task bring it up to date with its base: it is not the user's.
  waits_turn?: unknown;
}

export interface InboxReads<T, P, C, D, S, L> {
  status: { repos: { repo: string }[]; waiting_for_user: T[]; ended_last_day: T[]; asking_ok?: T[]; proposals_waiting?: P[] };
  chats?: C[];
  decisions?: D[];
  suggestions?: S[];
  open?: L[];
}

export type Waiting<T, P, C, D, S, L> =
  | { key: string; kind: "ask" | "task" | "scheduled"; task: T }
  | { key: string; kind: "proposal"; proposal: P }
  | { key: string; kind: "chat"; chat: C & { asks: NonNullable<(C & ChatRead)["asks"]> } }
  | { key: string; kind: "decisions"; decisions: D }
  | { key: string; kind: "setup"; setup: S }
  | { key: string; kind: "pull"; pull: L };

// asksUser says whether a proposal waits for the user: one that only has notes for the brain is kamar's to decide.
export function asksUser(p: { items: { kind: string }[] }): boolean {
  return p.items.some((i) => i.kind !== "note");
}

// waitsOf is what waits for the user, of the repositories kamar has.
export function waitsOf<T extends TaskRead, P extends ProposalRead, C extends ChatRead, D extends DecisionsRead, S extends SetupRead, L extends PullRead>(
  from: InboxReads<T, P, C, D, S, L>,
): Waiting<T, P, C, D, S, L>[] {
  const { status } = from;
  const known = new Set(status.repos.map((r) => r.repo.toLowerCase()));
  const kept = (repo?: string) => !repo || known.has(repo.toLowerCase());
  const all: Waiting<T, P, C, D, S, L>[] = [];
  for (const task of status.waiting_for_user)
    if (task.state === "waiting" && kept(task.repo)) all.push({ key: `ask:${task.id}:${task.question || task.secret || ""}`, kind: "ask", task });
  for (const task of status.ended_last_day) if (task.state === "needs_human" && kept(task.repo)) all.push({ key: `task:${task.id}:${task.ended || ""}`, kind: "task", task });
  for (const task of status.asking_ok || []) if (kept(task.repo)) all.push({ key: `scheduled:${task.id}`, kind: "scheduled", task });
  for (const proposal of status.proposals_waiting || []) if (asksUser(proposal)) all.push({ key: `proposal:${proposal.id}`, kind: "proposal", proposal });
  for (const chat of from.chats || [])
    if (chat.state === "waiting" && chat.asks) all.push({ key: `chat:${chat.id}:${chat.asks.request}`, kind: "chat", chat: { ...chat, asks: chat.asks } });
  // The decisions of a pull request wait together, in one row, as long as one is unanswered, left to talk over, or has a
  // comment that waits for the user's OK; the key changes with a new decision, not with an answer.
  for (const d of from.decisions || []) if (kept(d.repo)) all.push({ key: `decisions:${d.pull}:${d.questions.map((q) => q.id).join(",")}`, kind: "decisions", decisions: d });
  // A setup waits when it is ready, or when Claude Code could not read the repository, for the user to install it or
  // sign in.
  for (const setup of from.suggestions || [])
    if ((setup.state === "ready" || (setup.state === "failed" && setup.blocked)) && kept(setup.repo)) all.push({ key: `setup:${setup.source}:${setup.at}`, kind: "setup", setup });
  for (const pull of from.open || [])
    if (kept(pull.pull.split("#")[0]) && !pull.waits_turn) all.push({ key: `pull:${pull.pull}:${pull.additions}:${pull.deletions}:${pull.state}`, kind: "pull", pull });
  return all;
}
