import { act, undoable } from "~/data/act";
import { api } from "~/data/api";
import { runsAs, serverPlace, type ComputerNow, type ComputersNow } from "~/data/computers";
import type { Change } from "~/data/live";
import { windowPath, type SettingsData } from "~/data/settingsWindow";
import type { Accounts, Place } from "~/data/work";
import { t } from "~/i18n";
import { diskSize } from "~/work/disk";

const onComputers =
  (to: (c: ComputersNow) => ComputersNow): Change =>
  (path, data) =>
    path === windowPath ? { ...(data as SettingsData), computers: to((data as SettingsData).computers) } : data;
const onMachine = (name: string, to: (m: ComputerNow) => ComputerNow) => onComputers((c) => ({ ...c, machines: c.machines.map((m) => (m.name === name ? to(m) : m)) }));
const onAccounts = (name: string, to: (a: Accounts) => Accounts) =>
  name
    ? onMachine(name, (m) => (m.accounts ? { ...m, accounts: to(m.accounts) } : m))
    : onComputers((c) => (c.server.accounts ? { ...c, server: { ...c.server, accounts: to(c.server.accounts) } } : c));
const onPlaces = (to: (places: Place[]) => Place[]) => onComputers((c) => ({ ...c, places: to(c.places) }));

// The changes of one thing go to kamar one after another, for both of two in a row to stay.
const last = new Map<string, Promise<unknown>>();
function inTurn(what: string, path: string, body: object) {
  const sent = (last.get(what) ?? Promise.resolve()).then(() => api(path, body));
  last.set(
    what,
    sent.catch(() => {}),
  );
  return sent;
}

// saveRuns changes only how many tasks a computer runs at once, or only their memory: the other goes on as it was.
export function saveRuns(m: ComputerNow, change: { slots: number } | { memory: string }) {
  const sent = inTurn("runs:" + m.name, "/machines/settings", { name: m.name, ...change });
  return act(() => sent, {
    sub: m.name,
    change: onMachine(m.name, (now) => {
      const { slots, memory, slotsHere, memoryHere } = runsAs(now);
      const settings = { slots, memory, own_slots: !slotsHere, own_memory: !memoryHere, ...change };
      return { ...now, settings: { ...settings, ...("slots" in change ? { own_slots: false } : { own_memory: false }) } };
    }),
  });
}

export const forgetRuns = (m: ComputerNow) =>
  act(() => inTurn("runs:" + m.name, "/machines/settings/forget", { name: m.name }), {
    says: t("set.m.forgotten", { name: m.name }),
    change: onMachine(m.name, ({ settings: _, ...now }) => ({ ...now, going_back: true })),
  });

export const pause = (name: string, until: string | undefined, stop: boolean) =>
  act(() => api("/machines/pause", { machine: name, stop, until }), {
    sub: name,
    change: onMachine(name, (m) => ({ ...m, paused: { since: new Date().toISOString(), until, stop } })),
  });

// resume ends the pause of a computer, and says so when it still gets no work, as its disk has no room.
export const resume = ({ name, disk }: ComputerNow) =>
  act(() => api("/machines/resume", { machine: name }), {
    says: t(disk?.none ? "set.m.resumed.noRoom" : "set.m.resumed", { name }),
    sub: disk?.none ? t("set.m.resumed.noRoom.why", { free: diskSize(disk.free), enough: diskSize(disk.enough ?? 0) }) : undefined,
    change: onMachine(name, ({ paused: _, ...m }) => m),
  });

export const removeComputer = (m: ComputerNow) =>
  undoable(t("set.m.removed", { name: m.name }), () => api(`/devices/${m.device}/remove`, {}), {
    change: onComputers((c) => ({ ...c, machines: c.machines.filter((x) => x.name !== m.name), places: c.places.filter((p) => p.name !== m.name) })),
  });

// chooseAccount has the tasks of a computer, or the sessions the user opens on it from the Claude app, run with one of its
// accounts from then on.
export function chooseAccount(name: string, what: "tasks" | "chats", folder: string, says: string) {
  const sent = inTurn("account:" + name, "/machines/accounts", { name, [what]: folder });
  return act(() => sent, { says, change: onAccounts(name, (a) => ({ ...a, [what]: folder || undefined })) });
}

// signIn starts signing in to one more account on a computer, gives the code of Claude's page, or cancels it.
export function signIn(name: string, how: "start" | "cancel" | { code: string }) {
  const code = typeof how === "object" ? how.code : undefined;
  const at = new Date().toISOString();
  const login: Accounts["login"] = how === "cancel" ? undefined : { stage: code ? "checking" : "opening", at };
  return act(() => api("/machines/accounts/login", { name, do: code ? "code" : how, code }), { change: onAccounts(name, (a) => ({ ...a, login })) });
}

// move takes a place of the order up or down. It goes as a step, and shows as the order it leaves.
export function move(places: Place[], name: string, by: 1 | -1) {
  const names = places.map((p) => p.name);
  const from = names.indexOf(name);
  names.splice(from + by, 0, ...names.splice(from, 1));
  const sent = inTurn("order", "/machines/order", { move: name, by });
  return act(() => sent, { change: onPlaces((now) => [...now].sort((a, b) => names.indexOf(a.name) - names.indexOf(b.name))) });
}

// takeRepo has a place take a repository, or leave it, over what it takes then.
export function takeRepo(p: Place, source: string, takes: boolean, every: string[]) {
  const sent = inTurn("repos:" + p.name, "/machines/repos", { name: p.name, [takes ? "add" : "drop"]: [source] });
  return act(() => sent, {
    change: onPlaces((now) =>
      now.map((x) => {
        if (x.name !== p.name) return x;
        const had = x.repos ?? (x.any ? every : []);
        return { ...x, any: true, repos: every.filter((s) => (s === source ? takes : had.includes(s))) };
      }),
    ),
  });
}

// takeAll has a place take every repository, none, or, kamar's server, only its own tasks.
export function takeAll(p: Place, what: "all" | "none" | "own") {
  const repos = what === "none" ? [] : null;
  const sent = inTurn("repos:" + p.name, "/machines/repos", { name: p.name, repos, any: what === "all" });
  return act(() => sent, { change: onPlaces((now) => now.map((x) => (x.name === p.name ? { ...x, repos, any: what !== "own" || p.name !== serverPlace } : x))) });
}
