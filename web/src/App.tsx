import { Plus, Search, WifiOff } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { api, ApiError, startLive, useConnected, useData, useLive, type Status } from "./api";
import { notice, startNotices, type Notice } from "./notify";
import { takeAgentEvent } from "./agents";
import { NewTask } from "./components/NewTask";
import { Palette } from "./components/Palette";
import { Keys } from "./components/Keys";
import { PlanRings } from "./components/Plan";
import { Activity, setPaused } from "./components/Queue";
import { toast, Toaster } from "./components/Toast";
import { startDesktop, updateDesktop, updateWaits } from "./desktop";
import { catchUp } from "./version";
import { t } from "./i18n";
import { Wong } from "./pages/wong/Wong";
import { CerebroNav } from "./pages/wong/Shelf";
import { Metrics } from "./pages/Metrics";
import { Now } from "./pages/Now";
import { Pair } from "./pages/Pair";
import { Pull } from "./pages/Pull";
import { Pulls } from "./pages/Pulls";
import { NextRelease } from "./pages/NextRelease";
import { Release } from "./pages/Release";
import { Releases } from "./pages/Releases";
import { Settings, SettingsNav } from "./pages/Settings";
import { Rail, Tabbar } from "./components/Rail";
import { sectionOf, sections } from "./sections";
import { Task } from "./pages/Task";
import { Tasks } from "./pages/Tasks";
import { link, match, navigate, usePath } from "./router";
import { ContextMenuHost } from "./components/ContextMenu";
import { moveInList, Shortcuts } from "./components/Shortcuts";
import { scoped, useProject } from "./project";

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
  const section = sectionOf(path);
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

  const waiting = status?.proposals_waiting?.length || 0;
  const needs = waiting + (status?.waiting_for_user?.length || 0) + (status?.ended_last_day.filter((x) => x.state === "needs_human").length || 0);
  useEffect(() => {
    document.title = needs > 0 ? `(${needs}) Kamar` : "Kamar";
  }, [needs]);
  const newTask = useCallback(() => setAdding(true), []);

  let page;
  let m;
  if ((m = match("/tasks/:id", path))) page = <Task id={m.id} key={m.id} />;
  else if (match("/tasks", path)) page = <Tasks onNewTask={newTask} />;
  else if ((m = match("/pulls/:owner/:name/:number", path))) page = <Pull {...(m as any)} key={path} />;
  else if (match("/pulls", path)) page = <Pulls />;
  else if ((m = match("/releases/next/:owner/:name", path))) page = <NextRelease owner={m.owner} name={m.name} key={path} />;
  else if ((m = match("/releases/:owner/:name/:tag", path))) page = <Release owner={m.owner} name={m.name} tag={m.tag} key={path} />;
  else if (match("/releases", path)) page = <Releases />;
  else if (match("/metrics", path)) page = <Metrics />;
  else if (match("/agents", path)) page = <Settings page="computers" agents />;
  else if (match("/memory", path) || match("/memory/:view", path) || match("/memory/changes/:seq", path)) page = <Wong />;
  else if ((m = match("/settings/:page", path))) page = <Settings page={m.page} />;
  else if (match("/settings", path)) page = <Settings />;
  else if (path.split("?")[0] === "/" || path.split("?")[0] === "") page = <Now onNewTask={newTask} />;
  else page = <NotFound />;

  // A section keeps a sidebar of its own, right of the rail, when it has something to show there.
  let side;
  if (section === "settings") side = <SettingsNav page={match("/settings/:page", path)?.page} />;
  else if (section === "memory") side = <CerebroNav view={match("/memory/changes/:seq", path) ? "changes" : match("/memory/:view", path)?.view || ""} />;
  else if (section === "")
    side = (
      <>
        <div className="side-tools">
          <button className="search-btn" onClick={() => setPalette(true)}>
            <Search size={14} /> {t("palette.search")}
            <Keys k={["Mod", "K"]} />
          </button>
          <button className="square-btn" onClick={newTask} title={t("task.new") + " (C)"} aria-label={t("task.new")}>
            <Plus size={15} />
          </button>
        </div>
        <div className="side-foot">
          <Activity status={status} />
          {status?.plan && <div className="side-label" style={{ padding: "0" }}>{t("plan.title")}</div>}
          <PlanRings plan={status?.plan} />
        </div>
      </>
    );

  return (
    <div className={"app" + (side ? " sided" : "")}>
      <Rail section={section} waiting={needs} />
      {side && <aside className="side">{side}</aside>}
      <main className="main">
        <div className="panel">{page}</div>
      </main>
      <Tabbar section={section} waiting={needs} />
      <Toaster />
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
