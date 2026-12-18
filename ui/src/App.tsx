import { PanelLeft, PlugZap, WifiOff } from "lucide-react";
import { lazy, Suspense, useCallback, useEffect, useState } from "react";
import { AppSidebar } from "./components/AppSidebar";
import { CommandPalette } from "./components/CommandPalette";
import { StartsFailed } from "./components/Starts";
import { Toaster } from "./components/Toast";
import { Button } from "./components/ui/button";
import { TooltipProvider } from "./components/ui/tooltip";
import { ContextMenuHost } from "./components/work/ContextMenu";
import { NewTask, openNewTask } from "./components/work/NewTask";
import { setPaused } from "./components/work/Queue";
import { StartPanel } from "./components/work/StartPanel";
import { MoveTask } from "./components/work/MoveTask";
import { StopTask } from "./components/work/StopTask";
import { isStart } from "./chat/starts";
import { api, ApiError, often, startLive, useConnected, useEvents, useLive } from "./data/api";
import type { Loaded } from "./data/live";
import type { Chat, Repo } from "./data/types";
import type { Status } from "./data/work";
import { useSidebar } from "./data/useSidebar";
import { t } from "./i18n";
import { useEscape } from "~/lib/escape";
import { startDesktop, startTray, trayAsked } from "./lib/desktop";
import { useShortcuts } from "./lib/keyboard";
import { Split } from "./components/Beside";
import { cn } from "./lib/utils";
import { GuardsPage } from "./pages/GuardsPage";
import { NowPage } from "./pages/NowPage";
import { PagesPage, PageWhole } from "./pages/PagesPage";
import { ChatPages } from "./components/pages/ChatPages";
import { PairPage } from "./pages/PairPage";
import { PullPage } from "./pages/PullPage";
import { PullsPage } from "./pages/PullsPage";
import { ReviewPage } from "./pages/ReviewPage";
import { SchedulesPage } from "./pages/SchedulesPage";
import { SettingsPage } from "./pages/SettingsPage";
import { TaskPage } from "./pages/TaskPage";
import { TasksPage } from "./pages/TasksPage";
import { Message, NotFound } from "./pages/Message";
import { notice, startNotices, type Notice } from "./notifications";
import { moved, navigate, useAddress, usePath } from "./router";
import { takeAgentEvent, type AgentEvent } from "./work/agents";
import { reviewPath } from "./work/review";
import { sections } from "./sections";

// The editor and the markdown of a conversation come apart from the rest of the app.
const ChatPage = lazy(() => import("./pages/ChatPage").then((m) => ({ default: m.ChatPage })));
const NewChat = lazy(() => import("./pages/NewChat").then((m) => ({ default: m.NewChat })));

function Page({ path, chats, repos }: { path: string; chats: Loaded<Chat[]>; repos: Repo[] }) {
  const task = /^\/tasks\/([^/]+)$/.exec(path)?.[1];
  if (task) return <TaskPage id={task} key={task} />;
  const pull = /^\/pulls\/([^/]+\/[^/]+)\/(\d+)$/.exec(path);
  if (pull) return <PullPage key={path} number={pull[2]} repo={pull[1]} />;
  if (path === "/") return <NowPage />;
  if (path === reviewPath) return <ReviewPage />;
  if (path === "/pulls") return <PullsPage />;
  if (path === "/pages") return <PagesPage />;
  const page = /^\/pages\/([^/]+)$/.exec(path)?.[1];
  if (page) return <PageWhole id={page} key={page} />;
  if (path === "/tasks") return <TasksPage />;
  if (path === "/schedules") return <SchedulesPage />;
  if (path === "/guards") return <GuardsPage />;
  if (path === "/chat") return <NewChat repos={repos} />;
  const settings = /^\/settings(?:\/([^/]+)(?:\/([^/]+)(?:\/([^/]+))?)?)?$/.exec(path);
  if (settings) return <SettingsPage page={settings[1]} repo={settings[2] && decodeURIComponent(settings[2])} tab={settings[3]} />;
  const chat = /^\/chat\/([^/]+)$/.exec(path)?.[1];
  if (chat && isStart(chat)) return <NewChat id={chat} key={chat} repos={repos} />;
  return chat ? (
    <div className="relative flex min-h-0 min-w-0 flex-1">
      <div className="flex min-w-0 flex-1">
        <ChatPage chats={chats} id={chat} />
      </div>
      <ChatPages chat={chat} key={chat} />
    </div>
  ) : (
    <NotFound />
  );
}

function Shell() {
  const path = usePath();
  const sidebar = useSidebar();
  const connected = useConnected();
  const address = useAddress();
  useEvents((e) => (e.type === "notify" ? notice(e.data as Notice, path) : takeAgentEvent(e as AgentEvent)));
  useEffect(startNotices, []);
  useEffect(startDesktop, []);
  // The desktop app's tray reaches the page through these, and opens its window with ?tray= when it had none.
  const paused = !!useLive<Status>("/status", often).data?.queue_paused_since;
  useEffect(() => startTray({ newTask: openNewTask, togglePause: () => void setPaused(!paused) }), [paused]);
  useEffect(() => {
    if (trayAsked() === "newTask") openNewTask();
  }, []);
  // A page opened by its address in the web at /, as that of a notification or an old link.
  useEffect(() => {
    if (moved(address) !== address) navigate(address, true);
  }, [address]);
  const [searching, setSearching] = useState(false);
  // On a narrow screen the sidebar opens over the page.
  const [shown, setShown] = useState(false);

  useShortcuts([
    { keys: "mod+k", run: () => setSearching((s) => !s), everywhere: true },
    { keys: "/", run: () => setSearching(true) },
    { keys: "c", run: () => navigate("/chat") },
    { keys: "g c", run: () => navigate("/chat") },
    { keys: "mod+,", run: () => navigate("/settings"), everywhere: true },
    ...sections.map((s) => ({ keys: "g " + s.jump, run: () => navigate(s.to) })),
  ]);

  // Not a shortcut, which would keep the key from what the page has open.
  useEscape(() => setShown(false));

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
      <main className="flex min-w-0 flex-1 flex-col overflow-hidden text-sm">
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
        <Split
          chat={(id) => (
            <Suspense>
              <ChatPage beside chats={sidebar.chats} id={encodeURIComponent(id)} key={id} />
            </Suspense>
          )}
          page={
            <Suspense>
              <Page chats={sidebar.chats} path={path} repos={sidebar.repos} />
            </Suspense>
          }
          path={path}
        />
      </main>
      <NewTask repos={sidebar.repos.map((r) => r.repo)} />
      <StopTask />
      <MoveTask />
      <StartPanel />
      <ContextMenuHost />
      <Toaster />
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
  if (state === "unpaired") return <PairPage onPaired={check} />;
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
