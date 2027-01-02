import { ArrowUp, CirclePlus, CornerDownLeft, FileQuestion, GitMerge, GitPullRequest, KeyRound, LoaderCircle, PlugZap, RotateCcw, Trash2, Undo2 } from "lucide-react";
import { Fragment, lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { PageBoundary } from "~/components/PageBoundary";
import { stopTask } from "~/components/work/StopTask";
import { toast } from "~/components/Toast";
import { duplicateTask } from "~/data/act";
import { again, answers, load, peek, useData } from "~/data/api";
import { isAuto, type Auto } from "~/data/auto";
import { goesIn, type Board, type BoardIssue, type BoardWait, type BoardWork, type Placed } from "~/data/board";
import { setDraft, useDraft } from "~/data/drafts";
import { backFrom, isNote, tabbed } from "~/data/brainPage";
import { projectOf, repoName, type FrameData, type FrameProject } from "~/data/frame";
import { isThing } from "~/data/history";
import { taskOf, type IdeaView, type IssueView } from "~/data/own";
import { workHere } from "~/data/prs";
import { codePath, inboxHome, itemOf, logPath, pullOf, workOf, workPath, type Work } from "~/data/whole";
import type { ProposalView } from "~/data/proposals";
import type { PullQuestion } from "~/data/work";
import { t } from "~/i18n";
import { useShortcuts } from "~/lib/keyboard";
import { cn } from "~/lib/utils";
import { navigate, query } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { ago, titled } from "~/work/format";
import { AutoPanel } from "./AutoPanel";
import { isPlace, onBoard, type Around, type Beside, type Place } from "./beside";
import { Clock, MachineOf, Ref } from "./BoardBits";
import { answerText, answerWith, leaveIt, publishAgain, tryAgain, type Action } from "./boardActions";
import { Code } from "./Code";
import { Answered } from "./Editable";
import { ItemPanel } from "./ItemPanel";
import { Loading } from "./Loading";
import { ask, hold, land, surely, type Sure } from "./land";
import { settle } from "./inboxView";
import { asLarge, cameFrom } from "./large";
import { aside, focus, headline, mainButton as main, plainButton as plain, rise, roomyBody, roomySide, roomyText } from "./look";
import { NotePanel } from "./NotePanel";
import { ProjectMark } from "./ProjectMark";
import { dropWait } from "./waitActions";
import { Demoted, Unsent, WaitRail, WaitText } from "./WaitParts";
import type { Whole } from "./pages";
import { footRow, leaveField, OnGitHubLink, PanelFoot, PanelTop, useFocusBack } from "./PanelTop";
import { ThingPanel, type Unanswered } from "./ThingPanel";
import { AskBrief, OnGitHub, Talk } from "./PullParts";
import { noteWith } from "./noting";
import { askedAfter, labelOf } from "./short";
import { pullStanding, StateIcon, taskStanding, type Standing } from "./StateIcon";
import {
  askChanges,
  asksOf,
  changesKey,
  choicesOf,
  decide,
  deedsOf,
  goesInOf,
  giveSecret,
  goWithout,
  inWords,
  lackOf,
  nextOf,
  optionsOf,
  pullActions,
  sendsBack,
  start,
  targetOf,
  tell,
  waitOf,
  type Deed,
} from "./workActions";
import { Ask, field, H3, Notes, Proofs, Rail, Rounds, RoundsRail, Secret, Summary, tabsOf, Unread, type Choose, type Tab } from "./WorkParts";

// The session loads apart, so as not to weigh on the rest of the app.
const session = () => import("~/components/work/TaskSession");
const TaskSession = lazy(session);

const itemStanding: Record<string, Standing | undefined> = { idea: { state: "idea", place: "ideas" }, issue: { state: "issue", place: "issues" } };

interface Props {
  id: string;
  // beside is what the page it opens on gives it, and reviewing says the user goes through what waits.
  beside: Beside;
  reviewing: boolean;
  // first is the tab it opens at.
  first?: Tab;
  frame: FrameData;
  phone: boolean;
  wide: boolean;
  setWide: (wide: boolean) => void;
}

// OpenWork is the panel with what its page gives it, by the project of the bar and what the address says.
export function OpenWork({
  data,
  failed,
  use,
  around,
  ...rest
}: Omit<Props, "beside" | "id" | "frame"> & { data: unknown; failed?: Unanswered; use: NonNullable<Whole["useBeside"]>; around: Around }) {
  const useBeside = use;
  const { closed, address, ...own } = useBeside(data as never, around);
  // From a note to its work and from a work to a note, closing goes back to the other, on every page.
  const back = backFrom(around.address);
  const beside: Beside = {
    ...own,
    closed: back ?? cameFrom(around.address) ?? closed,
    address: (p, reviewing) => asLarge(address(p, reviewing), around.address),
  };
  if (isNote(around.id))
    return <NotePanel address={around.address} beside={beside} frame={around.frame} id={around.id} phone={rest.phone} setWide={rest.setWide} wide={rest.wide} />;
  if (isThing(around.id))
    return <ThingPanel address={around.address} beside={beside} failed={failed} id={around.id} key={around.id} phone={rest.phone} setWide={rest.setWide} wide={rest.wide} />;
  if (isAuto(around.id))
    return <AutoPanel beside={beside} data={data as Auto | undefined} failed={failed} id={around.id} phone={rest.phone} setWide={rest.setWide} wide={rest.wide} />;
  return <WorkPanel {...rest} beside={beside} frame={around.frame} id={around.id} />;
}

// WorkPanel is a piece of work, open at the right of a page, on all of it or on all of a phone: drawn whole from one
// answer, with its code and its session asked for behind it.
export function WorkPanel({
  id,
  beside: { page, known, at: found, list, review, address, closed, seen, split: beside },
  reviewing,
  first = "summary",
  frame,
  phone,
  wide,
  setWide,
}: Props) {
  const item = useMemo(() => itemOf(id), [id]);
  const path = workPath(id);
  const { data, error, status } = useData<Work | IdeaView | IssueView | ProposalView>(path);
  const work = item ? undefined : (data as Work | undefined);
  const view = item && (data as IdeaView | IssueView | ProposalView | undefined);
  // An issue with a task is that task's work by now, wherever it lives.
  const runs = view && "ref" in view ? taskOf(view)?.id : undefined;
  useEffect(() => {
    if (runs) navigate(workHere(runs), true);
  }, [runs]);
  const waits = work?.task?.state === "backlog" ? work.task : undefined;
  // The field of what it has to do stays under the user while they write, also when the work starts meanwhile.
  const [writes, setWrites] = useState<string>();
  const words = waits ?? (work?.task && work.task.id === writes ? work.task : undefined);
  // The board is what knows of an idea or an issue on any page, and of what a work can go behind: the others have only work.
  const { data: board, error: unread } = useData<Board>(item || waits ? "/board" : null);
  const place = found ?? (item && onBoard(board, id, frame));
  const placed = place?.placed;
  const [tab, setTab] = useState<Tab>(first);
  const body = useRef<HTMLDivElement>(null);
  const strip = useRef<HTMLDivElement>(null);

  const at = list.findIndex((p) => isPlace(p, id));
  const open = (p: Place) => navigate(address(p, reviewing), true);
  const stepped = useRef(false);
  const step = (by: number) => {
    const to = at < 0 ? undefined : list[at + by];
    if (!to) return;
    stepped.current = true;
    open(to);
  };
  const close = () => navigate(closed);
  const split = !!beside && !phone;
  // Beside the list of the inbox there is always something open, unless it was opened from a note, which comes back.
  const stays = split && closed === inboxHome;

  // Going through what waits, each one decided gives way to the next, whether the user decided it here or it left by itself.
  // decided are those kamar took, which may still wait: a pull request is there until kamar reads it again from GitHub.
  const decided = useRef(new Set<string>());
  const was = useRef<{ id: string; at: number }>(undefined);
  const waiting = reviewing ? review : [];
  const here = waiting.findIndex((p) => isPlace(p, id));
  if (here >= 0) was.current = { id, at: here };
  // Of what is open, something else may still wait, such as merging it once its decisions are settled: with nothing else
  // left, that is what comes next.
  const pass = (more = false) => {
    const left = (from: number) => waiting.slice(from).find((p) => !isPlace(p, id) && !decided.current.has(p.id));
    const to = left(here < 0 ? (was.current?.at ?? 0) : here + 1) ?? left(0);
    if (to) return open(to);
    if (more) return;
    // The inbox says by itself that nothing is left in it.
    if (page !== "inbox") toast(t("detail.reviewed"));
    close();
  };
  // What was not in the inbox as it opened there, as something settled today, is there to be read.
  const gone = reviewing && known && here < 0 && (page !== "inbox" || was.current?.id === id);
  useEffect(() => {
    if (gone) pass();
  }, [gone, id]);
  // done follows what the user decided: the next one, or the page again. It may come once they passed to another.
  const shown = useRef<string>(undefined);
  useLayoutEffect(() => {
    shown.current = id;
    return () => {
      shown.current = undefined;
    };
  }, [id]);
  const done = (taken = false) => {
    if (taken) {
      decided.current.add(place?.id ?? id);
      if (page === "inbox") settle(place?.id ?? id, placed);
    }
    if (shown.current !== id) return;
    if (reviewing) pass();
    else close();
  };

  useEffect(() => setTab(first), [id, first]);
  // In braces: a browser whose scrollTo gives a promise would have React take it for the effect's cleanup.
  useEffect(() => {
    body.current?.scrollTo?.(0, 0);
  }, [id, tab]);
  // A page that makes room for the panel has what is open come back into sight. The board is covered and does not move: only
  // its column goes to one that is out of it, or that the user passed to from the panel.
  useEffect(() => {
    if (wide || phone || !known) return;
    const card = document.querySelector(seen);
    const all = card?.closest("[data-board]");
    if (all && !stepped.current && isInSight(card!)) return;
    stepped.current = false;
    const left = all?.scrollLeft;
    card?.scrollIntoView?.({ block: "nearest" });
    if (all && left !== undefined) all.scrollLeft = left;
  }, [id, wide, phone, known, seen]);
  const near = [list[at - 1], list[at + 1]].map((p) => (p && at >= 0 && !isThing(p.id) && !isNote(p.id) && workPath(p.id)) || "").join(" ");
  const code = work && tabsOf(work).some((x) => x.tab === "changes") ? codePath(work) : undefined;
  const log = work?.task?.started ? logPath(work.task.id) : undefined;
  const drawn = !!data || path === null;
  // What GitHub has of its pull request comes the last.
  const [behindIn, setBehindIn] = useState("");
  // Those beside it come first, so that passing to them shows no wait; then its code and its session.
  useEffect(() => {
    if (!drawn) return;
    let left = false;
    void (async () => {
      await Promise.all(near.split(" ").filter(Boolean).map(load));
      if (left) return;
      if (log) void session();
      for (const path of [code, log]) if (path && !left) await load(path);
      if (!left) setBehindIn(id);
    })();
    return () => {
      left = true;
    };
  }, [drawn, near, code, log, id]);

  const behind = placed?.column === "issues" && placed.card.starts === "after" ? placed.card.after : undefined;
  // What did not work out is left as it is from where it waits for the user to see it.
  const leaves = placed?.column === "ended" && placed.card.kind === "failed" && !placed.card.publishing;
  const deeds: Deed[] = work ? [...deedsOf(work, !!behind), ...(leaves ? (["leave"] as const) : [])] : [];
  // Once the last decision that waited is settled, what waits next takes its place; opened to look at, it stays.
  // With taken kamar has it already, though the board may say for a while that it waits.
  // One sent back to its task waits no more until that ends.
  const settled = ({ talked = false, taken = false, back = false } = {}) => {
    const waits = waiting.flatMap(({ placed: p }) => (p?.column === "waiting" && workOf(p) === id ? [p.card] : []));
    if (!waits.some((w) => w.decisions) || shown.current !== id) return;
    const more = !talked && !back && waits.some((w) => w.kind !== "decisions");
    if (talked) decided.current.add(id);
    if (taken && !more && page === "inbox") settle(id);
    pass(more);
  };
  const choose = (q: PullQuestion, i: number) => {
    const o = choicesOf(work!.decisions!, q)[i];
    // Without its decisions, one that goes in on its own waits for nobody.
    const still = (card: BoardWait) => card.kind !== "decisions" && !goesIn({ ...card, decisions: undefined });
    const alone = !(peek("/board").data as Board | undefined)?.waiting.some((card) => still(card) && workOf({ column: "waiting", card }) === id);
    if (o && decide(work!.decisions!, q, o, alone)) settled({ talked: o.do === "talk", back: sendsBack(work!.decisions!, q, o) });
  };
  const tabs = work ? tabsOf(work) : [];
  // One the address names changes with it, for coming back from a note to be at the same.
  const turnTo = (to: Tab) => {
    if (query("tab")) navigate(tabbed(location.pathname + location.search, to), true);
    setTab(to);
  };
  const now = tabs.some((x) => x.tab === tab) ? tab : "summary";
  const inSession = now === "session";
  // Where they do not all fit, as on a phone, the open one is in the middle, so that those beside it are seen.
  useEffect(() => {
    const open = strip.current?.querySelector('[aria-selected="true"]')?.getBoundingClientRect();
    if (!strip.current || !open) return;
    const all = strip.current.getBoundingClientRect();
    strip.current.scrollLeft += open.left + open.width / 2 - all.left - all.width / 2;
  }, [id, now, tabs.length]);
  // pick takes an option of what the Summary asks, which is where they are seen.
  const pick = (i: number) => {
    if (!work || now !== "summary") return;
    const task = work.task;
    if (!isAsked(work)) {
      const q = nextOf(work.decisions);
      return q && choose(q, i);
    }
    const o = task && optionsOf(task)[i];
    if (!o || o.off) return;
    answerWith({ ...waitOf(task), no_agent: !task.can_go_on }, o);
    if (o.does !== "look") done();
  };
  useShortcuts([
    { keys: "j", run: () => step(1) },
    { keys: "k", run: () => step(-1) },
    { keys: "f", run: () => !phone && !split && setWide(!wide) },
    { keys: "escape", run: () => !stays && close() },
    ...[0, 1, 2, 3].map((i) => ({ keys: String(i + 1), run: () => pick(i) })),
  ]);
  useFocusBack();

  const repo = work?.task?.repo ?? work?.pull?.pull.split("#")[0];
  const named = place?.project || (repo ? projectOf(frame.projects, repo) : "");
  const read = work?.task ? taskStanding(work.task, work.went_in) : work?.pull ? pullStanding({ ...work.pull, own: work.own }) : item && itemStanding[item.is];
  // A card of the board does not know that a pull request with no task is the user's own, nor the review of one how it stands.
  const standing: Standing | undefined = !place?.standing || (place.standing.state === "other" && read?.state === "review") ? read : place.standing;
  const closedPull = !!work && !work.task && work.pull?.state === "closed";
  const own = standing?.state === "review" && place?.standing?.state === "other" ? t("frame.state.review") : undefined;
  // On the board, how it stands says more than its column does, but for a pull request, which is there while it waits for
  // nobody.
  const where =
    own ??
    (page !== "board" || standing?.state === "review" ? place?.where : undefined) ??
    (standing ? stateSays(standing, closedPull) : page !== "board" && page !== "inbox" && !item ? t(`frame.${page}`) : undefined);
  const openWork = (to: string) => navigate(workHere(to), true);
  // What an idea or an issue becomes opens in its place, and one dropped leaves it.
  const follows = (a: Action): Action => ({
    ...a,
    run: async () => {
      const to = await a.run();
      if (shown.current !== id) return;
      if (a.does === "drop") done();
      else if (item && typeof to === "string") openWork(to);
    },
  });
  // The foot has the merge.
  const ofPlace = place?.actions?.() ?? [];
  const actions = [...ofPlace, ...(work ? pullActions(work) : []).filter((a) => !ofPlace.some((o) => o.does === a.does))]
    .filter((a) => a.does !== "open" && a.does !== "merge" && a.does !== "leave")
    .map(follows);
  const full = (wide || split) && !phone;
  const on = work && pullOf(work);
  const title = unmarked(work?.task?.task ?? work?.pull?.title ?? placed?.card.title ?? place?.title ?? "");
  const ref = work?.task?.issue ?? (on && `PR ${on.number}`) ?? (item?.is === "issue" ? item.ref : undefined);
  return (
    <aside
      aria-label={title || t("detail.data")}
      className={cn("flex min-w-0 flex-col bg-app-bg text-app text-app-fg", aside(phone, full))}
      data-panel="work"
      data-split={split || undefined}
      data-wide={full || undefined}
      data-work={id}
      onKeyDown={leaveField}
    >
      <PanelTop
        actions={actions}
        at={at}
        close={close}
        github={on?.url}
        n={list.length}
        page={page}
        phone={phone}
        setWide={setWide}
        split={split}
        standing={standing}
        stays={stays}
        step={step}
        title={{ ref, is: titled(title, ref) }}
        where={where}
        with={reviewing && page !== "inbox" && t("detail.reviewing")}
        wide={wide}
      />
      {!data && error ? (
        <Failed path={status === 404 ? undefined : path!} why={status === 404 ? t(item?.is === "wait" ? "own.wait.gone" : "detail.gone") : error} />
      ) : item && (view || placed) ? (
        <Answered.Provider value={answers(path, view)}>
          <ItemPanel board={board} done={done} frame={frame} full={full} item={item} key={id} open={openWork} phone={phone} placed={placed} reviewing={reviewing} view={view} />
        </Answered.Provider>
      ) : item?.is === "wait" && !path && board ? (
        // Only the board has a setup that waits: once it is decided, nothing else is to come.
        <Failed why={t("own.wait.gone")} />
      ) : item?.is === "wait" && !path && unread ? (
        <Failed path="/board" why={unread} />
      ) : !work && !place ? (
        <Loading />
      ) : (
        // The session goes by under its tabs, and its data stay where they are with the others.
        <div className={cn("flex min-h-0 flex-1", inSession ? "overflow-hidden" : "overflow-y-auto", full && roomyBody)} data-work-body="" ref={body}>
          <div className={cn("min-w-0 flex-1", inSession ? "flex min-h-0 flex-col self-stretch" : full && "@max-[860px]:w-full @max-[860px]:flex-none")}>
            <div className={cn("px-5 pt-1.5 pb-2.5 phone:px-4", inSession && "shrink-0 pb-0", full && roomyText, rise)} key={id}>
              <Head beside={full} phone={phone} project={named} projects={frame.projects} title={place?.title} work={work} />
              {tabs.length > 1 && (
                // The first one starts where the title does. Those that do not fit go out by the edges of the panel.
                <div
                  className="-mx-5 mt-4 mb-4.5 flex gap-0.5 overflow-x-auto px-5 phone:-mx-4 phone:mt-3 phone:mb-3.5 phone:px-4 [scrollbar-width:none]"
                  ref={strip}
                  role="tablist"
                >
                  {tabs.map((x) => (
                    <button
                      aria-selected={x.tab === now}
                      className={cn("group flex shrink-0 cursor-pointer items-center rounded-app-row phone:h-app-touch", focus, "focus-visible:-outline-offset-2")}
                      data-work-tab={x.tab}
                      key={x.tab}
                      onClick={() => turnTo(x.tab)}
                      role="tab"
                      type="button"
                    >
                      <span className="flex h-7 items-center gap-1.5 whitespace-nowrap rounded-app-row px-2 text-app-md text-app-mut group-hover:bg-app-hov group-hover:text-app-fg group-aria-selected:bg-app-sel group-aria-selected:font-medium group-aria-selected:text-app-fg phone:h-9">
                        {t(`detail.tab.${x.tab}`)}
                        {!!x.n && <span className="font-normal text-app-mut text-app-sm tabular-nums">{x.n}</span>}
                      </span>
                    </button>
                  ))}
                </div>
              )}
              {work?.task && !inSession && (
                <>
                  {!words && <Unsent task={work.task} />}
                  {waits && <Demoted board={board} task={waits} />}
                </>
              )}
              {work && !inSession && (
                <Body
                  github={behindIn === id}
                  behind={behind}
                  card={cardOf(work, placed)}
                  choose={choose}
                  deeds={deeds}
                  done={done}
                  go={turnTo}
                  id={id}
                  pick={pick}
                  settled={(taken) => settled({ taken })}
                  tab={now}
                  todo={
                    words && (
                      <Answered.Provider value={answers(path, data)}>
                        <WaitText key={words.id} task={words} writes={(now) => setWrites(now ? words.id : undefined)} />
                      </Answered.Provider>
                    )
                  }
                  work={work}
                />
              )}
              {work && !full && now === "summary" && (
                <div className="pb-5">
                  <H3>{t("detail.data")}</H3>
                  <Rail
                    project={named}
                    projects={frame.projects}
                    state={standing && <State closed={closedPull} standing={standing} />}
                    waits={waits && <WaitRail board={board} frame={frame} task={waits} />}
                    work={work}
                  />
                </div>
              )}
            </div>
            {work?.task && inSession && (
              <PageBoundary at={id}>
                <Suspense fallback={<Loading />}>
                  <TaskSession quiet task={work.task} />
                </Suspense>
              </PageBoundary>
            )}
          </div>
          {work && full && (
            <div className={cn(roomySide, inSession && "@max-[860px]:hidden")} data-beside="">
              <H3>{t("detail.data")}</H3>
              <Rail
                project={named}
                projects={frame.projects}
                state={standing && <State closed={closedPull} standing={standing} />}
                waits={waits && <WaitRail board={board} frame={frame} task={waits} />}
                work={work}
              />
              {work.task && <RoundsRail go={tabs.some((x) => x.tab === "rounds") ? () => turnTo("rounds") : undefined} task={work.task} />}
            </div>
          )}
        </div>
      )}
      {work && deeds.length > 0 && <Foot deeds={deeds} done={done} full={full} key={id} project={frame.projects.find((p) => p.name === named)} reviewing={reviewing} work={work} />}
    </aside>
  );
}

// isInSight says that some of a card is seen in what scrolls it.
function isInSight(card: Element) {
  const [its, all] = [card, card.closest("[data-scrolls], [data-board]")!].map((e) => e.getBoundingClientRect());
  return its.bottom > all.top && its.top < all.bottom;
}

// stateSays is how what is open stands, in words.
const stateSays = (standing: Standing, closed?: boolean) =>
  t(closed ? "board.closed" : standing.state === "running" ? `board.now.${standing.phase || "setup"}` : `frame.state.${standing.state}`);

function State({ standing, closed }: { standing: Standing; closed?: boolean }) {
  return (
    <>
      <StateIcon standing={standing} />
      {stateSays(standing, closed)}
    </>
  );
}

// cardOf is a running task as its card, for what the board and the panel show the same.
const cardOf = ({ task }: Work, placed?: Placed): BoardWork =>
  placed?.column === "working"
    ? { ...placed.card, state: task?.state === "stopping" ? "stopping" : placed.card.state, phase: task?.phase ?? placed.card.phase }
    : { task: task?.id, title: task?.task || "", state: task?.state === "stopping" ? "stopping" : "running", phase: task?.phase, additions: 0, deletions: 0 };

// Failed says why there is nothing to show. path is what to ask for again; without it, what was open is there no more.
function Failed({ path, why }: { path?: string; why: string }) {
  const Icon = path ? PlugZap : FileQuestion;
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center text-app-mut" role="alert">
      <Icon className="size-5" />
      <p>{path ? <Unread why={why} /> : why}</p>
      {path && (
        <button className={cn(plain, focus)} onClick={() => again(path)} type="button">
          {t("gate.retry")}
        </button>
      )}
    </div>
  );
}

