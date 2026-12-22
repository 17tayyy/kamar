import { useRef, useState } from "react";
import { toast } from "~/components/Toast";
import { api, apply, peek } from "~/data/api";
import type { Change } from "~/data/live";
import type { RepoSetting, Settings } from "~/data/work";
import type { McpServer } from "~/work/mcp";

// onSettings changes the settings on screen before kamar says it took them.
export function onSettings(to: (s: Settings) => Settings): Change {
  return (path, data) => (path === "/settings" ? to(data as Settings) : data);
}

// repoKey is how a repository's page is addressed: by its name, or by its source when another one has its name.
export function repoKey(r: RepoSetting, repos: RepoSetting[]): string {
  return repos.filter((x) => x.name === r.name).length > 1 ? r.source : r.name;
}

export function repoPath(r: RepoSetting, repos: RepoSetting[], tab = ""): string {
  return "/settings/repos/" + encodeURIComponent(repoKey(r, repos)) + (tab ? "/" + tab : "");
}

// RepoBody is what kamar takes to change a repository: all of it, each time.
export type RepoBody = Pick<RepoSetting, "source" | "project" | "base" | "gates" | "linear" | "release" | "briefs" | "automerge" | "automerge_lines"> & {
  setup: string;
  verify: string;
  automerge_protected: string[];
  ready: boolean;
  fixes: boolean;
  public: boolean;
  deps: string[];
  issues: "" | "github" | "linear";
  mcp_servers: McpServer[];
};

export function bodyOf(r: RepoSetting): RepoBody {
  return {
    source: r.source,
    project: r.project,
    base: r.base,
    gates: r.gates,
    setup: r.setup || "",
    ready: r.ready !== false,
    fixes: r.fixes !== false,
    public: r.public === true,
    deps: r.deps || [],
    verify: r.verify || "",
    issues: r.issues || "",
    linear: r.linear,
    release: { ...r.release, sections: r.release.sections || [], files: r.release.files || [] },
    briefs: r.briefs || "",
    automerge: r.automerge || "",
    automerge_protected: r.automerge_protected || [],
    automerge_lines: r.automerge_lines || 0,
    mcp_servers: r.mcp_servers || [],
  };
}

// Patch is a change of a repository, made from the repository as it is then, for the ones that build on what is there,
// such as a list.
export type Patch = (b: RepoBody) => Partial<RepoBody>;
export type Put = (patch: Partial<RepoBody> | Patch) => void;
export type Saving = "" | "saving" | "saved" | "failed";

// patched is the repository with a change, as kamar will say it is.
function patched(r: RepoSetting, patch: Patch): RepoSetting {
  const next = { ...r, ...patch(bodyOf(r)) };
  return { ...next, ships_on_merge: next.release.on_merge ?? next.ships_on_merge };
}

// useAutosave keeps each change of a repository as it comes. They show at once and go to kamar one after another, each
// made over what kamar took before, so that one it does not take spoils no other.
export function useAutosave(source: string): [Saving, Put] {
  const [state, setState] = useState<Saving>("");
  const queue = useRef(Promise.resolve());
  const pending = useRef(0);
  const taken = useRef<RepoBody>(undefined);
  const repoIn = (s?: Settings) => s?.repos.find((r) => r.source === source);
  const put: Put = (change) => {
    const now = repoIn(peek("/settings").data as Settings | undefined);
    if (!now) return;
    if (pending.current === 0) taken.current = bodyOf(now);
    const patch: Patch = typeof change === "function" ? change : () => change;
    const shown = apply(onSettings((s) => ({ ...s, repos: s.repos.map((r) => (r.source === source ? patched(r, patch) : r)) })));
    pending.current++;
    setState("saving");
    queue.current = queue.current.then(async () => {
      try {
        const said = repoIn(await api<Settings>("/settings/repos/update", { ...taken.current!, ...patch(taken.current!) }));
        if (said) taken.current = bodyOf(said);
        shown.done();
        pending.current--;
        if (pending.current === 0) setState((was) => (was === "failed" ? was : "saved"));
      } catch (e) {
        shown.undo();
        pending.current--;
        setState("failed");
        toast((e as Error).message, { kind: "error" });
      }
    });
  };
  return [state, put];
}
