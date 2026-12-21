import { ChevronRight, ListFilter, Pin } from "lucide-react";
import { toolName } from "~/chat/thread";
import { useEffect, useState } from "react";
import { useData } from "~/data/api";
import type { Loaded } from "~/data/live";
import { byProject, pinnedAndRecent, projectOf, stateOf, type ChatState } from "~/data/sidebar";
import type { Chat, Repo } from "~/data/types";
import { ago, t } from "~/i18n";
import { besideKey, chatsFoldedKey, chatsViewKey, names, store, useStored } from "~/lib/stored";
import { usePhone } from "~/work/phone";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { besideOf, dragChat } from "./Beside";
import { archivedPath, ChatItems, useUnread } from "./ChatMenu";
import { Button } from "./ui/button";
import { contextMenu } from "./work/ContextMenu";
import { Collapsible, CollapsiblePanel, CollapsibleTrigger } from "./ui/collapsible";
import { Menu, MenuPopup, MenuRadioGroup, MenuRadioItem, MenuTrigger } from "./ui/menu";
import { sidebarRow, SidebarLabel } from "./ui/sidebar";
import { Skeleton } from "./ui/skeleton";
import { Hint } from "./ui/tooltip";

function useNow(every = 60_000): number {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), every);
    return () => window.clearInterval(timer);
  }, [every]);
  return now;
}

export function stateText(chat: Chat): string {
  const state = stateOf(chat);
  if (state === "running" && chat.tool) return t("chat.runningTool", { tool: toolName(chat.tool) });
  return state ? t(`chat.${state}`) : "";
}

// StateDot is how a chat stands at a glance: a beating dot while it runs, a full one while it waits for the user and
// an empty one while it is quiet.
export function StateDot({ state, className }: { state: ChatState; className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "size-2 shrink-0 rounded-full",
        state === "running" && "bg-info motion-safe:animate-status-pulse",
        state === "waits" && "bg-warning",
        state === "quiet" && "border border-sidebar-muted-foreground/60",
        className,
      )}
      data-state={state}
    />
  );
}

// Shown is what every row needs of the list: the page open, the time, and whether kamar tells how the chats stand, for
// the names to line up.
interface Shown {
  path: string;
  now: number;
  states: boolean;
  unread: (chat: Chat) => boolean;
  archived?: boolean;
}

function ChatRow({ chat, path, now, states, pin, unread, archived }: { chat: Chat; pin?: boolean } & Shown) {
  const state = stateOf(chat);
  const to = "/chat/" + encodeURIComponent(chat.id);
  const title = chat.title || t("chats.untitled");
  const says = stateText(chat);
  const fresh = !archived && unread(chat);
  return (
    <a
      aria-current={path === to ? "page" : undefined}
      className={sidebarRow({ tone: "chat" })}
      data-chat={chat.id}
      data-unread={fresh || undefined}
      title={[title, says].filter(Boolean).join(" · ")}
      {...link(to)}
      {...dragChat(chat.id)}
      {...contextMenu((close) => <ChatItems archived={archived} chat={chat} close={close} unread={fresh} />)}
    >
      {states && <span className="flex w-4 shrink-0 justify-center">{state && <StateDot state={state} />}</span>}
      <span className={cn("min-w-0 flex-1 truncate", fresh && "font-semibold text-sidebar-foreground")}>{title}</span>
      {says && <span className="sr-only">{says}</span>}
      {fresh && <span className="size-1.5 shrink-0 rounded-full bg-info" role="img" aria-label={t("chats.unread")} />}
      {pin && chat.pinned && <Pin aria-label={t("chats.pinned")} className="size-3 text-sidebar-muted-foreground" />}
      {state === "waits" ? (
        <span aria-hidden="true" className="shrink-0 font-medium text-2xs text-warning-foreground">
          {t("chat.waitsShort")}
        </span>
      ) : (
        <span className="shrink-0 text-2xs text-sidebar-muted-foreground tabular-nums">{ago(chat.updated, now)}</span>
      )}
    </a>
  );
}

