import { ChevronDown, Ellipsis, Image, Pencil, PlugZap, Plus, Search as SearchIcon, Settings, Timer, TriangleAlert, WifiOff, X } from "lucide-react";
import { Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { KamarMark } from "~/components/KamarMark";
import { Lost } from "~/components/Lost";
import { PageBoundary } from "~/components/PageBoundary";
import { Toaster } from "~/components/Toast";
import { contextMenu, ContextMenuHost } from "~/components/work/ContextMenu";
import { MoveTask } from "~/components/work/MoveTask";
import { StopTask } from "~/components/work/StopTask";
import { again, often, seldom, useConnected, useSignedOut } from "~/data/api";
import type { FrameData } from "~/data/frame";
import { asks as asksUser, ofProject, shownIn, type Board, type Placed } from "~/data/board";
import { useAhead, useKept } from "~/data/kept";
import { useAround } from "~/data/useAround";
import { t, tn } from "~/i18n";
import { useShortcuts } from "~/lib/keyboard";
import { projectKey, store, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { Message, NotFound } from "~/pages/Message";
import { insideOf, settingsMoved, settingsOver, whole as wholeList, withoutSettings } from "~/data/settingsAt";
import { askOf, brainAddress, brainHome } from "~/data/brainPage";
import { windowPath } from "~/data/settingsWindow";
import { boardHome } from "~/data/whole";
import { link, moved as movedTo, navigate, query, useAddress, useHash, usePath, useQuery } from "~/router";
import { page as reloadPage } from "~/version";
import { plain as unmarked } from "~/work/fold";
import { usePhone } from "~/work/phone";
import { askLogo } from "./askLogo";
import { Choose } from "./Choose";
import { Idea } from "./Idea";
import { KamarNotices, noticesIn } from "./KamarNotices";
import { Loading } from "./Loading";
import { useInbox } from "./inboxView";
import { cameFrom, largeFrom, notLarge } from "./large";
import { Lasts, standingOf } from "./BoardBits";
import { addressOf } from "./boardActions";
import { keyOf, useIsOpen } from "./BoardCard";
import { badge, focus, iconButton, mainButton, menu, notices, popRow, rise, row, touchButton } from "./look";
import { LandSure } from "./LandSure";
import { LogoWindow } from "./LogoWindow";
import { appPages, tabs, type AppPage, type Whole } from "./pages";
import { useNote, type Writing } from "./noting";
import { accountName, Plan, Ring } from "./Plan";
import { Pill } from "./Pill";
import { Logos, ProjectMark } from "./ProjectMark";
import { Search } from "./Search";
import { openSettings } from "./settingsNav";
import { SettingsWindow } from "./SettingsWindow";
import { StateIcon } from "./StateIcon";
import { Sure } from "./Sure";
import { Teach } from "./Teach";
import { usePop } from "./usePop";
import { WholePage } from "./WholePage";
import { OpenWork } from "./WorkPanel";
import { tabNamed } from "./WorkParts";

const empty: FrameData = { projects: [], waiting: 0, pulls: 0, computers: [], accounts: [] };
// homeOf is the page something is written beside, where it goes.
const homeOf = (what: Writing) => (what === "teach" ? brainHome : boardHome);

// projectMenu is what can be done with a project of the list.
const projectMenu = (name: string) => (close: () => void) => (
  <button
    className="whitespace-nowrap"
    data-does="logo"
    onClick={() => {
      close();
      askLogo(name);
    }}
    role="menuitem"
    type="button"
  >
    <Image size={14} /> {t("logo.change")}
  </button>
);

type Pop = "" | "plan" | "alerts" | "more" | "projects";

function Key({ children }: { children: string }) {
  return (
    <kbd aria-hidden="true" className="shrink-0 font-sans text-app-mut text-app-sm">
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
    <span className="flex shrink-0 items-center gap-1.5 font-normal text-app-mut text-app-sm tabular-nums" title={t("frame.running", { n })}>
      <i aria-hidden="true" className="size-1.5 animate-app-pulse rounded-full bg-app-on motion-reduce:animate-none" />
      <span aria-hidden="true">{n}</span>
      <span className="sr-only">{t("frame.running", { n })}</span>
    </span>
  );
}

// live is how many of the works under way the bar has, and more leads to the rest.
const live = 8;

// Now is what kamar has under way, from any page: how far each work is and for how long, and which of them ask the user.
function Now({ works }: { works: Placed[] }) {
  if (!works.length) return null;
  return (
    <section aria-label={t("frame.now")} data-under-way="">
      <h2 className="px-2 pt-5 pb-1.5 font-medium text-app-mut text-app-sm">{t("frame.now")}</h2>
      {works.slice(0, live).map((p) => (
        <NowRow key={keyOf(p)} placed={p} />
      ))}
      {works.length > live && (
        <a className={cn(row, "text-app-mut text-app-sm", focus)} data-under-way-more="" {...link(boardHome)}>
          {tn("frame.nowMore", works.length - live)}
        </a>
      )}
    </section>
  );
}

// NowRow opens its work on the whole page, over the one the user is at, and not beside the board: it is the work they want.
// One that asks opens in the inbox, which gives it most of the page.
function NowRow({ placed }: { placed: Placed }) {
  const isOpen = useIsOpen(placed);
  const address = withoutSettings(useAddress());
  const title = unmarked(placed.card.title);
  return (
    <a
      aria-current={isOpen ? "true" : undefined}
      className={cn(
        "flex h-7 min-w-0 shrink-0 items-center gap-2.5 rounded-app-row px-2.25 text-app-md text-app-mut hover:bg-app-hov hover:text-app-fg aria-[current=true]:bg-app-sel aria-[current=true]:text-app-fg pointer-coarse:min-h-10",
        rise,
        focus,
      )}
      data-live={placed.card.task}
      title={title}
      {...link(largeFrom(addressOf(placed)!, address))}
    >
      <StateIcon standing={standingOf(placed)} />
      <span className="min-w-0 flex-1 truncate">{title}</span>
      <span className="shrink-0 text-app-mut text-app-sm">
        <Lasts since={placed.column === "working" || placed.column === "waiting" ? placed.card.since : undefined} />
      </span>
    </a>
  );
}

interface Parts {
  frame: FrameData;
  // waiting is how much there is in the inbox, and works what is under way, which is nothing until the board comes.
  waiting: number;
  works: Placed[];
  pages: AppPage[];
  path: string;
  project: string;
  pop: Pop;
  setPop: (pop: Pop) => void;
  onSearch: () => void;
  onIdea: () => void;
  // noting says the panel of an idea is open.
  noting: boolean;
  title?: string;
}

const toggles = (pop: Pop, of: Pop, setPop: (pop: Pop) => void) => ({
  "aria-expanded": pop === of,
  "data-pop-opens": of,
  onClick: () => setPop(pop === of ? "" : of),
});

function Bar({ frame, waiting, works, pages, path, project, pop, setPop, onSearch, onIdea, noting }: Parts) {
  const running = frame.projects.reduce((n, p) => n + p.running, 0);
  return (
    <nav aria-label="kamar" className="flex w-app-side shrink-0 flex-col" id="sidebar">
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto p-2 [scrollbar-width:none]">
        <div className="mt-1 mb-2.5 flex h-app-row shrink-0 items-center gap-2.5 px-2 font-semibold text-app-lg">
          <KamarMark className="size-5" />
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
        <div className="h-4 shrink-0" />
        <div className="relative isolate flex shrink-0 flex-col">
          <Pill at={path} className="-z-1 rounded-app-row bg-app-sel" of="[aria-current=page]" />
          {pages.map((p) => (
            <a
              aria-current={p.has(path) ? "page" : undefined}
              className={cn(row, "relative aria-[current=page]:bg-transparent", focus)}
              data-page={p.name}
              key={p.name}
              {...link(p.to)}
            >
              <p.icon />
              <span className="min-w-0 flex-1 truncate">{t(`frame.${p.name}`)}</span>
              {p.name === "inbox" && <Waits n={waiting} />}
              {p.name === "board" && running > 0 && <span className="shrink-0 font-normal text-app-mut text-app-sm tabular-nums">{t("frame.running", { n: running })}</span>}
              {p.name === "auto" && <Stopped className="start-5 top-1.25" n={frame.stopped} />}
              {p.name === "pulls" && frame.pulls > 0 && (
                <span className="shrink-0 font-normal text-app-mut text-app-sm tabular-nums" title={tn("frame.pullsWaiting", frame.pulls)}>
                  {frame.pulls}
                </span>
              )}
            </a>
          ))}
        </div>
        <h2 className="px-2 pt-5 pb-1.5 font-medium text-app-mut text-app-sm">{t("frame.projects")}</h2>
        <button className={cn(row, focus)} onClick={() => store(projectKey, "")} type="button">
          <ProjectMark name="" />
          <span className="min-w-0 flex-1 truncate">{t("frame.all")}</span>
        </button>
        {frame.projects.map((p) => (
          <button
            aria-pressed={project === p.name}
            className={cn(row, focus)}
            data-project={p.name}
            key={p.name}
            onClick={() => store(projectKey, p.name)}
            type="button"
            {...contextMenu(projectMenu(p.name))}
          >
            <ProjectMark name={p.name} />
            <span className="min-w-0 flex-1 truncate">{p.name}</span>
            <Running n={p.running} />
          </button>
        ))}
        <Now works={works} />
      </div>
      <div className="flex shrink-0 flex-col gap-0.5 px-2 pt-1.5 pb-2">
        {noticesIn(frame) > 0 && (
          <div className="relative">
            {pop === "alerts" && <AlertsPopped frame={frame} />}
            <button className={cn(row, "aria-expanded:bg-app-hov", focus)} data-alerts={noticesIn(frame)} type="button" {...toggles(pop, "alerts", setPop)}>
              <TriangleAlert className="text-app-amber!" />
              <span className="min-w-0 flex-1 truncate">{t("frame.alerts.title")}</span>
              <span aria-hidden="true" className="shrink-0 font-medium text-app-mut text-app-sm tabular-nums">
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
              "flex min-h-app-row min-w-0 flex-1 cursor-pointer flex-wrap items-center gap-x-2.5 gap-y-1 rounded-app-row px-2 py-1 text-app-md text-app-mut hover:bg-app-hov hover:text-app-fg2 aria-expanded:bg-app-hov",
              focus,
            )}
            title={t("frame.plan")}
            type="button"
            {...toggles(pop, "plan", setPop)}
          >
            {/* Two names that do not fit in a line take one each. */}
            {frame.accounts.slice(0, 2).map((a, i) => (
              <span className="flex min-w-0 max-w-full items-center gap-1.5" data-ring={a.email || ""} key={a.email || i}>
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
            className={cn(iconButton, "size-8 rounded-app-row", focus)}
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

// PageTop heads a page, with the project it is filtered by.
function PageTop({ project, title, children }: Pick<Parts, "project" | "title"> & { children?: ReactNode }) {
  return (
    <header className="flex h-app-top shrink-0 items-center gap-2 border-app-line border-b ps-5 pe-3">
      <h1 className="font-semibold text-app">{title}</h1>
      {project && (
        <button
          aria-label={`${project}: ${t("frame.unfilter")}`}
          className={cn("flex h-6 min-w-0 cursor-pointer items-center gap-1.5 rounded-app-badge bg-app-soft px-1.5 font-medium text-app-fg2 text-app-sm hover:text-app-fg", focus)}
          onClick={() => store(projectKey, "")}
          title={t("frame.unfilter")}
          type="button"
        >
          <ProjectMark name={project} />
          <span className="min-w-0 truncate">{project}</span>
          <X className="size-2.75 shrink-0" />
        </button>
      )}
      {children}
    </header>
  );
}

function PhoneTop({ frame, project, pop, setPop, onSearch, onIdea, title, tight, children }: Parts & { tight?: boolean; children?: ReactNode }) {
  return (
    <header className="flex h-app-top shrink-0 items-center ps-4 pe-1">
      {title ? (
        <>
          <h1 className="shrink-0 font-semibold text-app-xl">{title}</h1>
          {/* What the page is filtered by, which no bar says here. */}
          {project && (
            <button
              aria-label={`${t("frame.projects")}: ${project}`}
              className={cn("ms-1 flex h-app-touch cursor-pointer", tight ? "shrink-0" : "min-w-7", "items-center gap-1.25 px-1 font-medium text-app-fg2 text-app-sm", focus)}
              data-phone-project=""
              type="button"
              {...toggles(pop, "projects", setPop)}
            >
              <ProjectMark name={project} />
              {!tight && <span className="min-w-0 truncate">{project}</span>}
            </button>
          )}
        </>
      ) : (
        <button
          className={cn("flex h-app-touch min-w-0 cursor-pointer items-center gap-1.75 font-semibold text-app-xl", focus)}
          type="button"
          {...toggles(pop, "projects", setPop)}
        >
          {project ? <ProjectMark name={project} /> : <KamarMark className="size-5" />}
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
  "relative flex h-full min-w-0 cursor-pointer flex-col items-center justify-center gap-0.75 text-app-sm text-app-mut aria-[current=page]:font-medium aria-[current=page]:text-app-fg aria-expanded:text-app-fg [&>svg]:size-5";

function Tabs({ frame, waiting, pages, path, pop, setPop }: Parts) {
  const under = pages.filter((p) => !tabs.includes(p.name));
  return (
    <nav aria-label={t("frame.pages")} className="shrink-0 border-app-line border-t bg-app-bg pb-[env(safe-area-inset-bottom)]">
      <div className="grid h-app-tabs grid-cols-5">
        {pages
          .filter((p) => tabs.includes(p.name))
          .map((p) => (
            <a aria-current={p.has(path) ? "page" : undefined} className={cn(tab, focus)} data-page={p.name} key={p.name} {...link(p.to)}>
              <p.icon />
              <span className="max-w-full truncate">{t(`frame.${p.name}`)}</span>
              {p.name === "inbox" && <Waits className="absolute start-[calc(50%+4px)] top-1 h-4 min-w-4 px-1.25" n={waiting} />}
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
          {...contextMenu(name ? projectMenu(name) : null)}
        >
          <ProjectMark name={name} />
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

// Popped is what a button of the foot opens over it, or at the foot of a phone. It takes at most what there is from the
// top of the window to its button, which depends on how much the foot holds, and scrolls inside.
function Popped({ label, phone, wide, children }: { label: string; phone: boolean; wide?: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const [room, setRoom] = useState<number>();
  useLayoutEffect(() => {
    if (phone) return;
    const measure = () => setRoom(Math.floor(ref.current!.parentElement!.getBoundingClientRect().top) - 16);
    measure();
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  });
  return (
    <div
      aria-label={label}
      className={cn(
        "z-40 animate-app-pop overflow-y-auto rounded-app-main border border-app-line bg-app-card text-app text-app-fg shadow-app-pop motion-reduce:animate-none",
        phone ? "fixed inset-x-2 bottom-[calc(8px+env(safe-area-inset-bottom))] max-h-[80dvh]" : "absolute start-0 bottom-full mb-2 w-app-panel overscroll-contain",
        wide && "pt-3.5 pb-2",
      )}
      data-pop=""
      ref={ref}
      role="region"
      style={phone ? undefined : { maxHeight: room }}
    >
      {children}
    </div>
  );
}

// NewShell is the frame of the app: the bar, or on a phone the top and the tabs, around one page. All it draws
// comes in one answer, and it stays while the pages change. away says kamar did not answer as the app opened.
export function NewShell(props: ShellProps) {
  const projects = useKept<FrameData>("/frame", often).data?.projects;
  const logos = useMemo(() => Object.fromEntries((projects ?? []).map((p) => [p.name, p.logo])), [projects]);
  return (
    <Logos.Provider value={logos}>
      <Shell {...props} />
    </Logos.Provider>
  );
}

interface ShellProps {
  pages?: AppPage[];
  away?: boolean;
}

function Shell({ pages = appPages, away }: ShellProps) {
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
  // An address of before opens where the table of them says, under the window when it is open.
  const old = movedTo(address);
  const went = settingsMoved(all + hash) ?? (old === address ? undefined : old);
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
  const moved = over(went ?? page?.whole?.moved?.(address));
  const whole = page?.to === path && !moved ? page.whole : undefined;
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
  // The bar has what waits and what is under way on every page: behind the page that is open, and less often than on its own.
  const board = useKept<Board>(asks === "/board" || loaded.fresh ? "/board" : null, asks === "/board" ? often : seldom).data;
  const inbox = useInbox(board).length;
  const waiting = board ? inbox : frame.waiting;
  // A work opens beside the page, by the address, and the first of the inbox by itself where there is room.
  const named = whole?.useBeside ? query("work") : "";
  const work = named || (!phone && asked.data !== undefined && whole?.first?.(asked.data as never, project)) || "";
  const split = !!whole?.first && !phone;
  // The inbox is always gone through; other pages when the address says so, which has all the room.
  const asksReview = !!named && query("review") === "1";
  const reviewing = !!work && (!!whole?.first || asksReview);
  const large = !!named && !!cameFrom(address);
  const [wide, setWide] = useState(false);
  useLayoutEffect(() => setWide((asksReview || large) && !whole?.first), [asksReview, large, !named, !whole?.first]);
  const widen = (to: boolean) => {
    if (large && !to) navigate(notLarge(all) + hash, true, history.state);
    setWide(to);
  };
  useEffect(() => {
    if (named) setNoting("");
  }, [named]);
  const full = !!work && wide && !phone && !split;
  const middle = !!whole?.middle?.(address);
  useAround(path, waiting, loaded.fresh ? !!frame.paused : undefined, () => note("idea"));
  useAhead(
    [...new Set([...pages.flatMap((p) => (p.whole && p.whole !== whole ? [pathOf(p.whole, "")] : [])), windowPath])].filter((p) => p !== "/board"),
    loaded.fresh,
  );
  usePop(!!pop, () => setPop(""));
  useEffect(() => setPop(""), [path, phone, settings]);
  const calm = !noticesIn(frame);
  useEffect(() => setPop((now) => (calm && now === "alerts" ? "" : now)), [calm]);
  // An idea is noted beside the board, where it goes, and what is taught beside the brain: leaving the page closes its panel.
  // One noted as the app opens goes there first, which this path does not say yet.
  useEffect(() => setNoting((now) => (now && location.pathname !== homeOf(now) ? "" : now)), [path]);
  const search = () => {
    setPop("");
    setSearching(true);
  };
  const note = (what: Writing) => {
    setPop("");
    // The board keeps the view and the filter it has in its address, and so does the brain.
    if (path !== homeOf(what) || named) navigate(what === "teach" && path === brainHome ? brainAddress(askOf(address)) : homeOf(what));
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
      </Message>
    );
  // What is shown is old when kamar answers with an error, and not only when it does not answer.
  const failed = loaded.error || (asked.data !== undefined && asked.error);
  const top = asked.data !== undefined && whole?.top?.(asked.data as never, frame);
  const head = phone && asked.data !== undefined && whole?.phoneHead?.(asked.data as never, address);
  const parts: Parts = {
    frame,
    waiting,
    works: board
      ? shownIn(ofProject(board, project), "working").filter((p) => (p.column === "working" ? p.card.state !== "queued" : p.column === "waiting" && asksUser(p.card)))
      : [],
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
      {head ||
        (phone ? (
          <PhoneTop {...parts} tight={whole?.phoneTop === "words"}>
            {whole?.phoneTop && top}
          </PhoneTop>
        ) : (
          <Bar {...parts} />
        ))}
      <main
        className={cn("app-main flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-app-bg text-app", !phone && "my-2 me-2 rounded-app-main border border-app-line shadow-app")}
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
        <div
          className="relative flex min-h-0 flex-1"
          // What opens covers the right of the board, and that of a page of before, which has a panel of its own there.
          data-over={((!whole || page?.name === "board") && !phone && !full) || undefined}
          data-vault={(middle && !phone && !full) || undefined}
        >
          <div
            className={cn(
              middle ? "contents" : cn("flex min-w-0 flex-col overflow-y-auto", split && work ? "w-93 shrink-0 border-app-line border-e max-[1180px]:w-77.5" : "flex-1", rise),
              full && "hidden",
            )}
            key={path}
          >
            <PageBoundary at={path}>
              <Suspense fallback={<Loading />}>
                {whole ? <WholePage frame={frame} key={path} loaded={asked} path={asks!} whole={whole} /> : !moved && (page?.whole?.own?.(path) ?? <NotFound />)}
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
              setWide={widen}
              use={whole!.useBeside!}
              wide={wide && !split}
            />
          )}
          <Idea noting={noting === "teach" ? "" : noting} onClose={() => setNoting("")} phone={phone} projects={frame.projects} />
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
      <LogoWindow phone={phone} />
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
