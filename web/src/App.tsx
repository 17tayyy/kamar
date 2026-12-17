import { WifiOff } from "lucide-react";
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { api, ApiError, startLive, useConnected, useData, useLive, type Status } from "./api";
import { notice, startNotices, type Notice } from "./notify";
import { takeAgentEvent } from "./agents";
import { NewTask } from "./components/NewTask";
import { Palette } from "./components/Palette";
import { setPaused } from "./components/Queue";
import { toast, Toaster } from "./components/Toast";
import { StopTask } from "./components/StopTask";
import { MoveTask } from "./components/MoveTask";
import { StartPanel } from "./components/StartPanel";
import { startDesktop, updateDesktop, updateWaits } from "./desktop";
import { catchUp } from "./version";
import { t } from "./i18n";
import { Wong } from "./pages/wong/Wong";
import { CerebroNav } from "./pages/wong/Shelf";
import { Agents } from "./pages/Agents";
import { Metrics } from "./pages/Metrics";
import { Inbox, useInbox } from "./pages/Inbox";
import { Pair } from "./pages/Pair";
import { Pull } from "./pages/Pull";
import { Pulls } from "./pages/Pulls";
import { Review, reviewPath } from "./pages/Review";
import { Settings } from "./pages/Settings";
import { Sidebar, Tabbar } from "./components/Sidebar";
import { sectionOf, sections } from "./sections";
import { Task } from "./pages/Task";
import { Tasks } from "./pages/Tasks";
import { link, match, navigate, usePath } from "./router";
import { ContextMenuHost } from "./components/ContextMenu";
import { moveInList, Shortcuts } from "./components/Shortcuts";
import { scoped, useProject } from "./project";
import { warmAll } from "./warm";

// The chat and its libraries load when the user first opens it.
const Chat = lazy(() => import("./pages/Chat").then((m) => ({ default: m.Chat })));
const ChatNav = lazy(() => import("./pages/Chat").then((m) => ({ default: m.ChatNav })));

// moved are the addresses of the pages that left the sidebar, and where each opens now.
function movedTo(path: string): string | undefined {
  const p = path.split("?")[0];
  if (p === "/metrics") return "/settings/performance";
  if (p === "/agents") return "/settings/agents";
  if (p === "/releases" || p.startsWith("/releases/")) return "/pulls";
  return undefined;
}

function typing(e: KeyboardEvent): boolean {
  const el = e.target as HTMLElement;
  return el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName);
}