// ProjectChats is a project's chats under a heading that folds them, and remembers it.
function ProjectChats({ project, chats, ...shown }: { project: string; chats: Chat[] } & Shown) {
  const folded = names(useStored(chatsFoldedKey));
  const open = !folded.includes(project);
  const waits = chats.filter((c) => stateOf(c) === "waits").length;
  return (
    <Collapsible
      data-project={project}
      onOpenChange={(show) => store(chatsFoldedKey, JSON.stringify(show ? folded.filter((p) => p !== project) : [...folded, project]))}
      open={open}
    >
      <CollapsibleTrigger className={cn(sidebarRow(), "group h-7 gap-1.5 text-xs")}>
        <ChevronRight className="size-3.5 transition-transform group-data-panel-open:rotate-90 motion-reduce:transition-none" />
        <span className="min-w-0 truncate">{project || t("chats.noProject")}</span>
        <span className="font-normal tabular-nums opacity-70">{chats.length}</span>
        {!open && waits > 0 && <StateDot className="ms-auto" state="waits" />}
      </CollapsibleTrigger>
      <CollapsiblePanel>
        <div className="flex flex-col gap-px pb-2">
          {chats.map((c) => (
            <ChatRow chat={c} key={c.id} pin {...shown} />
          ))}
        </div>
      </CollapsiblePanel>
    </Collapsible>
  );
}

function Group({ label, chats, ...shown }: { label: string; chats: Chat[] } & Shown) {
  return (
    <section aria-label={label} className="flex flex-col gap-px pb-2">
      <SidebarLabel>{label}</SidebarLabel>
      {chats.map((c) => (
        <ChatRow chat={c} key={c.id} {...shown} />
      ))}
    </section>
  );
}

// ChatList is the user's conversations, in the view they choose on this device: the pinned and then the others by
// date, or a group per project.
export function ChatList({ chats: recent, repos, project, path }: { chats: Loaded<Chat[]>; repos: Repo[]; project: string; path: string }) {
  const view = useStored(chatsViewKey);
  const archived = view === "archived";
  const grouped = view === "project";
  const now = useNow();
  const kept = useData<Chat[]>(archived ? archivedPath : null);
  const chats = archived ? kept : recent;
  const beside = besideOf(useStored(besideKey), path, usePhone());
  const open = [path.startsWith("/chat/") ? decodeURIComponent(path.slice("/chat/".length)) : "", beside].filter(Boolean);
  const unread = useUnread(recent.data, open);
  const listed = (chats.data || []).filter((c) => !project || projectOf(repos, c.repo) === project);
  const shown: Shown = { path, now, states: !archived && listed.some(stateOf), unread, archived };

  let list;
  if (!chats.data)
    list = chats.error ? (
      <p className="px-2.5 py-1 text-sidebar-muted-foreground text-xs">{t("chats.failed", { why: chats.error })}</p>
    ) : (
      <div aria-hidden="true" className="flex flex-col gap-3 px-2.5 py-2">
        {["w-4/5", "w-3/5", "w-2/3"].map((w) => (
          <Skeleton className={cn("h-3", w)} key={w} />
        ))}
      </div>
    );
  else if (!listed.length)
    list = <p className="px-2.5 py-1 text-sidebar-muted-foreground text-xs">{archived ? t("chats.noneArchived") : project ? t("chats.noneIn", { project }) : t("chats.none")}</p>;
  else if (archived) list = <Group chats={listed} label={t("chats.archivedView")} {...shown} />;
  else if (grouped) list = byProject(listed, repos).map((g) => <ProjectChats key={g.project} {...g} {...shown} />);
  else {
    const { pinned, days } = pinnedAndRecent(listed, new Date(now));
    list = (
      <>
        {pinned.length > 0 && <Group chats={pinned} label={t("chats.pinned")} {...shown} />}
        {days.map((d) => (
          <Group chats={d.chats} key={d.day} label={t(`chats.${d.day}`)} {...shown} />
        ))}
      </>
    );
  }

  return (
    <div className="flex flex-col" data-view={archived ? "archived" : grouped ? "project" : "recent"}>
      <div className="sticky top-0 z-10 flex h-8 items-center justify-between bg-sidebar ps-2.5">
        <h2 className="font-semibold text-sidebar-foreground text-xs">{t("chats.title")}</h2>
        <Menu>
          <Hint label={t("chats.view")}>
            <MenuTrigger aria-label={t("chats.view")} render={<Button size="icon-xs" variant="ghost-muted" />}>
              <ListFilter />
            </MenuTrigger>
          </Hint>
          <MenuPopup align="end">
            <MenuRadioGroup onValueChange={(view: string) => store(chatsViewKey, view)} value={archived ? "archived" : grouped ? "project" : "recent"}>
              <MenuRadioItem value="recent">{t("chats.recent")}</MenuRadioItem>
              <MenuRadioItem value="project">{t("chats.byProject")}</MenuRadioItem>
              <MenuRadioItem value="archived">{t("chats.archivedView")}</MenuRadioItem>
            </MenuRadioGroup>
          </MenuPopup>
        </Menu>
      </div>
      {list}
    </div>
  );
}
