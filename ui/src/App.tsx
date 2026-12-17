import { PanelLeft, PlugZap, Settings, Smartphone, WifiOff } from "lucide-react";
import { lazy, Suspense, useCallback, useEffect, useState } from "react";
import { AppSidebar } from "./components/AppSidebar";
import { CommandPalette } from "./components/CommandPalette";
import { StartsFailed } from "./components/Starts";
import { Button } from "./components/ui/button";
import { TooltipProvider } from "./components/ui/tooltip";
import { isStart } from "./chat/starts";
import { api, ApiError, startLive, useConnected } from "./data/api";
import type { Loaded } from "./data/live";
import type { Chat, Repo } from "./data/types";
import { useSidebar } from "./data/useSidebar";
import { t } from "./i18n";
import { useShortcuts } from "./lib/keyboard";
import { cn } from "./lib/utils";
import { Message, NotFound } from "./pages/Message";
import { Soon } from "./pages/Soon";
import { ThemeChoice } from "./pages/ThemeChoice";
import { navigate, usePath } from "./router";
import { sections } from "./sections";

// The editor and the markdown of a conversation come apart from the rest of the app.
const ChatPage = lazy(() => import("./pages/ChatPage").then((m) => ({ default: m.ChatPage })));
const NewChat = lazy(() => import("./pages/NewChat").then((m) => ({ default: m.NewChat })));

function Page({ path, chats, repos }: { path: string; chats: Loaded<Chat[]>; repos: Repo[] }) {
  const section = sections.find((s) => s.to === path);
  if (section) return <Soon icon={section.icon} text={t(`soon.${section.name}`)} title={t(`nav.${section.name}`)} today={section.today} />;
  if (path === "/chat") return <NewChat repos={repos} />;
  if (path === "/settings")
    return (
      <Soon icon={Settings} text={t("soon.settings")} title={t("nav.settings")} today="/settings">
        <ThemeChoice />
      </Soon>
    );
  const chat = /^\/chat\/([^/]+)$/.exec(path)?.[1];
  if (chat && isStart(chat)) return <NewChat id={chat} key={chat} repos={repos} />;
  return chat ? <ChatPage chats={chats} id={chat} /> : <NotFound />;
}

function Shell() {
  const path = usePath();
  const sidebar = useSidebar();
  const connected = useConnected();
  const [searching, setSearching] = useState(false);
  // On a narrow screen the sidebar opens over the page.
  const [shown, setShown] = useState(false);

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
        onFollow={() => setShown(false)}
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
        <StartsFailed path={path} />
        <Suspense>
          <Page chats={sidebar.chats} path={path} repos={sidebar.repos} />
        </Suspense>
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