interface HeadProps {
  work?: Work;
  title?: string;
  project: string;
  projects: FrameData["projects"];
  phone: boolean;
  // beside says the data go beside it where there is room.
  beside: boolean;
}

// Head is the title, and under it what the data say of it where they are not beside.
function Head({ work, title: named = "", project, projects, phone, beside }: HeadProps) {
  const { task, pull } = work ?? {};
  const on = work && pullOf(work);
  const asks = task && isAsked({ task });
  const title = (task && asks && (task.secret ? t("detail.secretTitle") : (asksOf(task)?.question ?? task.question))) || task?.task || pull?.title || named;
  const since = task?.ended ?? pull?.created;
  return (
    <>
      <h2 className={headline}>{titled(unmarked(title), task?.issue)}</h2>
      <div className={cn("mt-2.5 flex items-center gap-3", beside && "@min-[860px]:hidden")} data-about="">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3.5 gap-y-1.5 text-app-md text-app-mut">
          {(on || project) && (
            <span className="flex min-w-0 max-w-full items-center gap-1.5">
              {project ? <ProjectMark name={project} /> : <GitPullRequest className="size-3.5 shrink-0" />}
              {on ? (
                <span className="flex min-w-0" data-pull-of="">
                  <span className="min-w-0 truncate" data-repo="" title={on.repo}>
                    {repoName(projects, on.repo)}
                  </span>
                  <span className="shrink-0 whitespace-pre"> · PR {on.number}</span>
                </span>
              ) : (
                <span className="min-w-0 truncate">{project}</span>
              )}
            </span>
          )}
          {task?.issue && <Ref card={{ issue: task.issue, issue_kind: task.issue_kind }} />}
          {!task && pull && <span>{pull.author}</span>}
          {task && <MachineOf always machine={task.machine || "server"} />}
          {task?.state === "running" ? <Clock since={task.started} /> : since && <span>{ago(since)}</span>}
        </div>
        {phone && on?.url && <OnGitHubLink short to={on.url} />}
      </div>
    </>
  );
}

