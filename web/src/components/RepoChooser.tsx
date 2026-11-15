import { FolderGit2, Plus, Search } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { api, type FoundRepo, type Settings } from "../api";
import { ago } from "../format";
import { t, tn } from "../i18n";
import { Skeleton } from "./Skeleton";
import { toast } from "./Toast";

// RepoChooser finds the git checkouts on the machine kamar runs on and adds the ones the user picks, or any folder or
// GitHub repository they type.
export function RepoChooser({ onAdded, compact }: { onAdded?: (s: Settings) => void; compact?: boolean }) {
  const [found, setFound] = useState<{ root: string; repos: FoundRepo[] }>();
  const [error, setError] = useState<string>();
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [q, setQ] = useState("");
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api<{ root: string; repos: FoundRepo[] }>("/settings/found")
      .then(setFound)
      .catch((e) => setError((e as Error).message));
  }, []);

  const free = useMemo(() => (found?.repos || []).filter((r) => !r.added), [found]);
  const shown = useMemo(() => {
    const s = q.trim().toLowerCase();
    if (!s) return found?.repos || [];
    return (found?.repos || []).filter((r) => (r.shown + " " + (r.github || "")).toLowerCase().includes(s));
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
        {shown.map((r) => (
          <label key={r.source} className={"row hoverable chooser-row" + (r.added ? " added" : "")}>
            <input type="checkbox" className="check" checked={r.added || picked.has(r.source)} disabled={r.added} onChange={() => toggle(r.source)} />
            <FolderGit2 size={14} className="faint" />
            <span className="lines">
              <span className="title">{r.name}</span>
              <span className="sub">
                {r.shown}
                {r.github && <span className="faint"> · {r.github}</span>}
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
        <span className="faint">{found ? tn("settings.foundN", found.repos.length, { root: found.root }) : ""}</span>
        <button className="btn primary" disabled={busy || picked.size === 0} onClick={() => add([...picked])}>
          {picked.size > 0 ? tn("settings.addN", picked.size) : t("settings.pick")}
        </button>
      </div>
    </div>
  );
}