function Shell() {
  const path = usePath();
  const connected = useConnected();
  const project = useProject();
  const { data: status } = useData<Status>(scoped("/status", project));
  const [palette, setPalette] = useState(false);
  const [adding, setAdding] = useState(false);
  const [keysHelp, setKeysHelp] = useState(false);
  const [taskText, setTaskText] = useState("");
  const [offline, setOffline] = useState(false);
  const pendingG = useRef(0);
  // The review of the inbox is part of the inbox, though on a page of its own.
  const section = match(reviewPath, path) ? "" : sectionOf(path);
  const home = path.split("?")[0] === "/" || path.split("?")[0] === "";
  // The inbox's count goes on the rail and the title wherever the user is.
  const inbox = useInbox(true);
  // backTo is where Esc in the settings goes back to: the page the user was on before them.
  const backTo = useRef("/");
  if (section !== "settings") backTo.current = path;
  useLive(takeAgentEvent);
  useLive((e) => e.type === "notify" && notice(e.data as Notice));
  useEffect(startNotices, []);
  useEffect(() => {
    const open = () => setPalette(true);
    window.addEventListener("kamar:palette", open);
    return () => window.removeEventListener("kamar:palette", open);
  }, []);
  useEffect(startDesktop, []);
  useEffect(() => {
    const timer = window.setTimeout(() => warmAll(project), 700);
    return () => window.clearTimeout(timer);
  }, [project]);
  useLive((e) => {
    if (e.type === "hello") {
      window.setTimeout(() => updateDesktop(), 3000);
      catchUp((e.data as { version?: string } | undefined)?.version);
    }
  });

  useEffect(() => {
    const timer = window.setTimeout(() => setOffline(!connected), connected ? 0 : 2500);
    return () => window.clearTimeout(timer);
  }, [connected]);

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPalette((p) => !p);
        return;
      }
      if ((e.metaKey || e.ctrlKey) && e.key === ",") {
        e.preventDefault();
        navigate("/settings");
        return;
      }
      if (typing(e) || e.metaKey || e.ctrlKey || e.altKey || palette || adding || keysHelp) return;
      if (e.key === "Escape" && location.pathname.startsWith("/settings") && !document.querySelector(".dialog, .overlay, .more-sheet")) {
        navigate(backTo.current);
        return;
      }
      const k = e.key.toLowerCase();
      if (Date.now() - pendingG.current < 900) {
        pendingG.current = 0;
        const to = sections.find((n) => n.jump === k);
        if (to) navigate(to.to);
        return;
      }
      if (k === "g") pendingG.current = Date.now();
      else if (k === "c" && sectionOf(location.pathname) === "chat") {
        e.preventDefault();
        navigate("/chat");
        window.setTimeout(() => document.querySelector<HTMLTextAreaElement>(".ch-input")?.focus(), 50);
      } else if (k === "c") {
        e.preventDefault();
        setAdding(true);
      } else if (k === "/" && sectionOf(location.pathname) === "chat") {
        e.preventDefault();
        document.querySelector<HTMLInputElement>(".ch-search input")?.focus();
      } else if (k === "/") {
        e.preventDefault();
        setPalette(true);
      } else if (e.key === "?") {
        e.preventDefault();
        setKeysHelp(true);
      } else if ((k === "j" || k === "k") && !document.querySelector(".dialog, .overlay, .ctx-menu")) {
        if (moveInList(k === "j" ? 1 : -1)) e.preventDefault();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [palette, adding, keysHelp]);

  // Pages ask for the new task dialog with this, with the task's text.
  useEffect(() => {
    const task = (e: Event) => {
      setTaskText((e as CustomEvent<string>).detail || "");
      setAdding(true);
    };
    window.addEventListener("kamar:newtask", task);
    return () => window.removeEventListener("kamar:newtask", task);
  }, []);

  const paused = !!status?.queue_paused_since;
  useEffect(() => {
    // The desktop app's tray menu reaches the page through these.
    (window as any).kamar = {
      newTask: () => setAdding(true),
      togglePause: () => setPaused(!paused),
      updateFailed: (why: string) => toast(t("app.updateFailed"), { sub: why, kind: "error" }),
      updateWaits: (n: number) => updateWaits(n),
    };
  }, [paused]);
  useEffect(() => {
    // The desktop app opens its window on a tray action, such as a new task, when it had none.
    const params = new URLSearchParams(location.search);
    const action = params.get("tray");
    if (!action) return;
    params.delete("tray");
    history.replaceState(history.state, "", location.pathname + (params.size ? "?" + params : "") + location.hash);
    if (action === "newTask") setAdding(true);
  }, []);

  const needs = inbox.waits.length + inbox.unseen.size;
  useEffect(() => {
    document.title = needs > 0 ? `(${needs}) Kamar` : "Kamar";
  }, [needs]);
  const newTask = useCallback(() => setAdding(true), []);

  useEffect(() => {
    const to = movedTo(path);
    if (to) navigate(to, true);
  }, [path]);

  let page;
  let m;
  if ((m = match("/tasks/:id", path))) page = <Task id={m.id} key={m.id} />;
  else if (match("/tasks", path)) page = <Tasks onNewTask={newTask} />;
  else if ((m = match("/pulls/:owner/:name/:number", path))) page = <Pull {...(m as any)} key={path} />;
  else if (match("/pulls", path)) page = <Pulls />;
  else if (match(reviewPath, path)) page = <Review inbox={inbox} />;
  else if (match("/chat", path)) page = <Chat waiting={needs} />;
  else if ((m = match("/chat/:id", path))) page = <Chat id={m.id} waiting={needs} />;
  else if (match("/memory", path) || match("/memory/:view", path) || match("/memory/changes/:seq", path)) page = <Wong />;
  else if (match("/settings/agents", path)) page = <Agents />;
  else if (match("/settings/performance", path)) page = <Metrics />;
  else if ((m = match("/settings/repos/:repo/:tab", path) || match("/settings/repos/:repo", path)))
    page = <Settings page="repos" repo={m.repo} tab={m.tab} key={"repo:" + m.repo} />;
  else if ((m = match("/settings/:page", path))) page = <Settings page={m.page} />;
  else if (match("/settings", path)) page = <Settings />;
  else if (home) page = <Inbox inbox={inbox} onNewTask={newTask} />;
  else if (movedTo(path)) page = null;
  else page = <NotFound />;

  // A conversation, and a new one, take the whole of a phone's screen, without the tab bar.
  const immersive = section === "chat" && (!!match("/chat/:id", path) || path.includes("new="));

  // A page with a list of its own beside its content keeps it inside the panel, left of the content.
  let inner;
  if (section === "memory") inner = <CerebroNav view={match("/memory/changes/:seq", path) ? "changes" : match("/memory/:view", path)?.view || ""} />;
  else if (section === "chat") inner = <ChatNav current={match("/chat/:id", path)?.id} />;

  return (
    <div className={"app" + (immersive ? " immersive" : "")}>
      <Sidebar
        section={section}
        settingsPage={path.split("?")[0].split("/")[2]}
        waiting={needs}
        chats={inbox.chats}
        status={status}
        onSearch={() => setPalette(true)}
        onNewTask={newTask}
        backTo={backTo.current}
      />
      <main className="main">
        <div className={"panel" + (inner ? " split" : "")}>
          {inner && (
            <aside className="panel-side">
              <Suspense fallback={null}>{inner}</Suspense>
            </aside>
          )}
          <div className="panel-main">
            <Suspense fallback={null}>{page}</Suspense>
          </div>
        </div>
      </main>
      <Tabbar section={section} waiting={needs} chats={inbox.chats} />
      <Toaster />
      <StopTask />
      <MoveTask />
      <StartPanel />
      <ContextMenuHost />
      {offline && (
        <div className="offline">
          <WifiOff size={13} /> {t("live.off")}
        </div>
      )}
      {palette && <Palette onClose={() => setPalette(false)} onNewTask={newTask} paused={paused} />}
      {adding && (
        <NewTask
          repos={status?.repos.map((r) => r.repo) || []}
          initial={taskText}
          onClose={() => {
            setAdding(false);
            setTaskText("");
          }}
        />
      )}
      {keysHelp && <Shortcuts onClose={() => setKeysHelp(false)} />}
    </div>
  );
}

// NotFound is a page kamar does not have, with the way home.
function NotFound() {
  return (
    <div className="notfound">
      <h1>404</h1>
      <p>{t("common.notFound")}</p>
      <a className="btn" {...link("/")}>
        {t("nav.now")}
      </a>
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
  if (state === "unpaired") return <Pair onPaired={check} />;
  if (state === "unreachable")
    return (
      <div className="pair">
        <div className="pair-box">
          <img src="/icon.svg" alt="" />
          <h1>Kamar</h1>
          <p>{t("pair.unreachable")}</p>
          <button className="btn" onClick={check}>
            {t("common.retry")}
          </button>
        </div>
      </div>
    );
  return <Shell />;
}
