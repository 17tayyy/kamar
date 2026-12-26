import type { Chat, Machine, Marks, Pull, PullQuestions, Repo, Status, Suggestion, Task } from "./types";
import { waitsOf } from "./waits";

export type ChatState = "running" | "waits" | "quiet";

// stateOf is how a chat stands, or nothing when kamar does not tell or tells one this app does not know.
export function stateOf(chat: Chat): ChatState | undefined {
  switch (chat.state) {
    case "answering":
      return "running";
    case "waiting":
      return "waits";
    case "idle":
    case "closed":
      return "quiet";
  }
  return undefined;
}

// projectsOf are the projects of the repositories, in their order; one without a project is its own.
export function projectsOf(repos: Repo[]): string[] {
  return [...new Set(repos.map((r) => r.project || r.repo))];
}

// projectOf is the project of a repository, given by its name or its source, or none when kamar does not have it.
export function projectOf(repos: Repo[], repo: string): string {
  const same = (name?: string) => name?.toLowerCase() === repo.toLowerCase();
  const found = repo && repos.find((r) => same(r.repo) || same(r.source));
  return found ? found.project || found.repo : "";
}

const newestFirst = (a: Chat, b: Chat) => Date.parse(b.updated) - Date.parse(a.updated);

export type Day = "today" | "yesterday" | "week" | "earlier";

export function dayOf(at: string, now: Date): Day {
  const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const days = (n: number) => new Date(midnight.getFullYear(), midnight.getMonth(), midnight.getDate() - n);
  const then = new Date(at);
  if (then >= midnight) return "today";
  if (then >= days(1)) return "yesterday";
  return then >= days(7) ? "week" : "earlier";
}

// pinnedAndRecent is the view with the pinned chats on top and the others by date, newest first.
export function pinnedAndRecent(chats: Chat[], now: Date): { pinned: Chat[]; days: { day: Day; chats: Chat[] }[] } {
  const sorted = [...chats].sort(newestFirst);
  const days: { day: Day; chats: Chat[] }[] = [];
  for (const chat of sorted.filter((c) => !c.pinned)) {
    const day = dayOf(chat.updated, now);
    if (days.at(-1)?.day !== day) days.push({ day, chats: [] });
    days.at(-1)!.chats.push(chat);
  }
  return { pinned: sorted.filter((c) => c.pinned), days };
}

// byProject is the view with a group per project, the one with the latest chat first and the chats of none last; in
// each, the pinned go first.
export function byProject(chats: Chat[], repos: Repo[]): { project: string; chats: Chat[] }[] {
  const groups = new Map<string, Chat[]>();
  for (const chat of [...chats].sort(newestFirst)) {
    const project = projectOf(repos, chat.repo);
    groups.set(project, [...(groups.get(project) || []), chat]);
  }
  return [...groups]
    .map(([project, list]) => ({ project, chats: [...list.filter((c) => c.pinned), ...list.filter((c) => !c.pinned)] }))
    .sort((a, b) => Number(!a.project) - Number(!b.project));
}

export interface Computer {
  // name is empty for kamar's server.
  name: string;
  online: boolean;
  running: number;
  paused?: boolean;
}

// computersOf are kamar's server and the user's computers that run tasks, with how many each runs now.
export function computersOf(running: Task[], machines: Machine[]): Computer[] {
  const on = (name: string) => running.filter((t) => (t.machine || "") === name).length;
  const of = (m: Machine) => ({ name: m.name, online: m.online, running: on(m.name), ...(m.paused && { paused: true }) });
  return [{ name: "", online: true, running: on("") }, ...machines.filter((m) => m.worker || on(m.name) > 0).map(of)];
}

function hasRepo(repos: Repo[]): (name: string) => boolean {
  const names = new Set(repos.map((r) => r.repo.toLowerCase()));
  return (name) => names.has(name.toLowerCase());
}

// waitingFor counts what waits for the user, but for the pull requests, which have a section of their own. The keys
// are those the Inbox marks what the user took off with.
export function waitingFor(from: { status: Status; chats?: Chat[]; decisions?: PullQuestions[]; suggestions?: Suggestion[]; marks?: Marks }): number {
  const gone = new Set(from.marks?.gone || []);
  return waitsOf(from).filter((w) => !gone.has(w.key)).length;
}

// mergesWaiting counts the open pull requests of these repositories that wait for a merge, which a draft does not.
export function mergesWaiting(pulls: Pull[], repos: Repo[]): number {
  const has = hasRepo(repos);
  return pulls.filter((p) => p.state === "open" && has(p.pull.split("#")[0])).length;
}
