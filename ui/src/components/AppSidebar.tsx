import { Search, SquarePen } from "lucide-react";
import type { ReactNode } from "react";
import type { Sidebar } from "~/data/useSidebar";
import { t } from "~/i18n";
import { keyLabels } from "~/lib/shortcuts";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { sections } from "~/sections";
import { ChatList } from "./ChatList";
import { ProjectSwitcher } from "./ProjectSwitcher";
import { SidebarFoot } from "./SidebarFoot";
import { Starts } from "./Starts";
import { Kbd } from "./ui/kbd";
import { ScrollArea } from "./ui/scroll-area";
import { sidebarRow } from "./ui/sidebar";
import { Hint } from "./ui/tooltip";

function Keys({ keys }: { keys: string }): ReactNode {
  return (
    <span aria-hidden="true" className="flex gap-0.5 pointer-coarse:hidden">
      {keyLabels(keys).map((k) => (
        <Kbd className="h-4.5 min-w-4.5 text-2xs" key={k}>
          {k}
        </Kbd>
      ))}
    </span>
  );
}

// AppSidebar is the whole of kamar on one side: the project, search and a new conversation on top, the sections with
// what each has for the user, the conversations, and at its foot the computers, the plan and the settings. onFollow is
// told of every link followed, also one to the page already open.
export function AppSidebar({ sidebar, path, onSearch, onFollow, className }: { sidebar: Sidebar; path: string; onSearch: () => void; onFollow: () => void; className?: string }) {
  return (
    <nav
      aria-label="Kamar"
      className={cn("flex h-full w-66 shrink-0 flex-col border-sidebar-border border-e bg-sidebar text-sidebar-foreground", className)}
      id="sidebar"
      onClick={(e) => (e.target as Element).closest("a") && onFollow()}
    >
      <div className="flex shrink-0 flex-col gap-px px-2 pt-2 pb-3">
        <ProjectSwitcher />
        <button className={cn(sidebarRow(), "mt-1")} onClick={onSearch} type="button">
          <Search />
          <span className="flex-1 truncate">{t("nav.search")}</span>
          <Keys keys="mod+k" />
        </button>
        <a aria-current={path === "/chat" ? "page" : undefined} className={sidebarRow()} {...link("/chat")}>
          <SquarePen />
          <span className="flex-1 truncate">{t("nav.newChat")}</span>
          <Keys keys="c" />
        </a>
      </div>
      <ScrollArea className="flex-1">
        <div className="flex flex-col gap-px px-2 pb-4">
          {sections.map((s) => {
            const n = sidebar.counts[s.name] || 0;
            const says = n > 0 ? t(`count.${s.name}`, { n }) : "";
            return (
              <Hint key={s.name} keys={keyLabels("g " + s.jump)} label={says || t(`nav.${s.name}`)} side="right">
                <a aria-current={path === s.to ? "page" : undefined} className={sidebarRow()} data-section={s.name} {...link(s.to)}>
                  <s.icon />
                  <span className="flex-1 truncate">{t(`nav.${s.name}`)}</span>
                  {n > 0 && (
                    <span
                      className={cn(
                        "min-w-5 rounded-full px-1.5 text-center text-2xs leading-4.5 tabular-nums",
                        s.name === "now" ? "bg-warning/15 font-semibold text-warning-foreground" : "font-medium",
                      )}
                    >
                      <span aria-hidden="true">{n}</span>
                      <span className="sr-only">{says}</span>
                    </span>
                  )}
                </a>
              </Hint>
            );
          })}
        </div>
        <div className="px-2">
          <Starts path={path} />
          <ChatList chats={sidebar.chats} path={path} project={sidebar.project} repos={sidebar.repos} />
        </div>
      </ScrollArea>
      <SidebarFoot chatPlans={sidebar.chatPlans} computers={sidebar.computers} path={path} plan={sidebar.plan} />
    </nav>
  );
}
