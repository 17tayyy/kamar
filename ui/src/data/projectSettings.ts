import { gateSpec, parseGate, splitPaths } from "~/work/gate";
import type { FrameData } from "./frame";
import type { Change } from "./live";
import { windowPath, type SettingsData } from "./settingsWindow";

// The projects of the settings' window, as internal/api/settings_projects.go answers them and says what each field is.
export interface ProjectsNow {
  projects: ProjectNow[];
  automerge: { protected: string[]; lines: number };
  header: string;
  deps: string[];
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
  public: boolean;
  visibility?: string;
  fixes: boolean;
  briefs: "" | "auto" | "ask";
  linear_started: string;
  linear_review: string;
  ready: boolean;
  deps: string[];
  verify: string;
  mcp: McpNow[];
  release: ReleaseNow;
  proposed?: ProposedNow;
}

export interface ReleaseNow {
  tags: string;
  branch: string;
  on_merge: boolean;
  on_merge_usual: boolean;
  notify: boolean;
  sections: string[];
  files: string[];
}

// McpNow is an MCP server, with the names of its headers or variables: kamar never says their values.
export interface McpNow {
  name: string;
  type: "http" | "stdio";
  url?: string;
  command?: string;
  args: string[];
  names: string[];
  missing: string[];
}

export interface ProposedNow {
  setup: string;
  gates: { name: string; command: string; why: string; paths?: string[] }[];
  verify: string;
  notes?: string;
  error?: string;
  blocked?: boolean;
  at: string;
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

// ListChange is what a change adds to a list and takes out of it, for two at once to be both kept.
export interface ListChange {
  add: string[];
  drop: string[];
}

// McpChange is a change of the MCP server named was, or a new one without it. The headers or variables in set are written
// whole again, and those it does not name keep their value.
export interface McpChange {
  was?: string;
  remove?: boolean;
  name?: string;
  type?: McpNow["type"];
  url?: string;
  command?: string;
  args?: string[];
  set?: Record<string, string>;
  unset?: string[];
}

type Same =
  "automerge" | "lines" | "setup" | "base" | "issues" | "linear_team" | "linear_project" | "public" | "fixes" | "briefs" | "linear_started" | "linear_review" | "ready" | "verify";

// RepoPart is what a change of a repository sends: only its own.
export type RepoPart = Partial<Pick<RepoNow, Same>> & {
  protect?: string;
  unprotect?: string;
  gate?: GateChange;
  project?: string;
  deps?: ListChange;
  mcp?: McpChange;
  release?: Partial<Pick<ReleaseNow, "tags" | "branch" | "on_merge" | "notify">> & { sections?: ListChange; files?: ListChange };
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

// specOf writes a check for kamar to read it as it was written: one with no name whose command has an = in its first word,
// as CI=1 make test, takes the name kamar gives it, or that word would be read as its name.
export function specOf({ name, command, paths }: { name: string; command: string; paths: string[] }): string {
  const spec = gateSpec(name, command, paths);
  return name.trim() || parseGate(spec).command === command.trim() ? spec : gateSpec("gate", command, paths);
}

export const gateOf = (spec: string, last?: GateNow["last"]): GateNow => ({ ...parseGate(spec), spec, last });

function gatesWith(gates: GateNow[], { was, remove, ...to }: GateChange): GateNow[] {
  if (was === undefined) {
    const spec = specOf({ name: "", command: "", paths: [], ...to });
    return gates.some((g) => g.spec === spec) ? gates : [...gates, gateOf(spec)];
  }
  return gates.flatMap((g) => {
    if (g.spec !== was) return g;
    return remove ? [] : gateOf(specOf({ name: g.bare ? "" : g.name, command: g.command, paths: g.paths, ...to }), to.command === undefined ? g.last : undefined);
  });
}

const listWith = (list: string[], change?: ListChange) => (change ? [...new Set([...list.filter((x) => !change.drop.includes(x)), ...change.add])] : list);

function mcpWith(list: McpNow[], { was, remove, set = {}, unset = [], ...to }: McpChange): McpNow[] {
  const change = (m: McpNow): McpNow => {
    // The name of a header is the same in capitals or not.
    const same = (a: string, b: string) => a === b || (m.type === "http" && a.toLowerCase() === b.toLowerCase());
    const gone = [...unset, ...Object.keys(set)];
    return { ...m, ...to, names: [...m.names.filter((n) => !gone.some((g) => same(g, n))), ...Object.keys(set)].toSorted() };
  };
  if (was === undefined) return [...list, change({ name: "", type: "http", args: [], names: [], missing: [], ...to })];
  return list.flatMap((m) => (m.name !== was ? m : remove ? [] : change(m)));
}

// withPart is the repository with a change, as kamar will say it is. Without files of its own that have the ready copy made
// again, they are the usual ones.
export function withPart(r: RepoNow, { protect, unprotect, gate, project: _, deps, mcp, release, ...rest }: RepoPart, usual: string[] = []): RepoNow {
  const next = { ...r, ...rest };
  if (deps) {
    next.deps = listWith(r.deps, deps);
    if (!next.deps.length) next.deps = usual;
  }
  if (mcp) next.mcp = mcpWith(r.mcp, mcp);
  if (release) next.release = { ...r.release, ...release, sections: listWith(r.release.sections, release.sections), files: listWith(r.release.files, release.files) };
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
  // A server that named it has it from now on.
  const mcp = value ? r.mcp.map((m) => ({ ...m, missing: m.missing.filter((n) => n !== name) })) : r.mcp;
  return { ...r, mcp, keys: remove ? others : [...others, now].toSorted((a, b) => (a.name < b.name ? -1 : 1)) };
}

const onProjects =
  (to: (projects: ProjectNow[], all: ProjectsNow) => ProjectNow[]): Change =>
  (path, data) => {
    if (path !== windowPath) return data;
    const all = data as SettingsData;
    return { ...all, projects: { ...all.projects, projects: to(all.projects.projects, all.projects) } };
  };

export const onRepo = (source: string, to: (r: RepoNow, all: ProjectsNow) => RepoNow) =>
  onProjects((projects, all) => projects.map((p) => (p.repos.some((r) => r.source === source) ? { ...p, repos: p.repos.map((r) => (r.source === source ? to(r, all) : r)) } : p)));

const without = (projects: ProjectNow[], source: string) => projects.map((p) => ({ ...p, repos: p.repos.filter((r) => r.source !== source) }));
const inProject = (projects: ProjectNow[], name: string, repo: RepoNow) =>
  projects.some((p) => p.name === name) ? projects.map((p) => (p.name === name ? { ...p, repos: [...p.repos, repo] } : p)) : [...projects, { name, author: "", repos: [repo] }];
// A project is its repositories: there is none without them.
const kept = (projects: ProjectNow[]) => projects.filter((p) => p.repos.length);

export const onRemoved = (source: string) => onProjects((projects) => kept(without(projects, source)));

export const onMoved = (source: string, name: string) =>
  onProjects((projects) => {
    const repo = projects.flatMap((p) => p.repos).find((r) => r.source === source);
    return repo ? kept(inProject(without(projects, source), name, repo)) : projects;
  });

export interface AddedRepo {
  project: string;
  repo: RepoNow;
}

export const onAdded = (added: AddedRepo[]) =>
  onProjects((projects) =>
    added.reduce((all, { project, repo }) => (all.some((p) => p.repos.some((r) => r.source === repo.source)) ? all : inProject(all, project, repo)), projects),
  );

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