interface BodyProps {
  id: string;
  // github says what GitHub has of its pull request can be asked for.
  github: boolean;
  work: Work;
  deeds: Deed[];
  tab: Tab;
  card: BoardWork;
  // behind are the works it starts after.
  behind?: BoardIssue["after"];
  go: (tab: Tab) => void;
  pick: (i: number) => void;
  done: (taken?: boolean) => void;
  choose: Choose;
  settled: (taken: boolean) => void;
  todo?: ReactNode;
}

// isAsked says whether a task waits for an answer or a key, which its Summary asks for in place of the rest.
const isAsked = ({ task }: Work) => !!task && (task.state === "waiting" || !!asksOf(task));

function Body({ id, github, work, deeds, tab, card, behind, todo, go, pick, done, choose, settled }: BodyProps) {
  const { task, pull } = work;
  if (tab === "talk" && pull) return <Talk key={pull.pull} own={!!task || !!work.own} pull={pull} />;
  if (tab === "proofs" && task) return <Proofs task={task} />;
  if (tab === "rounds" && task) return <Rounds task={task} />;
  if (tab === "changes") return <Code key={codePath(work)} path={codePath(work)!} running={task?.state === "running"} />;
  if (task && isAsked(work))
    return (
      <>
        {task.state === "waiting" && task.secret ? <Key done={done} key={task.id} task={task} /> : <Ask pick={pick} task={task} />}
        {work.notes && <Notes notes={work.notes} />}
      </>
    );
  return (
    <>
      <Summary behind={behind} card={card} choose={choose} deeds={deeds} go={go} settled={settled} todo={todo} work={work} />
      {pull && (pull.state === "open" || pull.state === "draft") && (
        <>
          <AskBrief id={id} pull={pull} />
          {github && <OnGitHub pull={pull} />}
        </>
      )}
    </>
  );
}

