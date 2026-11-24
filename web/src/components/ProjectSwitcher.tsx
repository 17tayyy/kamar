import { Check, ChevronsUpDown, Layers } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useData, type Status } from "../api";
import { t, tn } from "../i18n";
import { setProject, useProject } from "../project";

// ProjectSwitcher heads the sidebar: Kamar's mark and the project the whole app shows, or all of them, which it picks
// when there is more than one. Compact, in the rail, it shows only the mark.
export function ProjectSwitcher({ compact }: { compact?: boolean }) {
  const project = useProject();
  const { data: all } = useData<Status>("/status");
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const counts = new Map<string, number>();
  for (const r of all?.repos || []) {
    const p = r.project || r.repo;
    counts.set(p, (counts.get(p) || 0) + 1);
  }
  const projects = [...counts.keys()];

  useEffect(() => {
    if (all && project && !counts.has(project)) setProject("");
  }, [all, project]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    window.addEventListener("mousedown", close);
    window.addEventListener("keydown", esc);
    return () => {
      window.removeEventListener("mousedown", close);
      window.removeEventListener("keydown", esc);
    };
  }, [open]);

  const several = projects.length > 1;
  const choose = (p: string) => {
    setProject(p);
    setOpen(false);
  };
  return (
    <div className={"project-switch" + (compact ? " compact" : "")} ref={box}>
      <button
        className={"project-btn head" + (open ? " on" : "") + (several ? "" : " still")}
        onClick={() => several && setOpen(!open)}
        title={compact ? project || (several ? t("project.all") : "Kamar") : undefined}
        aria-haspopup={several ? "listbox" : undefined}
        aria-expanded={several ? open : undefined}
      >
        {project ? <span className="project-mark">{project[0].toUpperCase()}</span> : <img className="project-mark brand" src="/icon.svg" alt="" />}
        {!compact && <span className="name">{project || (several ? t("project.all") : "Kamar")}</span>}
        {several && !compact && <ChevronsUpDown size={13} className="faint" />}
      </button>
      {open && (
        <div className="project-menu" role="listbox">
          <button className={"project-item" + (!project ? " on" : "")} onClick={() => choose("")}>
            <span className="project-mark">
              <Layers size={12} />
            </span>
            <span className="name">{t("project.all")}</span>
            {!project && <Check size={14} />}
          </button>
          <div className="project-sep" />
          {projects.map((p) => (
            <button key={p} className={"project-item" + (p === project ? " on" : "")} onClick={() => choose(p)}>
              <span className="project-mark">{p[0].toUpperCase()}</span>
              <span className="name">{p}</span>
              <span className="n">{tn("project.repos", counts.get(p) || 0)}</span>
              {p === project && <Check size={14} />}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
