import type { SectionNow } from "./settingsWindow";
import type { Accounts, DiskNow, KnownAccount, Machine, MemoryState, Place } from "./work";

// What Claude accounts and Computers show, in the answer of the settings. internal/api/settings_computers.go says what each
// field is. The computer with no name is kamar's server.
export interface ComputersNow extends SectionNow {
  server: ServerNow;
  machines: ComputerNow[];
  places: Place[];
  needs_access?: boolean;
}

export interface Doing {
  id: string;
  task: string;
}

export interface ServerNow {
  slots: number;
  doing: Doing[];
  waiting: number;
  memory: MemoryState;
  disk?: DiskNow;
  accounts?: Accounts;
}

export interface ComputerNow extends Machine {
  device: string;
  doing: Doing[];
}

// mostRoom is what the tasks of a computer go by for kamar to choose the account with the most room.
export const mostRoom = "auto";
export const serverPlace = "server";

// takesWork says whether a computer runs tasks, and not only the user's own sessions.
export const takesWork = (m: Machine) => !!m.worker || m.slots > 0 || !!m.settings;

// Where is a computer with its accounts, as one of the places they may be in.
export interface Where {
  name: string;
  online: boolean;
  seen?: string;
  accounts: Accounts;
}

export function wheresOf({ server, machines }: ComputersNow): Where[] {
  const all = [{ name: "", online: true, accounts: server.accounts }, ...machines.filter((m) => takesWork(m) || m.accounts?.known.length)];
  return all.flatMap(({ accounts, ...m }) => (accounts ? [{ name: m.name, online: m.online, seen: "seen" in m ? m.seen : undefined, accounts }] : []));
}

export const usedByTasks = (a: Accounts) => a.next || a.in_use || "";

export interface AccountNow {
  key: string;
  email?: string;
  folder: string;
  plan?: string;
  signedIn: boolean;
  usage?: KnownAccount["usage"];
  // at are the computers that have it, and tasks those whose tasks run with it.
  at: { name: string; online: boolean }[];
  tasks: string[];
  problems: string[];
}

// accountsIn are the Claude accounts of every computer, each once: two with the same email are one, and one with no email
// is that of its folder in its computer. Those of the tasks go first.
export function accountsIn(computers: ComputersNow): AccountNow[] {
  const all = new Map<string, AccountNow>();
  for (const w of wheresOf(computers))
    for (const k of w.accounts.known) {
      const key = k.email ? k.email.toLowerCase() : `${w.name}:${k.folder}`;
      const one = all.get(key) ?? { key, email: k.email, folder: k.folder, signedIn: false, at: [], tasks: [], problems: [] };
      all.set(key, one);
      one.plan ||= k.plan;
      one.usage ||= k.usage;
      one.signedIn ||= k.signed_in;
      if (!one.at.some((a) => a.name === w.name)) one.at.push({ name: w.name, online: w.online });
      if (k.folder === usedByTasks(w.accounts) && !one.tasks.includes(w.name)) one.tasks.push(w.name);
      if (k.problem && !one.problems.includes(k.problem)) one.problems.push(k.problem);
    }
  const rank = (a: AccountNow) => (a.tasks.length ? 0 : a.signedIn ? 1 : 2);
  return [...all.values()].sort((a, b) => rank(a) - rank(b));
}

// memoryOK says whether v is an amount of memory kamar takes, such as 10G or 512M: at least 512M.
export function memoryOK(v: string): boolean {
  const m = /^(\d+(?:\.\d+)?)\s*([KMGT]?)B?$/i.exec(v.trim());
  if (!m) return false;
  return Number(m[1]) * 1024 ** " KMGT".indexOf((m[2] || " ").toUpperCase()) >= 512 * 1024 ** 2;
}

// runsAs is how a computer runs tasks: how many at once and their memory, none for no limit. Each says whether it was set
// here, over the computer's own file. While it goes back to that file what was not set here is not known, 0 and none, which
// goingBack says.
export function runsAs(m: Machine) {
  const s = m.settings;
  const [slotsHere, memoryHere] = [!!s && !s.own_slots, !!s && !s.own_memory];
  const own = m.going_back ? { slots: 0, memory: "" } : { slots: s?.slots ?? m.slots, memory: s?.memory ?? m.memory?.limit ?? "" };
  return {
    slots: slotsHere ? s!.slots : own.slots,
    memory: memoryHere ? s!.memory : own.memory,
    slotsHere,
    memoryHere,
    goingBack: !!m.going_back && !(slotsHere && memoryHere),
  };
}

export type Lasts = "while" | "until" | "forever";

// pauseEnds is when a pause that starts at now ends: after so many hours, or the next time it is an hour such as 18:30.
export function pauseEnds(lasts: Lasts, hours: number, time: string, now = new Date()): string | undefined {
  if (lasts === "forever") return undefined;
  if (lasts === "while") return new Date(now.getTime() + hours * 3_600_000).toISOString();
  const [h, min] = time.split(":").map(Number);
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate(), h, min);
  return (today > now ? today : new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, h, min)).toISOString();
}

// takesOf says what a place takes of the tasks of any computer. That nobody has said it is every repository for a computer,
// and none for kamar's server.
export function takesOf(p: Place): "all" | "own" | "none" | "some" {
  if (!p.repos) return p.any ? "all" : "own";
  return p.repos.length ? "some" : "none";
}
