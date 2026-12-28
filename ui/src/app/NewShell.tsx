import { ChevronDown, Ellipsis, Pencil, PlugZap, Plus, Search as SearchIcon, Settings, Timer, TriangleAlert, Undo2, WifiOff, X } from "lucide-react";
import { Suspense, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { KamarMark } from "~/components/KamarMark";
import { Lost } from "~/components/Lost";
import { PageBoundary } from "~/components/PageBoundary";
import { Toaster } from "~/components/Toast";
import { ContextMenuHost } from "~/components/work/ContextMenu";
import { MoveTask } from "~/components/work/MoveTask";
import { NewTask } from "~/components/work/NewTask";
import { StopTask } from "~/components/work/StopTask";
import { again, often, seldom, useConnected, useLive, useSignedOut } from "~/data/api";
import type { FrameData } from "~/data/frame";
import { useAhead, useKept } from "~/data/kept";
import type { Loaded } from "~/data/live";
import type { Chat, Status } from "~/data/types";
import { useAround } from "~/data/useAround";
import { t, tn } from "~/i18n";
import { useShortcuts } from "~/lib/keyboard";
import { newAppKey, projectKey, store, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { Message } from "~/pages/Message";
import { Page } from "~/pages/Page";
import { insideOf, settingsMoved, settingsOver, whole as wholeList, withoutSettings } from "~/data/settingsAt";
import { askOf, brainAddress, brainHome } from "~/data/brainPage";
import { windowPath } from "~/data/settingsWindow";
import { link, navigate, query, useAddress, useHash, usePath, useQuery } from "~/router";
import { page as reloadPage } from "~/version";
import { usePhone } from "~/work/phone";
import { Choose } from "./Choose";
import { Idea } from "./Idea";
import { KamarNotices, noticesIn } from "./KamarNotices";
import { Loading } from "./Loading";
import { badge, focus, iconButton, mainButton, menu, notices, plainButton, popRow, row, touchButton } from "./look";
import { LandSure } from "./LandSure";
import { appPages, tabs, type AppPage, type Whole } from "./pages";
import { useNote, type Writing } from "./noting";
import { accountName, Plan, Ring } from "./Plan";
import { ProjectMark } from "./ProjectMark";
import { Search } from "./Search";
import { openSettings } from "./settingsNav";
import { SettingsWindow } from "./SettingsWindow";
import { Sure } from "./Sure";
import { Teach } from "./Teach";
import { usePop } from "./usePop";
import { WholePage } from "./WholePage";
import { OpenWork } from "./WorkPanel";
import { tabNamed } from "./WorkParts";

const empty: FrameData = { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [] };
// homeOf is the page something is written beside, where it goes.
const homeOf = (what: Writing) => (what === "teach" ? brainHome : "/");
const goBefore = () => store(newAppKey, "");

type Pop = "" | "plan" | "alerts" | "more" | "projects";

const noChats: Loaded<Chat[]> = {};

// Before is a page of before inside the new frame, which loads as it always did. Only a conversation needs their list.
function Before({ path }: { path: string }) {
  return path === "/chat" || path.startsWith("/chat/") ? <WithChats path={path} /> : <Page chats={noChats} path={path} repos={[]} />;
}

function WithChats({ path }: { path: string }) {
  const chats = useLive<Chat[]>("/chats?limit=100", often);
  const { data } = useLive<Status>("/status", seldom);
  return <Page chats={chats} path={path} repos={data?.repos || []} />;
}

function Key({ children }: { children: string }) {
  return (
    <kbd
      aria-hidden="true"
      className="grid h-4.25 min-w-4.25 shrink-0 place-items-center rounded-app-mark border border-app-line bg-app-card px-1 font-medium font-sans text-app-2xs text-app-mut"
    >
      {children}
    </kbd>
  );
}

function Waits({ n, className }: { n: number; className?: string }) {
  if (!n) return null;
  return (
    <span className={cn(badge, className)} title={tn("frame.waiting", n)}>
      <span aria-hidden="true">{n}</span>
      <span className="sr-only">{tn("frame.waiting", n)}</span>
    </span>
  );
}

// Stopped marks the icon of what is automatic while kamar has a guard stopped.
function Stopped({ n = 0, className }: { n?: number; className: string }) {
  if (!n) return null;
  return (
    <span className={cn("absolute", className)} data-stopped="" title={tn("auto.stopped.mark", n)}>
      <i aria-hidden="true" className="block size-1.75 rounded-full bg-app-chart-red ring-2 ring-app-side" />
      <span className="sr-only">{tn("auto.stopped.mark", n)}</span>
    </span>
  );
}

// MoreMarks marks the tab of what a phone has under More while something in it stopped.
function MoreMarks({ frame }: { frame: FrameData }) {
  const n = noticesIn(frame);
  const says = [n && tn("frame.alerts", n), frame.stopped && tn("auto.stopped.mark", frame.stopped)].filter(Boolean).join(" · ");
  if (!says) return null;
  return (
    <span className="absolute start-[calc(50%+8px)] top-2" data-alerts={n || undefined} data-stopped={frame.stopped ? "" : undefined} title={says}>
      <i aria-hidden="true" className={cn("block size-1.75 rounded-full ring-2 ring-app-side", frame.stopped ? "bg-app-chart-red" : "bg-app-amber")} />
      <span className="sr-only">{says}</span>
    </span>
  );
}

function Running({ n }: { n: number }) {
  if (!n) return null;
  return (
    <span className="flex shrink-0 items-center gap-1.5 font-medium text-app-mut text-app-xs tabular-nums" title={t("frame.running", { n })}>
      <i aria-hidden="true" className="size-1.5 animate-app-pulse rounded-full bg-app-on motion-reduce:animate-none" />
      <span aria-hidden="true">{n}</span>
      <span className="sr-only">{t("frame.running", { n })}</span>
    </span>
  );
}

interface Parts {
  frame: FrameData;
  pages: AppPage[];
  path: string;
  project: string;
  pop: Pop;
  setPop: (pop: Pop) => void;
  onSearch: () => void;
  onIdea: () => void;
  // noting says the panel of an idea is open.
  noting: boolean;
  // title is that of a page of the new app; one of before has its own.
  title?: string;
}

const toggles = (pop: Pop, of: Pop, setPop: (pop: Pop) => void) => ({
  "aria-expanded": pop === of,
  "data-pop-opens": of,
  onClick: () => setPop(pop === of ? "" : of),
});

function Bar({ frame, pages, path, project, pop, setPop, onSearch, onIdea, noting }: Parts) {
  return (
    <nav aria-label="kamar" className="flex w-app-side shrink-0 flex-col" id="sidebar">
      <div className="flex min-h-0 flex-1 flex-col gap-px overflow-y-auto py-3 ps-2.5 pe-2 [scrollbar-width:none]">
        <div className="mb-2 flex h-app-row shrink-0 items-center gap-2.25 px-2 font-semibold text-sm">
          <KamarMark className="size-4.5" />
          kamar
        </div>
        <button className={cn(row, focus)} onClick={onSearch} type="button">
          <SearchIcon />
          <span className="min-w-0 flex-1 truncate">{t("nav.search")}</span>
          <Key>/</Key>
        </button>
        <button aria-pressed={noting} className={cn(row, focus)} onClick={onIdea} type="button">
          <Pencil />
          <span className="min-w-0 flex-1 truncate">{t("frame.idea")}</span>
          <Key>C</Key>
        </button>
        <div className="h-3 shrink-0" />
        {pages.map((p) => (
          <a aria-current={p.has(path) ? "page" : undefined} className={cn(row, "relative", focus)} data-page={p.name} key={p.name} {...link(p.to)}>
            <p.icon />
            <span className="min-w-0 flex-1 truncate">{t(`frame.${p.name}`)}</span>
            {p.name === "board" && <Waits n={frame.waiting} />}
            {p.name === "auto" && <Stopped className="start-5 top-1.25" n={frame.stopped} />}
            {p.name === "pulls" && frame.pulls > 0 && (
              <span className="shrink-0 font-medium text-app-mut text-app-xs tabular-nums" title={tn("frame.pullsWaiting", frame.pulls)}>
                {frame.pulls}
              </span>
            )}
          </a>
        ))}
        <h2 className="px-2 pt-4.5 pb-1.25 font-medium text-app-mut text-app-xs">{t("frame.projects")}</h2>
        <button className={cn(row, focus)} onClick={() => store(projectKey, "")} type="button">
          <ProjectMark at={0} name="" />
          <span className="min-w-0 flex-1 truncate">{t("frame.all")}</span>
        </button>
        {frame.projects.map((p, i) => (
          <button aria-pressed={project === p.name} className={cn(row, focus)} data-project={p.name} key={p.name} onClick={() => store(projectKey, p.name)} type="button">
            <ProjectMark at={i} name={p.name} />
            <span className="min-w-0 flex-1 truncate">{p.name}</span>
            <Running n={p.running} />
          </button>
        ))}
      </div>
      <div className="flex shrink-0 flex-col gap-0.5 pt-1.5 pb-2 ps-2.5 pe-2">
        <button className={cn(row, "text-app-mut", focus)} onClick={goBefore} type="button">
          <Undo2 />
          <span className="min-w-0 flex-1 truncate">{t("frame.before")}</span>
        </button>
        {noticesIn(frame) > 0 && (
          <div className="relative">
            {pop === "alerts" && <AlertsPopped frame={frame} />}
            <button className={cn(row, "aria-expanded:bg-app-hov", focus)} data-alerts={noticesIn(frame)} type="button" {...toggles(pop, "alerts", setPop)}>
              <TriangleAlert className="text-app-amber!" />
              <span className="min-w-0 flex-1 truncate">{t("frame.alerts.title")}</span>
              <span aria-hidden="true" className="shrink-0 font-medium text-app-mut text-app-xs tabular-nums">
                {noticesIn(frame)}
              </span>
              <span className="sr-only">{tn("frame.alerts", noticesIn(frame))}</span>
            </button>
          </div>
        )}
        <div className="relative flex items-end gap-0.5">
          {pop === "plan" && <PlanPopped frame={frame} />}
          <button
            aria-label={t("frame.plan")}
            className={cn(
              "flex min-h-7 min-w-0 flex-1 cursor-pointer flex-wrap items-center gap-x-2 gap-y-1 rounded-app-row px-1.5 py-1 text-2xs text-app-mut hover:bg-app-hov hover:text-app-fg2 aria-expanded:bg-app-hov",
              focus,
            )}
            title={t("frame.plan")}
            type="button"
            {...toggles(pop, "plan", setPop)}
          >
            {/* Two names that do not fit in a line take one each. */}
            {frame.accounts.slice(0, 2).map((a, i) => (
              <span className="flex min-w-0 max-w-full items-center gap-0.75" data-ring={a.email || ""} key={a.email || i}>
                <Ring percent={a.usage?.week_used_percent} />
                <span className="min-w-0 truncate">{accountName(a)}</span>
                <span className="shrink-0 whitespace-nowrap text-app-fg2 tabular-nums">{a.usage ? `${a.usage.week_used_percent} %` : "–"}</span>
              </span>
            ))}
            {!frame.accounts.length && <span className="min-w-0 truncate">{t("computers.title")}</span>}
          </button>
          <button
            aria-haspopup="dialog"
            aria-label={t("nav.settings")}
            className={cn(iconButton, focus)}
            data-opens-settings=""
            onClick={() => openSettings("general")}
            title={t("nav.settings")}
            type="button"
          >
            <Settings />
          </button>
        </div>
      </div>
    </nav>
  );
}

// PageTop heads a page of the new app, with the project it is filtered by.
function PageTop({ frame, project, title, children }: Pick<Parts, "frame" | "project" | "title"> & { children?: ReactNode }) {
  return (
    <header className="flex h-app-top shrink-0 items-center gap-2 border-app-line border-b ps-4.5 pe-3">
      <h1 className="font-semibold text-app">{title}</h1>
      {project && (
        <button
          aria-label={`${project}: ${t("frame.unfilter")}`}
          className={cn(
            "flex h-5 min-w-0 cursor-pointer items-center gap-1 rounded-app-badge border border-app-line px-1.5 font-medium text-app-fg2 text-app-xs hover:bg-app-hov",
            focus,
          )}
          onClick={() => store(projectKey, "")}
          title={t("frame.unfilter")}
          type="button"
        >
          <ProjectMark at={frame.projects.findIndex((p) => p.name === project)} name={project} />
          <span className="min-w-0 truncate">{project}</span>
          <X className="size-2.75 shrink-0" />
        </button>
      )}
      {children}
    </header>
  );
}

function PhoneTop({ frame, project, pop, setPop, onSearch, onIdea, title, tight, children }: Parts & { tight?: boolean; children?: ReactNode }) {
  const at = frame.projects.findIndex((p) => p.name === project);
  return (
    <header className="flex h-app-top-phone shrink-0 items-center ps-4 pe-1">
      {title ? (
        <>
          <h1 className="shrink-0 text-app-title">{title}</h1>
          {/* What the page is filtered by, which no bar says here. */}
          {project && (
            <button
              aria-label={`${t("frame.projects")}: ${project}`}
              className={cn("ms-1 flex h-app-touch cursor-pointer", tight ? "shrink-0" : "min-w-7", "items-center gap-1.25 px-1 font-medium text-app-fg2 text-app-sm", focus)}
              data-phone-project=""
              type="button"
              {...toggles(pop, "projects", setPop)}
            >
              <ProjectMark at={at} name={project} />
              {!tight && <span className="min-w-0 truncate">{project}</span>}
            </button>
          )}
        </>
      ) : (
        <button className={cn("flex h-app-touch min-w-0 cursor-pointer items-center gap-1.75 text-app-project", focus)} type="button" {...toggles(pop, "projects", setPop)}>
          {project ? <ProjectMark at={at} name={project} /> : <KamarMark className="size-5" />}
          <span className="min-w-0 truncate">{project || t("frame.all")}</span>
          <ChevronDown className="size-4 shrink-0 text-app-mut" />
        </button>
      )}
      <span className="flex-1" />
      {children}
      <button
        aria-label={t("frame.plan")}
        className={cn("flex h-app-touch min-w-app-touch shrink-0 cursor-pointer items-center justify-center gap-1.25 px-2", focus)}
        type="button"
        {...toggles(pop, "plan", setPop)}
      >
        {frame.accounts.slice(0, 2).map((a, i) => (
          <Ring className="size-4.75" key={a.email || i} percent={a.usage?.week_used_percent} />
        ))}
        {!frame.accounts.length && <Timer className="size-4.75 text-app-mut" />}
      </button>
      <button aria-label={t("nav.search")} className={cn(touchButton, focus)} onClick={onSearch} type="button">
        <SearchIcon />
      </button>
      <button aria-label={t("frame.idea")} className={cn(touchButton, focus)} onClick={onIdea} type="button">
        <Plus />
      </button>
    </header>
  );
}

const tab =
  "relative flex h-full min-w-0 cursor-pointer flex-col items-center justify-center gap-0.75 font-medium text-2xs text-app-mut aria-[current=page]:text-app-fg aria-expanded:text-app-fg [&>svg]:size-5";

function Tabs({ frame, pages, path, pop, setPop }: Parts) {
  const under = pages.filter((p) => !tabs.includes(p.name));
  return (
    <nav aria-label={t("frame.pages")} className="shrink-0 border-app-line border-t bg-app-side pb-[env(safe-area-inset-bottom)]">
      <div className="grid h-app-tabs grid-cols-5">
        {pages
          .filter((p) => tabs.includes(p.name))
          .map((p) => (
            <a aria-current={p.has(path) ? "page" : undefined} className={cn(tab, focus)} data-page={p.name} key={p.name} {...link(p.to)}>
              <p.icon />
              <span className="max-w-full truncate">{t(`frame.${p.name}`)}</span>
              {p.name === "board" && <Waits className="absolute start-[calc(50%+6px)] top-1 h-3.75 min-w-4 px-1 text-app-2xs" n={frame.waiting} />}
            </a>
          ))}
        <button aria-current={under.some((p) => p.has(path)) ? "page" : undefined} className={cn(tab, focus)} type="button" {...toggles(pop, "more", setPop)}>
          <Ellipsis />
          {t("frame.more")}
          <MoreMarks frame={frame} />
        </button>
      </div>
    </nav>
  );
}

function More({ frame, pages, path, setPop }: Pick<Parts, "frame" | "pages" | "path" | "setPop">) {
  const shut = () => setPop("");
  return (
    <div className="p-1" onClick={(e) => (e.target as Element).closest("a") && shut()}>
      {pages
        .filter((p) => !tabs.includes(p.name))
        .map((p) => (
          <a aria-current={p.has(path) ? "page" : undefined} className={cn(popRow, "relative", focus)} data-page={p.name} key={p.name} {...link(p.to)}>
            <p.icon />
            {t(`frame.${p.name}`)}
            {p.name === "auto" && <Stopped className="start-5.5 top-2.5" n={frame.stopped} />}
          </a>
        ))}
      <hr className="my-1 border-app-line" />
      {noticesIn(frame) > 0 && (
        <button className={cn(popRow, focus)} data-alerts={noticesIn(frame)} onClick={() => setPop("alerts")} type="button">
          <TriangleAlert className="text-app-amber!" />
          <span className="min-w-0 flex-1 truncate">{t("frame.alerts.title")}</span>
          <span aria-hidden="true" className="shrink-0 text-app-mut tabular-nums">
            {noticesIn(frame)}
          </span>
          <span className="sr-only">{tn("frame.alerts", noticesIn(frame))}</span>
        </button>
      )}
      <button className={cn(popRow, focus)} onClick={() => setPop("plan")} type="button">
        <Timer />
        {t("frame.planShort")}
      </button>
      <button
        aria-haspopup="dialog"
        className={cn(popRow, focus)}
        data-opens-settings=""
        onClick={() => {
          shut();
          openSettings();
        }}
        type="button"
      >
        <Settings />
        {t("nav.settings")}
      </button>
      <button className={cn(popRow, focus)} onClick={goBefore} type="button">
        <Undo2 />
        {t("frame.before")}
      </button>
    </div>
  );
}

function Projects({ frame, project, setPop }: Pick<Parts, "frame" | "project" | "setPop">) {
  return (
    <div className="p-1">
      {["", ...frame.projects.map((p) => p.name)].map((name, i) => (
        <button
          aria-pressed={name === project}
          className={cn(popRow, focus)}
          key={name}
          onClick={() => {
            store(projectKey, name);
            setPop("");
          }}
          type="button"
        >
          <ProjectMark at={i - 1} name={name} />
          <span className="min-w-0 flex-1 truncate">{name || t("frame.all")}</span>
          <Running n={frame.projects[i - 1]?.running || 0} />
        </button>
      ))}
    </div>
  );
}

// PlanPopped is the plan over what opens it, or at the foot of a phone.
function PlanPopped({ frame, phone = false }: { frame: FrameData; phone?: boolean }) {
  return (
    <Popped label={t("frame.plan")} phone={phone} wide>
      <Plan accounts={frame.accounts} computers={frame.computers} />
    </Popped>
  );
}

function AlertsPopped({ frame, phone = false }: { frame: FrameData; phone?: boolean }) {
  return (
    <Popped label={t("frame.alerts.title")} phone={phone} wide>
      <KamarNotices frame={frame} />
    </Popped>
  );
}

function Popped({ label, phone, wide, children }: { label: string; phone: boolean; wide?: boolean; children: ReactNode }) {
  return (
    <div
      aria-label={label}
      className={cn(
        "z-40 animate-app-pop overflow-y-auto rounded-app-main border border-app-line bg-app-card text-app text-app-fg shadow-app-pop motion-reduce:animate-none",
        phone ? "fixed inset-x-2 bottom-[calc(8px+env(safe-area-inset-bottom))] max-h-[80dvh]" : "absolute start-0 bottom-full mb-2 max-h-[calc(100dvh-76px)] w-app-panel",
        wide && "pt-3.5 pb-2",
      )}
      data-pop=""
      role="region"
    >
      {children}
    </div>
  );
}

// NewShell is the frame of the new app: the bar, or on a phone the top and the tabs, around one page. All it draws
// comes in one answer, and it stays while the pages change. away says kamar did not answer as the app opened.
export function NewShell({ pages = appPages, away }: { pages?: AppPage[]; away?: boolean }) {
  // On the page itself, as the menus and the windows are drawn out of the frame.
  useLayoutEffect(() => {
    document.documentElement.dataset.app = "new";
    return () => void delete document.documentElement.dataset.app;
  }, []);
  const path = usePath();
  const all = useAddress();
  const hash = useHash();
  // The window of the settings is over the page, which has its address without it.
  const settings = useQuery("settings");
  const address = withoutSettings(all);
  const went = settingsMoved(all + hash);
  const phone = usePhone();
  const loaded = useKept<FrameData>("/frame", often);
  const frame = loaded.data || empty;
  const project = useStored(projectKey);
  const ended = useSignedOut();
  const connected = useConnected() && !away && !ended;
  const [pop, setPop] = useState<Pop>("");
  const [searching, setSearching] = useState(false);
  const [noting, setNoting] = useState<Writing | "">("");
  const page = pages.find((p) => p.has(path));
  const over = (to?: string) => (to && settings ? settingsOver(to, settings, hash.replace(/^#(opt-)?/, ""), insideOf(all)) : to);
  const moved = went ?? over(page?.whole?.moved?.(address));
  const whole = page?.to === path && !moved ? page.whole : undefined;
  // A work opens beside the page, by the address.
  const work = whole?.useBeside ? query("work") : "";
  const reviewing = !!work && query("review") === "1";
  const [wide, setWide] = useState(false);
  useLayoutEffect(() => setWide(reviewing), [reviewing, !work]);
  useEffect(() => {
    if (work) setNoting("");
  }, [work]);
  const full = !!work && wide && !phone;
  useLayoutEffect(() => {
    if (moved) navigate(moved, true, history.state);
  }, [moved]);
  // The page is already asked for without what went with the project of before, and its address follows.
  const chosen = useRef(project);
  const left = chosen.current === project ? undefined : whole?.left?.(address);
  useLayoutEffect(() => {
    chosen.current = project;
    if (left) navigate(over(left)!, true, history.state);
  }, [project, left]);

  // The page is asked for with the frame and not after it, though it shows once both can.
  const pathOf = (w: Whole, at: string) => (typeof w.path === "string" ? w.path : w.path(at, project));
  const asks = whole ? pathOf(whole, left || address) : null;
  const answer = useKept<unknown>(asks, whole?.pace ?? often, !whole || asks === pathOf(whole, ""));
  // While what a filter finds comes, the page keeps what it had.
  const had = useRef<{ page?: string; data?: unknown }>({});
  if (answer.data !== undefined) had.current = { page: page?.name, data: answer.data };
  const asked = answer.data === undefined && !answer.error && had.current.page === page?.name ? { ...answer, data: had.current.data } : answer;
  useAround(path, frame.waiting, loaded.fresh ? !!frame.paused : undefined, () => note("idea"));
  useAhead([...pages.flatMap((p) => (p.whole && p.whole !== whole ? [pathOf(p.whole, "")] : [])), windowPath], loaded.fresh);
  usePop(!!pop, () => setPop(""));
  useEffect(() => setPop(""), [path, phone, settings]);
  const calm = !noticesIn(frame);
  useEffect(() => setPop((now) => (calm && now === "alerts" ? "" : now)), [calm]);
  // An idea is noted beside the board, where it goes, and what is taught beside the brain: leaving the page closes its panel.
  useEffect(() => setNoting((now) => (now && path !== homeOf(now) ? "" : now)), [path]);
  const search = () => {
    setPop("");
    setSearching(true);
  };
  const note = (what: Writing) => {
    setPop("");
    // The board keeps the view and the filter it has in its address, and so does the brain.
    if (path !== homeOf(what) || work) navigate(what === "teach" && path === brainHome ? brainAddress(askOf(address)) : homeOf(what));
    setNoting(what);
  };
  useNote(note);
  useShortcuts([
    { keys: "/", run: search },
    { keys: "mod+k", run: () => (searching ? setSearching(false) : search()), everywhere: true },
    { keys: "c", run: () => note("idea") },
    { keys: "mod+,", run: () => settings || openSettings(phone ? wholeList : "general"), everywhere: true },
  ]);
  const gone = loaded.fresh && !!project && !frame.projects.some((p) => p.name === project);
  useEffect(() => {
    if (gone) store(projectKey, "");
  }, [gone]);

  if (!loaded.data && !loaded.error) return <Loading />;
  if (!loaded.data)
    return (
      <Message icon={PlugZap} text={loaded.error!} title={t(ended ? "gate.signedOutTitle" : "frame.failedAll")}>
        <button className={cn(mainButton, focus)} onClick={() => (ended ? reloadPage.reload() : again("/frame"))} type="button">
          {t(ended ? "gate.signIn" : "gate.retry")}
        </button>
        <button className={cn(plainButton, focus)} onClick={goBefore} type="button">
          {t("frame.before")}
        </button>
      </Message>
    );
  // What is shown is old when kamar answers with an error, and not only when it does not answer.
  const failed = loaded.error || (asked.data !== undefined && asked.error);
  const top = asked.data !== undefined && whole?.top?.(asked.data as never);
  const parts: Parts = {
    frame,
    pages,
    path,
    project,
    pop,
    setPop,
    onSearch: search,
    onIdea: () => note("idea"),
    noting: !!noting && noting !== "teach",
    title: whole && page && !(phone && page.name === "board") ? t(`frame.${page.name}`) : undefined,
  };
  return (
    <div className={cn("flex h-full overflow-hidden text-app text-app-fg", phone ? "flex-col bg-app-bg" : "bg-app-side")} data-frame="new">
      {phone ? (
        <PhoneTop {...parts} tight={whole?.phoneTop === "words"}>
          {whole?.phoneTop && top}
        </PhoneTop>
      ) : (
        <Bar {...parts} />
      )}
      <main
        className={cn("app-main flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-app-bg text-sm", !phone && "my-2 me-2 rounded-app-main border border-app-line shadow-app")}
      >
        {(!connected || failed) && (
          <p
            className="flex shrink-0 items-center wrap-anywhere justify-center gap-2 border-app-line border-b bg-app-amber-soft px-4 py-2 text-app-amber text-app-sm"
            role="status"
          >
            <WifiOff className="size-3.5 shrink-0" />
            {!connected || failed === t("gate.away") ? <Lost /> : t("frame.old", { why: failed || "" })}
          </p>
        )}
        {!phone && !full && parts.title && <PageTop {...parts}>{top}</PageTop>}
        <div className="relative flex min-h-0 flex-1">
          <div className={cn("flex min-w-0 flex-1 flex-col overflow-y-auto", full && "hidden")}>
            <PageBoundary at={path}>
              <Suspense fallback={<Loading />}>
                {whole ? <WholePage frame={frame} key={path} loaded={asked} path={asks!} whole={whole} /> : !went && (page?.whole?.own?.(path) ?? <Before path={path} />)}
              </Suspense>
            </PageBoundary>
          </div>
          {work && (
            <OpenWork
              around={{ id: work, column: query("in") || undefined, reviewing, project, frame, address }}
              data={asked.data}
              failed={asked.error ? { why: asked.error, retry: () => again(asks!) } : undefined}
              first={tabNamed(query("tab"))}
              key={page!.name}
              phone={phone}
              reviewing={reviewing}
              setWide={setWide}
              use={whole!.useBeside!}
              wide={wide}
            />
          )}
          {/* A page of before has a panel of its own there, which this one covers. */}
          <Idea noting={noting === "teach" ? "" : noting} onClose={() => setNoting("")} over={!whole} phone={phone} projects={frame.projects} />
          {noting === "teach" && <Teach onClose={() => setNoting("")} phone={phone} projects={frame.projects} />}
        </div>
      </main>
      {phone && <Tabs {...parts} />}
      {pop === "plan" && phone && <PlanPopped frame={frame} phone />}
      {pop === "alerts" && phone && noticesIn(frame) > 0 && <AlertsPopped frame={frame} phone />}
      {pop === "more" && phone && (
        <Popped label={t("frame.more")} phone>
          <More {...parts} />
        </Popped>
      )}
      {pop === "projects" && phone && (
        <Popped label={t("frame.projects")} phone>
          <Projects {...parts} />
        </Popped>
      )}
      {settings && <SettingsWindow at={settings} phone={phone} />}
      <Search onClose={() => setSearching(false)} open={searching} pages={pages} phone={phone} projects={frame.projects} />
      <Choose phone={phone} />
      <NewTask repos={frame.projects.flatMap((p) => p.repos)} />
      <StopTask />
      <LandSure />
      <Sure />
      <MoveTask />
      <ContextMenuHost look={menu} />
      {/* Over the tabs of a phone, and over what can be done with what is open beside the board. */}
      <Toaster className={cn(notices, phone ? "mb-app-tabs" : (work || noting) && "mb-14")} />
    </div>
  );
}
