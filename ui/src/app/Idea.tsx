import { Lightbulb } from "lucide-react";
import { useState, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { api, changed } from "~/data/api";
import type { FrameData } from "~/data/frame";
import { t } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { navigate } from "~/router";
import { Layer } from "./Layer";
import { focus } from "./look";
import { ProjectMark } from "./ProjectMark";

function Choice({ on, phone, onClick, children }: { on: boolean; phone: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      aria-pressed={on}
      className={cn(
        "flex min-w-0 max-w-full cursor-pointer items-center gap-1.5 rounded-app-row border border-app-line px-2.25 font-medium text-app-mut hover:bg-app-hov hover:text-app-fg aria-pressed:bg-app-sel aria-pressed:text-app-fg",
        phone ? "h-app-touch" : "h-6.75",
        focus,
      )}
      onClick={onClick}
      type="button"
    >
      {children}
    </button>
  );
}

// Idea writes one down: until kamar keeps ideas of their own, a task of the backlog that waits for the user to start it.
export function Idea({ open, onClose, projects, phone }: { open: boolean; onClose: () => void; projects: FrameData["projects"]; phone: boolean }) {
  const shown = useStored(projectKey);
  const [text, setText] = useState("");
  const [picked, setPicked] = useState("");
  const [repoPicked, setRepo] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const project = projects.find((p) => p.name === (picked || shown)) || projects[0];
  const repo = project?.repos.includes(repoPicked) ? repoPicked : project?.repos[0];

  async function save() {
    if (!text.trim() || !repo || busy) return;
    setBusy(true);
    setError("");
    try {
      const { id } = await api<{ id: string }>("/tasks", { repo, task: text.trim(), start: false, start_mode: "manual" });
      setText("");
      setPicked("");
      onClose();
      toast(t("frame.ideaSaved"), { sub: text.trim().split("\n")[0], open: () => navigate("/tasks/" + id) });
      changed();
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  }

  return (
    <Layer label={t("frame.idea")} onClose={onClose} open={open} phone={phone}>
      <div className="flex min-h-0 flex-col gap-3 overflow-y-auto p-4">
        <h2 className="flex items-center gap-1.75 font-medium text-app-mut">
          <Lightbulb className="size-3.5" />
          {t("frame.idea")}
        </h2>
        <textarea
          aria-label={t("frame.idea")}
          autoFocus
          className={cn(
            "block w-full resize-none rounded-lg border border-app-line bg-app-card px-2.75 py-2 outline-none placeholder:text-app-mut focus:border-app-mut",
            phone && "text-base",
          )}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void save();
          }}
          placeholder={t("frame.ideaHint")}
          rows={5}
          value={text}
        />
        {!project && <p className="text-app-mut">{t("frame.ideaNoRepos")}</p>}
        {projects.length > 1 && (
          <div aria-label={t("frame.ideaWhere")} className="flex flex-wrap gap-1.5" role="group">
            {projects.map((p, i) => (
              <Choice key={p.name} on={p === project} onClick={() => setPicked(p.name)} phone={phone}>
                <ProjectMark at={i} name={p.name} />
                <span className="truncate">{p.name}</span>
              </Choice>
            ))}
          </div>
        )}
        {project && project.repos.length > 1 && (
          <div aria-label={t("frame.ideaRepo")} className="flex flex-wrap gap-1.5" role="group">
            {project.repos.map((r) => (
              <Choice key={r} on={r === repo} onClick={() => setRepo(r)} phone={phone}>
                <span className="truncate">{r}</span>
              </Choice>
            ))}
          </div>
        )}
        {error && (
          <p className="wrap-anywhere text-app-red" role="alert">
            {t("frame.ideaFailed", { why: error })}
          </p>
        )}
      </div>
      <div className="flex shrink-0 justify-end border-app-line border-t px-4 py-3">
        <button
          className={cn(
            "cursor-pointer rounded-app-row bg-app-primary px-3 font-medium text-app-primary-fg hover:opacity-88 disabled:cursor-default disabled:opacity-42",
            phone ? "h-app-touch flex-1 text-app-touch" : "h-8",
            focus,
          )}
          disabled={!text.trim() || !repo || busy}
          onClick={() => void save()}
          type="button"
        >
          {t("frame.ideaSave")}
        </button>
      </div>
    </Layer>
  );
}
