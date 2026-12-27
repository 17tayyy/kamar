import { PanelLeft, PlugZap, WifiOff } from "lucide-react";
import { Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { AppSidebar } from "./components/AppSidebar";
import { CommandPalette } from "./components/CommandPalette";
import { PageBoundary } from "./components/PageBoundary";
import { Lost } from "./components/Lost";
import { StartsFailed } from "./components/Starts";
import { Toaster } from "./components/Toast";
import { Button } from "./components/ui/button";
import { TooltipProvider } from "./components/ui/tooltip";
import { ContextMenuHost } from "./components/work/ContextMenu";
import { NewTask } from "./components/work/NewTask";
import { StartPanel } from "./components/work/StartPanel";
import { MoveTask } from "./components/work/MoveTask";
import { StopTask } from "./components/work/StopTask";
import { api, ApiError, changed, often, startLive, useConnected, useLive, useSignedOut } from "./data/api";
import { forgetKept, kept } from "./data/kept";
import { useAround } from "./data/useAround";
import type { Status } from "./data/work";
import { useSidebar } from "./data/useSidebar";
import { t } from "./i18n";
import { useEscape } from "~/lib/escape";
import { useShortcuts } from "./lib/keyboard";
import { Split } from "./components/Beside";
import { cn } from "./lib/utils";
import { ChatPage, Page } from "./pages/Page";
import { PairPage } from "./pages/PairPage";
import { Message } from "./pages/Message";
import { brainHome } from "./data/brainPage";
import { moved, navigate, useAddress, usePath } from "./router";
import { pageOf } from "./data/whole";
import { sections } from "./sections";
import { newAppKey, useStored } from "./lib/stored";
import { NewShell } from "./app/NewShell";
import { Loading } from "./app/Loading";
import { page } from "./version";

function Shell() {
  const path = usePath();
  // A work the new app opens beside its board has a page of its own here.
  const address = useAddress();
  const page = pageOf(address) ?? (path === brainHome ? moved(address) : undefined);
  useLayoutEffect(() => {
    if (page) navigate(page, true);
  }, [page]);
  const sidebar = useSidebar();
  const connected = useConnected();
  const ended = useSignedOut();
  const { data: status } = useLive<Status>("/status", often);
  useAround(path, sidebar.counts.now || 0, status && !!status.queue_paused_since);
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
        {(!connected || ended) && (
          <p className="flex shrink-0 items-center justify-center gap-2 border-b bg-warning/10 px-4 py-2 text-warning-foreground text-xs" role="status">
            <WifiOff className="size-3.5 shrink-0" />
            <Lost />
          </p>
        )}
        <StartsFailed path={path} />
        <Split
          chat={(id) => (
            <PageBoundary at={id}>
              <Suspense>
                <ChatPage beside chats={sidebar.chats} id={encodeURIComponent(id)} key={id} />
              </Suspense>
            </PageBoundary>
          )}
          page={
            <PageBoundary at={path}>
              <Suspense>
                <Page chats={sidebar.chats} path={path} repos={sidebar.repos} />
              </Suspense>
            </PageBoundary>
          }
          path={path}
        />
      </main>
      <NewTask repos={sidebar.repos.map((r) => r.repo)} />
      <StopTask />
      <MoveTask />
      <StartPanel />
      <ContextMenuHost look={menuBefore} />
      <Toaster />
      <CommandPalette chats={sidebar.chats.data || []} onOpenChange={setSearching} open={searching} />
    </div>
  );
}

// menuBefore is the look of a menu in the app of before.
const menuBefore =
  "top-8 flex flex-col max-h-[70vh] overflow-auto p-1 bg-popover shadow-lg border dropdown-glass fixed z-[130] min-w-48 rounded-lg [&_[role=menuitem]]:flex [&_[role=menuitem]]:min-h-8 [&_[role=menuitem]]:w-full [&_[role=menuitem]]:cursor-pointer [&_[role=menuitem]]:items-center [&_[role=menuitem]]:gap-2 [&_[role=menuitem]]:rounded-sm [&_[role=menuitem]]:px-2 [&_[role=menuitem]]:text-start [&_[role=menuitem]]:text-sm [&_[role=menuitem]]:outline-none [&_[role=menuitem]:hover]:bg-accent [&_[role=menuitem]:focus-visible]:bg-accent [&_svg]:text-muted-foreground";

export function App() {
  const [state, setState] = useState<"checking" | "paired" | "unpaired" | "unreachable">("checking");
  const asking = useRef(false);
  const lost = useRef(false);
  const ended = useSignedOut();
  const check = useCallback(() => {
    // One that kamar has not answered yet is not asked for again: they would all answer together.
    if (asking.current) return;
    asking.current = true;
    api("/me")
      .then(() => {
        startLive();
        setState("paired");
        // What the page asked for while kamar did not answer waits for its pace.
        if (lost.current) changed();
        lost.current = false;
      })
      .catch((e) => {
        const unpaired = e instanceof ApiError && e.status === 401;
        if (unpaired) forgetKept();
        lost.current = !unpaired;
        setState(unpaired ? "unpaired" : "unreachable");
      })
      .finally(() => {
        asking.current = false;
      });
  }, []);
  useEffect(check, [check]);

  // With what this device kept, the new app opens at once, and kamar says meanwhile whether the device is paired.
  const isNew = useStored(newAppKey) === "on";
  const [opens] = useState(() => kept("/frame") !== undefined);
  const unreachable = state === "unreachable";
  const away = unreachable && isNew && opens;
  useEffect(() => {
    if (!unreachable) return;
    const again = window.setInterval(check, 5_000);
    return () => window.clearInterval(again);
  }, [unreachable, check]);
  if (state === "checking" && !(isNew && opens)) return isNew ? <Loading /> : null;
  if (state === "unpaired") return <PairPage onPaired={check} />;
  if (unreachable && !away)
    return (
      <Message icon={PlugZap} text={t(ended ? "gate.signedOut" : "gate.unreachable")} title={t(ended ? "gate.signedOutTitle" : "gate.unreachableTitle")}>
        <Button onClick={ended ? page.reload : check}>{t(ended ? "gate.signIn" : "gate.retry")}</Button>
      </Message>
    );
  return <TooltipProvider delay={500}>{isNew ? <NewShell away={away} /> : <Shell />}</TooltipProvider>;
}
