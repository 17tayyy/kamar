import { Brain, GitPullRequest, LayoutGrid, MessageCircle, Plus, Rocket, Search, Settings as SettingsIcon, SquareTerminal, Sun, WifiOff } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { api, ApiError, startLive, useConnected, useData, useLive, type Status } from "./api";
import { notice, startNotices, type Notice } from "./notify";
import { takeAgentEvent } from "./agents";
import { NewTask } from "./components/NewTask";
import { Palette } from "./components/Palette";
import { Keys } from "./components/Keys";
import { PlanRings } from "./components/Plan";
import { Activity, setPaused } from "./components/Queue";
import { QuickAsk } from "./components/QuickAsk";
import { toast, Toaster } from "./components/Toast";
import { startDesktop, updateDesktop } from "./desktop";
import { catchUp } from "./version";
import { t } from "./i18n";
import { Wong } from "./pages/wong/Wong";
import { Now } from "./pages/Now";
import { Pair } from "./pages/Pair";
import { Pull } from "./pages/Pull";
import { Pulls } from "./pages/Pulls";
import { Release } from "./pages/Release";
import { Releases } from "./pages/Releases";
import { Settings, SettingsNav } from "./pages/Settings";
import { DigestDialog, Strange } from "./pages/Strange";
import { Sessions } from "./pages/Sessions";
import { Task } from "./pages/Task";
import { Tasks } from "./pages/Tasks";
import { link, match, navigate, usePath } from "./router";
import { ProjectSwitcher } from "./components/ProjectSwitcher";
import { ContextMenuHost } from "./components/ContextMenu";
import { moveInList, Shortcuts } from "./components/Shortcuts";
import { scoped, useProject } from "./project";

