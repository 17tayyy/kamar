import { FolderGit2, Lock, Plus, Search } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { api, type Found, type Settings } from "../api";
import { ago } from "../format";
import { t, tn } from "../i18n";
import { Skeleton } from "./Skeleton";
import { toast } from "./Toast";

// GitHubMark is GitHub's mark, for the repositories that come from there.
export function GitHubMark() {
  return (
    <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true" className="faint" fill="currentColor">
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
    <div className={"chooser" + (compact ? " compact" : "")}>
      <div className="chooser-tools">
        <label className="chooser-search">
          <Search size={14} />
          <input placeholder={t("settings.findHint")} value={q} onChange={(e) => setQ(e.target.value)} />
        </label>
        {free.length > 0 && (
          <button className="btn quiet" onClick={() => setPicked(all ? new Set() : new Set(free.map((r) => r.source)))}>
            {all ? t("settings.none") : t("settings.all")}
          </button>
        )}
      </div>
      <div className="chooser-list">
        {!found && !error && <Skeleton rows={4} />}
        {found && shown.length === 0 && <div className="calm faint">{q ? t("settings.noMatch") : t("settings.noneFound", { root: found.root })}</div>}
        {found && found.github.state !== "ok" && !q && (
          <div className="calm faint chooser-note">
            {found.github.state === "none" ? t("settings.githubNone") : t("settings.githubFailed", { why: found.github.problem || "" })}
          </div>
        )}
        {shown.map((r) => (
          <label key={r.source} className={"row hoverable chooser-row" + (r.added ? " added" : "")}>
            <input type="checkbox" className="check" checked={r.added || picked.has(r.source)} disabled={r.added} onChange={() => toggle(r.source)} />
            {r.kind === "github" ? <GitHubMark /> : <FolderGit2 size={14} className="faint" />}
            <span className="lines">
              <span className="title">
                {r.name}
                {r.private && <Lock size={11} className="faint" style={{ marginLeft: 6 }} aria-label={t("settings.private")} />}
              </span>
              <span className="sub">
                {r.shown}
                {r.kind === "folder" && r.github && <span className="faint"> · {r.github}</span>}
                {r.about && <span className="faint"> · {r.about}</span>}
              </span>
            </span>
            <span className="date">{r.added ? t("settings.added") : r.last ? ago(r.last) : ""}</span>
          </label>
        ))}
      </div>
      <form
        className="chooser-typed"
        onSubmit={(e) => {
          e.preventDefault();
          add([typed]);
        }}
      >
        <input className="input" placeholder={t("settings.typedHint")} value={typed} onChange={(e) => setTyped(e.target.value)} />
        <button className="btn" disabled={busy || !typed.trim()}>
          <Plus size={14} /> {t("settings.addOne")}
        </button>
      </form>
      {error && <div className="error">{error}</div>}
      <div className="chooser-foot">
        <span className="faint">{found ? foundLine(found) : ""}</span>
        <button className="btn primary" disabled={busy || picked.size === 0} onClick={() => add([...picked])}>
          {picked.size > 0 ? tn("settings.addN", picked.size) : t("settings.pick")}
        </button>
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
