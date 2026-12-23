import { ChevronLeft, X } from "lucide-react";
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { api, changed } from "~/data/api";
import type { FrameData } from "~/data/frame";
import { workAddress } from "~/data/whole";
import { t } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { navigate } from "~/router";
import { focus, iconButton, touchButton } from "./look";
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

function Choices({ label, children }: { label: string; children: ReactNode }) {
  const id = useId();
  return (
    <>
      <h3 className="mt-5.5 mb-2 font-semibold text-app-sm phone:mt-6 phone:text-sm" id={id}>
        {label}
      </h3>
      <div aria-labelledby={id} className="flex flex-wrap gap-1.5" role="group">
        {children}
      </div>
    </>
  );
}

interface Props {
  open: boolean;
  onClose: () => void;
  projects: FrameData["projects"];
  phone: boolean;
  // over has it cover the right of the page, and not take that room from it.
  over: boolean;
}

// Idea writes one down, in a panel at the right of the page: until kamar keeps ideas of their own, a task of the backlog
// that waits for the user to start it. What is written stays while it is closed.
export function Idea({ open, onClose, projects, phone, over }: Props) {
  const shown = useStored(projectKey);
  const [text, setText] = useState("");
  const [picked, setPicked] = useState("");
  const [repoPicked, setRepo] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const field = useRef<HTMLTextAreaElement>(null);
  const close = useRef(onClose);
  close.current = onClose;
  const project = projects.find((p) => p.name === (picked || shown)) || projects[0];
  const repo = project?.repos.includes(repoPicked) ? repoPicked : project?.repos[0];

  useEffect(() => {
    if (!open) return;
    const from = document.activeElement;
    field.current?.focus();
    const key = (e: KeyboardEvent) => {
      // What is open over the panel closes first.
      if (e.key !== "Escape" || e.defaultPrevented || document.querySelector('[role="dialog"], [role="menu"], [data-pop]')) return;
      e.preventDefault();
      e.stopPropagation();
      close.current();
    };
    window.addEventListener("keydown", key, true);
    return () => {
      window.removeEventListener("keydown", key, true);
      if (from instanceof HTMLElement && document.activeElement === document.body) from.focus();
    };
  }, [open]);

  async function save() {
    if (!text.trim() || !repo || busy) return;
    setBusy(true);
    setError("");
    try {
      const { id } = await api<{ id: string }>("/tasks", { repo, task: text.trim(), start: false, start_mode: "manual" });
      setText("");
      setPicked("");
      onClose();
      toast(t("frame.ideaSaved"), { sub: text.trim().split("\n")[0], open: () => navigate(workAddress(id)) });
      changed();
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  }

  if (!open) return null;
  return (
    <aside
      aria-label={t("frame.idea")}
      className={cn(
        "flex flex-col bg-app-bg text-app text-app-fg",
        phone ? "fixed inset-0 z-40" : "w-app-aside shrink-0 border-app-line border-s",
        over && !phone && "absolute inset-y-0 end-0 z-30 shadow-app-pop",
      )}
      data-panel="idea"
    >
      <header className={cn("flex shrink-0 items-center", phone ? "h-app-top-phone px-1" : "h-app-top gap-0.5 ps-5 pe-2.5")}>
        {phone && (
          <button aria-label={t("common.back")} className={cn(touchButton, focus)} onClick={onClose} type="button">
            <ChevronLeft />
          </button>
        )}
        <h2 className="min-w-0 flex-1 truncate font-medium text-app-mut phone:text-sm">{t("frame.idea")}</h2>
        {!phone && (
          <button aria-label={t("common.close")} className={cn(iconButton, focus)} onClick={onClose} title={t("common.close") + "  Esc"} type="button">
            <X />
          </button>
        )}
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto px-5 pt-2.5 pb-2.5 phone:px-4 phone:pt-2 phone:pb-6.5">
        <textarea
          aria-label={t("frame.idea")}
          className={cn(
            "block w-full resize-none rounded-lg border border-app-line bg-app-card px-2.75 py-2 outline-none placeholder:text-app-mut focus:border-app-mut",
            phone && "text-base",
          )}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void save();
          }}
          placeholder={t("frame.ideaHint")}
          ref={field}
          rows={5}
          value={text}
        />
        {!project && <p className="mt-3 text-app-mut">{t("frame.ideaNoRepos")}</p>}
        {projects.length > 1 && (
          <Choices label={t("frame.ideaWhere")}>
            {projects.map((p, i) => (
              <Choice key={p.name} on={p === project} onClick={() => setPicked(p.name)} phone={phone}>
                <ProjectMark at={i} name={p.name} />
                <span className="truncate">{p.name}</span>
              </Choice>
            ))}
          </Choices>
        )}
        {project && project.repos.length > 1 && (
          <Choices label={t("frame.ideaRepo")}>
            {project.repos.map((r) => (
              <Choice key={r} on={r === repo} onClick={() => setRepo(r)} phone={phone}>
                <span className="truncate">{r}</span>
              </Choice>
            ))}
          </Choices>
        )}
        {error && (
          <p className="mt-3 wrap-anywhere text-app-red" role="alert">
            {t("frame.ideaFailed", { why: error })}
          </p>
        )}
      </div>
      <footer className="flex shrink-0 border-app-line border-t px-5 py-2.75 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))]">
        <button
          className={cn(
            "flex-1 cursor-pointer rounded-app-row bg-app-primary px-3 font-medium text-app-primary-fg hover:opacity-88 disabled:cursor-default disabled:opacity-42",
            phone ? "h-app-touch text-app-touch" : "h-8",
            focus,
          )}
          disabled={!text.trim() || !repo || busy}
          onClick={() => void save()}
          type="button"
        >
          {t("frame.ideaSave")}
        </button>
      </footer>
    </aside>
  );
}
