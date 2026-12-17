import { FileQuestion, MessageCircle, PanelLeft, PlugZap, Settings, Smartphone, SquarePen, WifiOff } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { AppSidebar } from "./components/AppSidebar";
import { stateText } from "./components/ChatList";
import { CommandPalette } from "./components/CommandPalette";
import { Button } from "./components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "./components/ui/empty";
import { TooltipProvider } from "./components/ui/tooltip";
import { api, ApiError, startLive, useConnected } from "./data/api";
import type { Chat } from "./data/types";
import { useSidebar } from "./data/useSidebar";
import { t } from "./i18n";
import { useShortcuts } from "./lib/keyboard";
import { cn } from "./lib/utils";
import { Soon } from "./pages/Soon";
import { ThemeChoice } from "./pages/ThemeChoice";
import { link, navigate, usePath } from "./router";
import { sections } from "./sections";

function Page({ path, chats }: { path: string; chats: Chat[] }) {
  const section = sections.find((s) => s.to === path);
  if (section) return <Soon icon={section.icon} text={t(`soon.${section.name}`)} title={t(`nav.${section.name}`)} today={section.today} />;
  if (path === "/chat") return <Soon icon={SquarePen} text={t("soon.newChat")} title={t("nav.newChat")} today="/chat" />;
  if (path === "/settings")
    return (
      <Soon icon={Settings} text={t("soon.settings")} title={t("nav.settings")} today="/settings">
        <ThemeChoice />
      </Soon>
    );
  const id = /^\/chat\/([^/]+)$/.exec(path)?.[1];
  if (id) {
    const chat = chats.find((c) => encodeURIComponent(c.id) === id);
    const says = chat && stateText(chat);
    return (
      <Soon icon={MessageCircle} text={t("soon.chat")} title={chat?.title || t("chats.untitled")} today={"/chat/" + id}>
        {says && <span className="text-muted-foreground text-xs">{says}</span>}
      </Soon>
    );
  }
  return (
    <Message icon={FileQuestion} text={t("page.notFoundText")} title={t("page.notFound")}>
      <Button render={<a {...link("/")} />} variant="outline">
        {t("page.home")}
      </Button>
    </Message>
  );
}

function Message({ icon: Icon, title, text, children }: { icon: typeof Settings; title: string; text: string; children: React.ReactNode }) {
  return (
    <Empty className="h-full">
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <Icon />
        </EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        <EmptyDescription>{text}</EmptyDescription>
      </EmptyHeader>
      <EmptyContent>{children}</EmptyContent>
    </Empty>
  );
}

function Shell() {
  const path = usePath();
  const sidebar = useSidebar();
  const connected = useConnected();
  const [searching, setSearching] = useState(false);
  // On a narrow screen the sidebar opens over the page.
  const [shown, setShown] = useState(false);
  useEffect(() => setShown(false), [path]);

  useShortcuts([
    { keys: "mod+k", run: () => setSearching((s) => !s), everywhere: true },
    { keys: "/", run: () => setSearching(true) },
    { keys: "c", run: () => navigate("/chat") },
    { keys: "g c", run: () => navigate("/chat") },
    { keys: "mod+,", run: () => navigate("/settings"), everywhere: true },
    { keys: "escape", run: () => setShown(false) },
    ...sections.map((s) => ({ keys: "g " + s.jump, run: () => navigate(s.to) })),
  ]);

  const waiting = sidebar.counts.now || 0;
  useEffect(() => {
    document.title = waiting > 0 ? `(${waiting}) Kamar` : "Kamar";
  }, [waiting]);

  return (
    <div className="flex h-full overflow-hidden">
      {shown && <div aria-hidden="true" className="dialog-backdrop fixed inset-0 z-30 md:hidden" onClick={() => setShown(false)} />}
      <AppSidebar
        className={cn("max-md:fixed max-md:inset-y-0 max-md:start-0 max-md:z-40 max-md:shadow-xl", !shown && "max-md:hidden")}
        onSearch={() => {
          setShown(false);
          setSearching(true);
        }}
        path={path}
        sidebar={sidebar}
      />
      <main className="flex min-w-0 flex-1 flex-col overflow-y-auto">
        <div className="flex h-12 shrink-0 items-center px-3 md:hidden">
          <Button aria-controls="sidebar" aria-expanded={shown} aria-label={t("nav.open")} onClick={() => setShown(true)} size="icon-sm" variant="ghost-muted">
            <PanelLeft />
          </Button>
        </div>
        {!connected && (
          <p className="flex shrink-0 items-center justify-center gap-2 border-b bg-warning/10 px-4 py-2 text-warning-foreground text-xs" role="status">
            <WifiOff className="size-3.5 shrink-0" />
            {t("live.off")}
          </p>
        )}
        <Page chats={sidebar.chats.data || []} path={path} />
      </main>
      <CommandPalette chats={sidebar.chats.data || []} onOpenChange={setSearching} open={searching} />
    </div>
  );
}

export function App() {
  const [state, setState] = useState<"checking" | "paired" | "unpaired" | "unreachable">("checking");
  const check = useCallback(() => {
    api("/me")
      .then(() => {
        startLive();
        setState("paired");
      })
      .catch((e) => setState(e instanceof ApiError && e.status === 401 ? "unpaired" : "unreachable"));
  }, []);
  useEffect(check, [check]);

  if (state === "checking") return null;
  if (state === "unpaired")
    return (
      <Message icon={Smartphone} text={t("gate.unpaired")} title={t("gate.unpairedTitle")}>
        <Button render={<a href="/" />}>{t("gate.pair")}</Button>
      </Message>
    );
  if (state === "unreachable")
    return (
      <Message icon={PlugZap} text={t("gate.unreachable")} title={t("gate.unreachableTitle")}>
        <Button onClick={check}>{t("gate.retry")}</Button>
      </Message>
    );
  return (
    <TooltipProvider delay={500}>
      <Shell />
    </TooltipProvider>
  );
}
