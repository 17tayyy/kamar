import type { RepoNow } from "~/data/projectSettings";

// The settings of a repository that hardly anyone touches, in the groups of its fold.
const groups = {
  repository: ["project", "public", "fixes", "briefs", "linear-started", "linear-review"],
  copy: ["ready", "deps", "verify"],
  mcp: ["mcp"],
  production: ["tags", "release-branch", "on-merge", "notify", "sections", "files"],
} as const;
export type RestRow = (typeof groups)[keyof typeof groups][number];

const same = (a: string[], b: string[]) => a.join("\n") === b.join("\n");

// Whether each is not as kamar comes. No project is the one a repository comes in, so it never counts.
const changed: Record<RestRow, (r: RepoNow, usualDeps: string[]) => boolean> = {
  project: () => false,
  public: (r) => r.public,
  fixes: (r) => !r.fixes,
  briefs: (r) => !!r.briefs,
  "linear-started": (r) => !!r.linear_started,
  "linear-review": (r) => !!r.linear_review,
  ready: (r) => !r.ready,
  deps: (r, usual) => !same(r.deps, usual),
  verify: (r) => !!r.verify,
  mcp: (r) => r.mcp.length > 0,
  tags: (r) => !!r.release.tags,
  "release-branch": (r) => !!r.release.branch,
  "on-merge": (r) => r.release.on_merge !== r.release.on_merge_usual,
  notify: (r) => !r.release.notify,
  sections: (r) => r.release.sections.length > 0,
  files: (r) => r.release.files.length > 0,
};

// restRows are those a repository shows: one that ships with each merge has no next release to tell about.
export const restRows = (r: RepoNow): RestRow[] => Object.values(groups).flatMap((rows) => rows.filter((row) => row !== "notify" || !r.release.on_merge));
export const restChanged = (r: RepoNow, usualDeps: string[]) => restRows(r).filter((row) => changed[row](r, usualDeps)).length;

// isFolded says whether a row is in the fold: also one of an MCP server, and that of asking for a proposal.
export const isFolded = (r: RepoNow, row: string) => row === "propose" || row.startsWith("mcp-") || (restRows(r) as string[]).includes(row);
