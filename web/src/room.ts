// A computer as kamar's server lists it: worker says it runs a kamar worker, as one updating does though it offers no
// slots for now; one without is connected only for Claude Code's sessions.
export interface RoomSource {
  name: string;
  online: boolean;
  seen?: string;
  running: number;
  slots: number;
  updating?: boolean;
  worker?: boolean;
}

// RoomMachine is a computer a conversation may run on, with what its tasks and conversations take of its slots.
export interface RoomMachine {
  name: string;
  online: boolean;
  seen?: string;
  used: number;
  slots: number;
  updating: boolean;
}

// roomMachines are the computers a conversation may run on, with chats(name) the conversations that run there: not
// those connected only for Claude Code's sessions, which run no kamar worker.
export function roomMachines(machines: RoomSource[], chats: (name: string) => number): RoomMachine[] {
  return machines
    .filter((m) => m.worker ?? (m.slots > 0 || !!m.updating))
    .map((m) => ({ name: m.name, online: m.online, seen: m.seen, used: m.running + chats(m.name), slots: m.slots, updating: !!m.updating }));
}

// hasRoom says whether a computer takes one more conversation now.
export function hasRoom(m: RoomMachine): boolean {
  return m.online && !m.updating && m.used < m.slots;
}

// serverName is what kamar's server is called in the list of where a conversation runs: plain unless a computer goes
// by that name too.
export function serverName(machines: { name: string }[], plain: string, distinct: string): string {
  const same = (n: string) => n.trim().toLowerCase() === plain.trim().toLowerCase() || n.trim().toLowerCase() === "server";
  return machines.some((m) => same(m.name)) ? distinct : plain;
}

// roomState is how a computer of the list stands, in the words given: updating with what runs there, also while its
// kamar restarts and it asks for no work, off, or the slots its tasks and conversations take.
export function roomState(m: RoomMachine, words: { off: string; updating: (n: number) => string; used: (n: number, of: number) => string }): string {
  if (m.updating) return words.updating(m.used);
  if (!m.online) return words.off;
  return words.used(m.used, m.slots);
}

// chatPlan is the plan a new conversation spends where it runs, by the account its conversations have there: the plan
// of the tasks where they have none of their own, as everywhere when nowhere does, and none while kamar cannot tell,
// as before it picks the computer.
export function chatPlan<P extends { account?: string; no_data?: boolean }>(
  plans: { plan?: P; chat_plans?: P[] },
  account: { folder?: string; email?: string } | undefined,
): P | undefined {
  if (!plans.chat_plans?.length) return plans.plan;
  if (!account) return undefined;
  if (!account.folder) return plans.plan;
  return plans.chat_plans.find((p) => p.account === account.email && !p.no_data);
}
