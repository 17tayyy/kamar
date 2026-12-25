import { gateSpec, parseGate, splitPaths } from "~/work/gate";
import type { FrameData } from "./frame";
import type { Change } from "./live";
import { windowPath, type SettingsData } from "./settingsWindow";

// The projects of the settings' window, as internal/api/settings_projects.go answers them and says what each field is.
export interface ProjectsNow {
  projects: ProjectNow[];
  automerge: { protected: string[]; lines: number };
  header: string;
  problem?: string;
}

export interface ProjectNow {
  name: string;
  author: string;
  repos: RepoNow[];
}

export interface RepoNow {
  source: string;
  name: string;
  missing?: boolean;
  proposal?: "detecting" | "ready" | "failed";
  automerge: boolean;
  protected: string[];
  lines: number;
  gates: GateNow[];
  found: GateNow[];
  setup: string;
  keys: KeyNow[];
  base: string;
  branch?: string;
  issues: "" | "github" | "linear";
  linear_team: string;
  linear_project: string;
  computers: string[];
}

export interface GateNow {
  spec: string;
  name: string;
  command: string;
  paths: string[];
  bare?: boolean;
  last?: { ok: boolean; flaky?: boolean; at: string; task: string };
}

export interface KeyNow {
  name: string;
  hosts: string[];
  header: string;
  checks_only?: boolean;
  updated?: string;
}

// GateChange is a change of the check written as was, or a new one without it. Only what it has changes.
export interface GateChange {
  was?: string;
  remove?: boolean;
  name?: string;
  command?: string;
  paths?: string[];
}

// RepoPart is what a change of a repository sends: only its own.
export type RepoPart = Partial<Pick<RepoNow, "automerge" | "lines" | "setup" | "base" | "issues" | "linear_team" | "linear_project">> & {
  protect?: string;
  unprotect?: string;
  gate?: GateChange;
};

// KeyPart never goes on screen nor on the device with its value.
export interface KeyPart {
  name: string;
  new?: boolean;
  remove?: boolean;
  value?: string;
  hosts?: string[];
  header?: string;
}

export const gateOf = (spec: string, last?: GateNow["last"]): GateNow => ({ ...parseGate(spec), spec, last });

function gatesWith(gates: GateNow[], { was, remove, ...to }: GateChange): GateNow[] {
  const written = (g: { name: string; command: string; paths: string[] }) => gateSpec(g.name, g.command, g.paths);
  if (was === undefined) {
    const spec = written({ name: "", command: "", paths: [], ...to });
    return gates.some((g) => g.spec === spec) ? gates : [...gates, gateOf(spec)];
  }
  return gates.flatMap((g) => {
    if (g.spec !== was) return g;
    return remove ? [] : gateOf(written({ name: g.bare ? "" : g.name, command: g.command, paths: g.paths, ...to }), to.command === undefined ? g.last : undefined);
  });
}

// withPart is the repository with a change, as kamar will say it is.
export function withPart(r: RepoNow, { protect, unprotect, gate, ...rest }: RepoPart): RepoNow {
  const next = { ...r, ...rest };
  if (protect) next.protected = [...new Set([...r.protected, ...splitPaths(protect)])];
  if (unprotect) next.protected = next.protected.filter((p) => p !== unprotect);
  if (gate) {
    next.gates = gatesWith(r.gates, gate);
    next.found = r.found.filter((f) => !next.gates.some((g) => g.name === f.name && g.command === f.command));
  }
  return next;
}

export function withKey(r: RepoNow, { name, remove, hosts, header, value }: KeyPart): RepoNow {
  const had = r.keys.find((k) => k.name === name) ?? { name, hosts: [], header: "" };
  const now: KeyNow = { ...had, hosts: hosts ?? had.hosts, header: header ?? had.header, updated: value ? new Date().toISOString() : had.updated };
  const others = r.keys.filter((k) => k.name !== name);
  return { ...r, keys: remove ? others : [...others, now].toSorted((a, b) => (a.name < b.name ? -1 : 1)) };
}

const onProjects =
  (to: (projects: ProjectNow[]) => ProjectNow[]): Change =>
  (path, data) => {
    if (path !== windowPath) return data;
    const all = data as SettingsData;
    return { ...all, projects: { ...all.projects, projects: to(all.projects.projects) } };
  };

export const onRepo = (source: string, to: (r: RepoNow) => RepoNow) =>
  onProjects((projects) => projects.map((p) => (p.repos.some((r) => r.source === source) ? { ...p, repos: p.repos.map((r) => (r.source === source ? to(r) : r)) } : p)));

export const onProject = (name: string, to: Partial<ProjectNow>) => onProjects((projects) => projects.map((p) => (p.name === name ? { ...p, ...to } : p)));

// onName is a project with another name, also in the frame, which leaves the one chosen once it is not among them.
export const onName =
  (name: string, rename: string): Change =>
  (path, data) => {
    if (path !== "/frame") return onProject(name, { name: rename })(path, data);
    const frame = data as FrameData;
    return { ...frame, projects: frame.projects.map((p) => (p.name === name ? { ...p, name: rename } : p)) };
  };

const shortName = (r: RepoNow) => r.name.split("/").pop();

// repoRef is how the address says a repository: by its name, or by its source when another one has it too.
export const repoRef = (projects: ProjectNow[], r: RepoNow) => (projects.flatMap((p) => p.repos).filter((x) => x.name === r.name).length > 1 ? r.source : r.name);

// repoAt is the repository an address says, also as those of before did, by the last part of its name. When two have it, it
// is neither.
export function repoAt(projects: ProjectNow[], ref: string): { project: ProjectNow; repo: RepoNow } | "many" | undefined {
  const all = projects.flatMap((project) => project.repos.map((repo) => ({ project, repo })));
  const exact = all.find((x) => x.repo.source === ref);
  if (exact) return exact;
  for (const name of [(r: RepoNow) => r.name, shortName]) {
    const found = all.filter((x) => name(x.repo) === ref);
    if (found.length) return found.length > 1 ? "many" : found[0];
  }
  return undefined;
}

// goesAlone says whether what kamar does in a repository goes in without the user: without checks nothing does.
export const goesAlone = (r: RepoNow) => r.automerge && r.gates.length > 0;
