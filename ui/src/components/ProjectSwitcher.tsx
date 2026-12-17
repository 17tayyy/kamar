import { ChevronsUpDown, Layers } from "lucide-react";
import { useEffect } from "react";
import { often, useLive } from "~/data/api";
import { projectsOf } from "~/data/sidebar";
import type { Status } from "~/data/types";
import { t } from "~/i18n";
import { projectKey, store, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { Menu, MenuGroup, MenuGroupLabel, MenuPopup, MenuRadioGroup, MenuRadioItem, MenuTrigger } from "./ui/menu";
import { sidebarRow } from "./ui/sidebar";

function Mark({ project, className }: { project: string; className?: string }) {
  return (
    <span className={cn("flex size-5 shrink-0 items-center justify-center rounded-md bg-foreground/8 font-semibold text-2xs text-foreground", className)}>
      {project ? project[0].toUpperCase() : <Layers className="size-3" />}
    </span>
  );
}

// ProjectSwitcher heads the sidebar: the project the whole app shows, or all of them, which it picks when there is
// more than one.
export function ProjectSwitcher() {
  const project = useStored(projectKey);
  const { data: status } = useLive<Status>("/status", often);
  const projects = projectsOf(status?.repos || []);
  const gone = !!status && !!project && !projects.includes(project);
  useEffect(() => {
    if (gone) store(projectKey, "");
  }, [gone]);

  const brand = <img alt="" className="size-5 shrink-0" src={import.meta.env.BASE_URL + "icon.svg"} />;
  if (projects.length < 2)
    return (
      <div className="flex h-9 items-center gap-2 px-2.5 font-semibold text-sidebar-foreground text-sm">
        {brand}
        <span className="truncate">{projects[0] || "Kamar"}</span>
      </div>
    );
  return (
    <Menu>
      <MenuTrigger aria-label={t("project.choose")} className={cn(sidebarRow(), "h-9 font-semibold text-sidebar-foreground")}>
        {project ? <Mark project={project} /> : brand}
        <span className="min-w-0 flex-1 truncate">{project || t("project.all")}</span>
        <ChevronsUpDown className="size-3.5 text-sidebar-muted-foreground" />
      </MenuTrigger>
      <MenuPopup className="w-(--anchor-width)">
        <MenuGroup>
          <MenuGroupLabel>{t("project.choose")}</MenuGroupLabel>
          <MenuRadioGroup onValueChange={(p: string) => store(projectKey, p)} value={project}>
            {["", ...projects].map((p) => (
              <MenuRadioItem key={p} value={p}>
                <Mark project={p} />
                <span className="truncate">{p || t("project.all")}</span>
              </MenuRadioItem>
            ))}
          </MenuRadioGroup>
        </MenuGroup>
      </MenuPopup>
    </Menu>
  );
}