const nav = [
  { to: "/", key: "nav.now", icon: Sun, section: "", jump: "n", phone: true },
  { to: "/strange", key: "nav.strange", icon: MessageCircle, section: "strange", jump: "s", phone: true },
  { to: "/sessions", key: "nav.sessions", icon: SquareTerminal, section: "sessions", jump: "x", phone: false },
  { to: "/tasks", key: "nav.tasks", icon: LayoutGrid, section: "tasks", jump: "t", phone: true },
  { to: "/pulls", key: "nav.pulls", icon: GitPullRequest, section: "pulls", jump: "p", phone: true },
  { to: "/releases", key: "nav.releases", icon: Rocket, section: "releases", jump: "r", phone: false },
  { to: "/memory", key: "nav.memory", icon: Brain, section: "memory", jump: "m", phone: true },
] as const;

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
  const [digest, setDigest] = useState(false);
  const [asking, setAsking] = useState(false);
  const [keysHelp, setKeysHelp] = useState(false);
  const [taskText, setTaskText] = useState("");
  const [offline, setOffline] = useState(false);
  const pendingG = useRef(0);
  const section = path.split("?")[0].split("/")[1] || "";
  // backTo is where the settings' sidebar goes back to: the page the user was on before them.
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
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "j") {
        e.preventDefault();
        setAsking((a) => !a);
        return;
      }
      if ((e.metaKey || e.ctrlKey) && e.key === ",") {
        e.preventDefault();
        navigate("/settings");
        return;
      }
      if (typing(e) || e.metaKey || e.ctrlKey || e.altKey || palette || adding || digest || asking || keysHelp) return;
      if (e.key === "Escape" && location.pathname.startsWith("/settings") && !document.querySelector(".dialog, .overlay")) {
        navigate(backTo.current);
        return;
      }
      const k = e.key.toLowerCase();
      if (Date.now() - pendingG.current < 900) {
        pendingG.current = 0;
        const to = nav.find((n) => n.jump === k);
        if (to) navigate(to.to);
        return;
      }
      if (k === "g") pendingG.current = Date.now();
      else if (k === "c") {
        e.preventDefault();
        setAdding(true);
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
  }, [palette, adding, digest, asking, keysHelp]);

  // Pages ask for the app's dialogs with these, as the chat's / commands do.
  useEffect(() => {
    const task = (e: Event) => {
      setTaskText((e as CustomEvent<string>).detail || "");
      setAdding(true);
    };
    const digestNow = () => setDigest(true);
    window.addEventListener("kamar:newtask", task);
    window.addEventListener("kamar:digest", digestNow);
    return () => {
      window.removeEventListener("kamar:newtask", task);
      window.removeEventListener("kamar:digest", digestNow);
    };
  }, []);

  const paused = !!status?.queue_paused_since;
  useEffect(() => {
    // The desktop app's tray menu reaches the page through these.
    (window as any).kamar = {
      newTask: () => setAdding(true),
      ask: () => setAsking(true),
      togglePause: () => setPaused(!paused),
      updateFailed: (why: string) => toast(t("app.updateFailed"), { sub: why, kind: "error" }),
    };
  }, [paused]);

  const waiting = status?.proposals_waiting?.length || 0;
  const needs = waiting + (status?.waiting_for_user?.length || 0) + (status?.ended_last_day.filter((x) => x.state === "needs_human").length || 0);
  const counts: Record<string, { n: number; hot: boolean }> = {
    "": { n: needs, hot: needs > 0 },
    strange: { n: waiting, hot: waiting > 0 },
    tasks: { n: status?.running.length || 0, hot: false },
    pulls: { n: status?.pending_merge.open || 0, hot: false },
  };
  useEffect(() => {
    document.title = needs > 0 ? `(${needs}) Kamar` : "Kamar";
  }, [needs]);
  const newTask = useCallback(() => setAdding(true), []);
  const openDigest = useCallback(() => setDigest(true), []);

  let page;
  let m;
  if ((m = match("/strange/:id", path))) page = <Strange id={m.id} onDigest={openDigest} />;
  else if (match("/strange", path)) page = <Strange onDigest={openDigest} />;
  else if ((m = match("/sessions/:id", path))) page = <Sessions id={m.id} />;
  else if (match("/sessions", path)) page = <Sessions />;
  else if ((m = match("/tasks/:id", path))) page = <Task id={m.id} key={m.id} />;
  else if (match("/tasks", path)) page = <Tasks onNewTask={newTask} />;
  else if ((m = match("/pulls/:owner/:name/:number", path))) page = <Pull {...(m as any)} key={path} />;
  else if (match("/pulls", path)) page = <Pulls />;
  else if ((m = match("/releases/:owner/:name/:tag", path))) page = <Release owner={m.owner} name={m.name} tag={m.tag} key={path} />;
  else if (match("/releases", path)) page = <Releases />;
  else if (match("/memory", path) || match("/memory/:view", path) || match("/memory/changes/:seq", path)) page = <Wong />;
  else if ((m = match("/settings/:page", path))) page = <Settings page={m.page} />;
  else if (match("/settings", path)) page = <Settings />;
  else if (path.split("?")[0] === "/" || path.split("?")[0] === "") page = <Now onNewTask={newTask} />;
  else page = <NotFound />;

  return (
    <div className="app">
      <aside className="side">
        {section === "settings" ? (
          <SettingsNav page={match("/settings/:page", path)?.page} back={backTo.current} />
        ) : (
          <>
            <ProjectSwitcher />
            <div className="side-tools">
              <button className="search-btn" onClick={() => setPalette(true)}>
                <Search size={14} /> {t("palette.search")}
                <Keys k={["Mod", "K"]} />
              </button>
              <button className="square-btn" onClick={newTask} title={t("task.new") + " (C)"} aria-label={t("task.new")}>
                <Plus size={15} />
              </button>
            </div>
            {nav.map((n) => {
              const c = counts[n.section];
              return (
                <a key={n.to} className={"nav" + (section === n.section ? " on" : "")} {...link(n.to)}>
                  <n.icon size={15} />
                  {t(n.key)}
                  {c && c.n > 0 && <span className={"count" + (c.hot ? " hot" : "")}>{c.n}</span>}
                </a>
              );
            })}
            <div className="side-foot">
              <a className={"nav" + (section === "settings" ? " on" : "")} {...link("/settings")}>
                <SettingsIcon size={15} />
                {t("nav.settings")}
              </a>
              <Activity status={status} />
              {status?.plan && <div className="side-label" style={{ padding: "0" }}>{t("plan.title")}</div>}
              <PlanRings plan={status?.plan} />
            </div>
          </>
        )}
      </aside>
      <main className="main">
        <div className="panel">{page}</div>
      </main>
      <nav className="tabbar">
        {nav
          .filter((n) => n.phone)
          .map((n) => {
            const c = counts[n.section];
            const on = section === n.section || (n.section === "pulls" && section === "releases") || (n.section === "strange" && section === "sessions");
            return (
              <a key={n.to} className={on ? "on" : ""} {...link(n.to)}>
                <n.icon size={22} strokeWidth={on ? 2.2 : 1.8} />
                {t(n.key)}
                {c?.hot && n.section === "" && <span className="count">{c.n}</span>}
              </a>
            );
          })}
      </nav>
      <Toaster />
      <ContextMenuHost />
      {offline && (
        <div className="offline">
          <WifiOff size={13} /> {t("live.off")}
        </div>
      )}
      {palette && <Palette onClose={() => setPalette(false)} onNewTask={newTask} onDigest={openDigest} onAsk={() => setAsking(true)} paused={paused} />}
      {asking && <QuickAsk onClose={() => setAsking(false)} />}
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
      {digest && <DigestDialog onClose={() => setDigest(false)} />}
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
