import { FolderGit2, Lock, Plus, Search } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { api } from "~/data/api";
import type { Found, Settings } from "~/data/work";
import { ago } from "~/work/format";
import { t, tn } from "~/i18n";
import { Skeleton } from "~/components/work/Skeleton";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { cn } from "~/lib/utils";

// GitHubMark is GitHub's mark, for the repositories that come from there.
export function GitHubMark() {
  return (
    <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true" className="text-muted-foreground" fill="currentColor">
      <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z" />
    </svg>
  );
}

// RepoChooser finds the git checkouts on the machine kamar runs on and the repositories on GitHub its token reaches,
// and adds the ones the user picks, or any folder or GitHub repository they type.
export function RepoChooser({ onAdded, compact }: { onAdded?: (s: Settings) => void; compact?: boolean }) {
  const [found, setFound] = useState<Found>();
  const [error, setError] = useState<string>();
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [q, setQ] = useState("");
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api<Found>("/settings/found")
      .then(setFound)
      .catch((e) => setError((e as Error).message));
  }, []);

  const free = useMemo(() => (found?.repos || []).filter((r) => !r.added), [found]);
  const shown = useMemo(() => {
    const s = q.trim().toLowerCase();
    if (!s) return found?.repos || [];
    return (found?.repos || []).filter((r) => (r.shown + " " + (r.github || "") + " " + (r.about || "")).toLowerCase().includes(s));
  }, [found, q]);
  const all = free.length > 0 && free.every((r) => picked.has(r.source));

  function toggle(source: string) {
    const next = new Set(picked);
    if (next.has(source)) next.delete(source);
    else next.add(source);
    setPicked(next);
  }

  async function add(sources: string[]) {
    if (sources.length === 0 || busy) return;
    setBusy(true);
    setError(undefined);
    try {
      const s = await api<Settings>("/settings/repos", { sources });
      toast(tn("settings.reposAdded", sources.length));
      setFound((f) => f && { ...f, repos: f.repos.map((r) => (sources.includes(r.source) ? { ...r, added: true } : r)) });
      setPicked(new Set());
      setTyped("");
      onAdded?.(s);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className={cn("flex flex-col" + (compact ? " " : ""))}>
      <div className="flex items-center gap-2 px-4 pt-2 pr-3 pl-4.5 pb-1">
        <label className="flex-1 flex items-center gap-2 text-muted-foreground [&_input]:flex-1 [&_input]:min-w-0 [&_input]:h-7.5 [&_input]:border-0 [&_input]:bg-transparent [&_input]:text-foreground">
          <Search size={14} />
          <input placeholder={t("settings.findHint")} value={q} onChange={(e) => setQ(e.target.value)} />
        </label>
        {free.length > 0 && (
          <Button variant="ghost-muted" onClick={() => setPicked(all ? new Set() : new Set(free.map((r) => r.source)))}>
            {all ? t("settings.none") : t("settings.all")}
          </Button>
        )}
      </div>
      <div className="max-h-[min(46vh,_420px)] overflow-auto px-0 pt-0.5 pb-1.5 border-t border-b">
        {!found && !error && <Skeleton rows={4} />}
        {found && shown.length === 0 && (
          <div className="flex items-center gap-2.5 px-4 py-3 text-muted-foreground">{q ? t("settings.noMatch") : t("settings.noneFound", { root: found.root })}</div>
        )}
        {found && found.github.state !== "ok" && !q && (
          <div className="flex items-center gap-2.5 px-4 py-3 text-muted-foreground pt-2.5">
            {found.github.state === "none" ? t("settings.githubNone") : t("settings.githubFailed", { why: found.github.problem || "" })}
          </div>
        )}
        {shown.map((r) => (
          <label
            key={r.source}
            className={cn(
              "relative flex items-center gap-2.5 min-h-9.5 mx-1.5 my-0 px-3 py-0 rounded-md text-foreground max-md:min-h-12 max-md:mx-1 max-md:my-0 min-h-10 m-0 px-5 rounded-none gap-3 hover:bg-accent/60 hover:[transition-duration:0s] min-h-11.5 cursor-pointer" +
                (r.added ? " cursor-default opacity-55" : ""),
            )}
          >
            <input
              type="checkbox"
              className="inline-grid [place-content:center] w-[15px] h-[15px] flex-none m-0 border border-input rounded-sm bg-card cursor-pointer pointer-events-none opacity-100"
              checked={r.added || picked.has(r.source)}
              disabled={r.added}
              onChange={() => toggle(r.source)}
            />
            {r.kind === "github" ? <GitHubMark /> : <FolderGit2 size={14} className="text-muted-foreground" />}
            <span className="flex-1 min-w-0 flex flex-col">
              <span className="min-w-0 flex-1 overflow-hidden text-ellipsis whitespace-nowrap font-medium text-sm">
                {r.name}
                {r.private && <Lock size={11} className="text-muted-foreground" style={{ marginLeft: 6 }} aria-label={t("settings.private")} />}
              </span>
              <span className="mt-[1px] text-muted-foreground text-xs overflow-hidden text-ellipsis whitespace-nowrap">
                {r.shown}
                {r.kind === "folder" && r.github && <span className="text-muted-foreground"> · {r.github}</span>}
                {r.about && <span className="text-muted-foreground"> · {r.about}</span>}
              </span>
            </span>
            <span className="text-right text-muted-foreground text-xs whitespace-nowrap tabular-nums min-w-11">{r.added ? t("settings.added") : r.last ? ago(r.last) : ""}</span>
          </label>
        ))}
      </div>
      <form
        className="flex gap-1.5 px-4 pt-3 pb-0"
        onSubmit={(e) => {
          e.preventDefault();
          add([typed]);
        }}
      >
        <input
          className="h-8 w-full min-w-0 rounded-lg border border-input bg-popover px-2.5 text-sm outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
          placeholder={t("settings.typedHint")}
          value={typed}
          onChange={(e) => setTyped(e.target.value)}
        />
        <Button variant="outline" disabled={busy || !typed.trim()}>
          <Plus size={14} /> {t("settings.addOne")}
        </Button>
      </form>
      {error && <div className="rounded-lg border border-destructive/24 bg-destructive/6 px-3 py-2 text-destructive-foreground text-sm wrap-anywhere">{error}</div>}
      <div className="flex items-center gap-2.5 px-4 pt-3 pb-3.5 text-xs">
        <span className="text-muted-foreground">{found ? foundLine(found) : ""}</span>
        <Button disabled={busy || picked.size === 0} onClick={() => add([...picked])}>
          {picked.size > 0 ? tn("settings.addN", picked.size) : t("settings.pick")}
        </Button>
      </div>
    </div>
  );
}

function foundLine(f: Found): string {
  const folders = f.repos.filter((r) => r.kind === "folder").length;
  const github = f.repos.length - folders;
  if (github === 0) return tn("settings.foundN", folders, { root: f.root });
  if (folders === 0) return tn("settings.foundGitHub", github);
  return tn("settings.foundN", folders, { root: f.root }) + " · " + tn("settings.foundGitHub", github);
}