// The key a task lacks is written in the panel and saved from its foot, and forgotten as it leaves: only these two hold it.
const secretForm = "work-secret";

function Key({ task, done }: { task: NonNullable<Work["task"]>; done: (taken?: boolean) => void }) {
  const [value, setValue] = useState("");
  const busy = useRef(false);
  const save = async () => {
    if (!value.trim() || busy.current) return;
    busy.current = true;
    // It stays in its field until kamar has it: one it did not take is not to be pasted again.
    if (await giveSecret(task, value)) {
      setValue("");
      done(true);
    }
    busy.current = false;
  };
  return (
    <form
      id={secretForm}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <Secret set={setValue} task={task} value={value} />
    </form>
  );
}

interface FootProps {
  work: Work;
  deeds: Deed[];
  // project is the one of the work, when kamar knows it.
  project?: FrameProject;
  full: boolean;
  reviewing: boolean;
  done: (taken?: boolean) => void;
}

// Foot is what can be done with the work as it stands, always in sight.
function Foot({ work, deeds, project, full, reviewing, done }: FootProps) {
  const { task } = work;
  const [asking, setAsking] = useState(false);
  const [sure, setSure] = useState<Sure>();
  const [busy, setBusy] = useState(false);
  const key = changesKey(work);
  const text = useDraft(key);
  const has = (d: Deed) => deeds.includes(d);
  const goesIn = goesInOf({ ...work, waits_turn: work.pull?.waits_turn });
  const run = async (what: () => Promise<unknown>, then?: () => void) => {
    if (busy) return;
    setBusy(true);
    if (await what()) then?.();
    setBusy(false);
  };
  // The foot leaves as the merge shows, and a yes it takes then is asked for in a window.
  const here = useRef(true);
  useEffect(() => {
    here.current = true;
    return () => {
      here.current = false;
    };
  }, []);
  const doMerge = (yes = false) =>
    run(
      async () => {
        const on = targetOf(work);
        const out = await land(on, yes);
        if (typeof out === "object") {
          if (here.current) setSure(out);
          else ask({ on, why: out });
        } else if (out !== "refused" && here.current) setSure(undefined);
        return out === "merged" || (out === "waits" && reviewing);
      },
      () => done(true),
    );
  // Buttons whose words do not fit in equal parts of a phone's width take what each needs, in two lines if they must.
  const uneven = "flex-wrap phone:[&>*]:flex-[1_0_auto]";
  const write = (hint: string, send: () => void) => ({
    "aria-label": hint,
    onChange: (e: { target: { value: string } }) => setDraft(key, e.target.value),
    onKeyDown: (e: KeyboardEvent) => {
      if (e.key !== "Enter" || e.nativeEvent.isComposing || !(e.metaKey || e.ctrlKey)) return;
      e.preventDefault();
      send();
    },
    placeholder: hint,
    value: text,
  });
  const sendChanges = () =>
    run(
      () => askChanges(work),
      () => {
        setAsking(false);
        done(true);
      },
    );

  let shown: ReactNode;
  if (sure)
    shown = (
      <div data-confirm="" role="alert">
        <p className="mb-2 wrap-anywhere">{surely(sure)}</p>
        <div className={cn(footRow, uneven)}>
          <button className={cn(main, focus)} data-deed="sure" disabled={busy} onClick={() => void doMerge(true)} type="button">
            <GitMerge />
            {t("detail.mergeAnyway")}
          </button>
          <button className={cn(plain, focus)} onClick={() => setSure(undefined)} type="button">
            {t("common.cancel")}
          </button>
        </div>
      </div>
    );
  else if (asking && has("changes"))
    shown = (
      <>
        <textarea autoFocus className={cn(field, "mb-2")} rows={3} {...write(t("detail.changesHint"), () => void sendChanges())} />
        <div className={footRow}>
          <button className={cn(main, focus)} data-deed="send" disabled={busy || !text.trim()} onClick={() => void sendChanges()} type="button">
            {t("detail.changesSend")}
          </button>
          <button className={cn(plain, focus)} onClick={() => setAsking(false)} type="button">
            {t("common.cancel")}
          </button>
        </div>
      </>
    );
  else if (has("tell"))
    shown = (
      <div className="flex items-end gap-1 rounded-app-main border border-app-line bg-app-card p-1.5 shadow-app focus-within:border-app-mut">
        <textarea
          className="field-sizing-content block max-h-32 min-h-8 min-w-0 flex-1 resize-none bg-transparent px-2 py-1.25 leading-normal outline-none placeholder:text-app-mut phone:min-h-app-touch phone:py-2.5 phone:text-base"
          rows={1}
          {...write(t("detail.tellHint"), () => void run(() => tell(task!)))}
        />
        <button
          className={cn(plain, "border-0 bg-transparent px-2.5 font-normal text-app-red shadow-none hover:bg-app-hov", focus)}
          data-deed="stop"
          onClick={() => stopTask(task!)}
          type="button"
        >
          {t("detail.stop")}
        </button>
        <button
          aria-label={t("detail.tell")}
          className={cn(main, "size-8 px-0 disabled:bg-app-gray-soft disabled:text-app-mut disabled:opacity-100 phone:w-app-touch [&>svg]:size-4", focus)}
          data-deed="tell"
          disabled={busy || !text.trim()}
          onClick={() => void run(() => tell(task!))}
          title={t("detail.tell")}
          type="button"
        >
          <ArrowUp />
        </button>
      </div>
    );
  else {
    const look = (d: Deed) => cn(d === deeds[0] ? main : plain, focus);
    const buttons: Record<Deed, () => ReactNode> = {
      tell: () => null,
      start: () => (
        <button className={look("start")} data-deed="start" disabled={busy} onClick={() => void run(() => start(task!))} type="button">
          {t("detail.start")}
        </button>
      ),
      stop: () => (
        <button className={cn(plain, focus)} data-deed="stop" onClick={() => stopTask(task!)} type="button">
          {t("detail.unqueue")}
        </button>
      ),
      answer: () =>
        inWords(task!) && (
          <button
            className={look("answer")}
            data-deed="answer"
            disabled={!text.trim()}
            onClick={() => {
              answerText(waitOf(task!));
              done();
            }}
            type="button"
          >
            <CornerDownLeft />
            {t("detail.answer")}
          </button>
        ),
      secret: () => (
        <button className={look("secret")} data-deed="secret" form={secretForm} type="submit">
          <KeyRound />
          {t("detail.secret")}
        </button>
      ),
      without: () => (
        <button
          className={look("without")}
          data-deed="without"
          onClick={() => {
            goWithout(task!);
            done();
          }}
          type="button"
        >
          {t("detail.without")}
        </button>
      ),
      merge: () => (
        <button className={look("merge")} data-deed="merge" disabled={busy} onClick={() => void doMerge()} type="button">
          {busy ? <LoaderCircle className="animate-spin motion-reduce:animate-none" /> : <GitMerge />}
          {labelOf("merge", work.task ?? {}, !!work.auto)}
        </button>
      ),
      hold: () => (
        <button className={cn(plain, focus)} data-deed="hold" disabled={busy} onClick={() => void run(() => hold(work.pull!))} type="button">
          {t("prs.hold")}
        </button>
      ),
      changes: () => (
        <button className={look("changes")} data-deed="changes" onClick={() => setAsking(true)} type="button">
          {t("detail.changes")}
        </button>
      ),
      publish: () => (
        <button className={look("publish")} data-deed="publish" disabled={busy || task!.publishing} onClick={() => void run(() => publishAgain(lackOf(task!)))} type="button">
          {busy ? <LoaderCircle className="animate-spin motion-reduce:animate-none" /> : <GitPullRequest />}
          {labelOf("publish", task!)}
        </button>
      ),
      resume: () => (
        <button
          className={look("resume")}
          data-deed="resume"
          disabled={busy}
          onClick={() =>
            void run(async () => {
              const took = await tryAgain(task!.id, task!.task, text.trim() || (task!.unpushed ? t("board.goOnPush") : undefined));
              if (took) setDraft(key, "");
              return took;
            })
          }
          type="button"
        >
          <Undo2 />
          {labelOf("resume", task!)}
        </button>
      ),
      anew: () => (
        <button
          className={look("anew")}
          data-deed="anew"
          disabled={busy}
          onClick={() =>
            void run(async () => {
              const id = await duplicateTask(task!, true);
              if (id && here.current) navigate(workHere(id), true);
            })
          }
          type="button"
        >
          <RotateCcw />
          {labelOf("anew", task!)}
        </button>
      ),
      apart: () => (
        <button className={look("apart")} data-deed="apart" onClick={() => noteWith(askedAfter(task!), project?.name ?? "", !project || !!project.linear)} type="button">
          <CirclePlus />
          {labelOf("apart", task!)}
        </button>
      ),
      leave: () => (
        <button
          className={cn(plain, focus)}
          data-deed="leave"
          onClick={() => {
            leaveIt({ task: task!.id, title: task!.task });
            done();
          }}
          type="button"
        >
          {labelOf("leave", task!)}
        </button>
      ),
      drop: () => (
        <button
          className={cn(plain, focus)}
          data-deed="drop"
          onClick={() => {
            dropWait(task!);
            done(true);
          }}
          type="button"
        >
          <Trash2 />
          {t("own.drop")}
        </button>
      ),
    };
    const drawn = deeds.map((d) => [d, buttons[d]()] as const).filter(([, b]) => b);
    if (!drawn.length) return null;
    // Three of them do not fit side by side on a phone, nor the long words of publishing or of leaving it in half of it.
    shown = (
      <div className={cn(footRow, (drawn.length > 2 || has("publish") || has("leave")) && uneven)}>
        {drawn.map(([d, b]) => (
          <Fragment key={d}>{b}</Fragment>
        ))}
      </div>
    );
  }
  return (
    <PanelFoot full={full} side>
      {!sure && !asking && (has("hold") || has("merge")) && goesIn && (
        <p className="mb-2 text-app-md text-app-mut" role="status">
          {goesIn}
        </p>
      )}
      {shown}
    </PanelFoot>
  );
}
