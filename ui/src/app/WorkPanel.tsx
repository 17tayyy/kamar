import {
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  CornerDownLeft,
  Ellipsis,
  FileQuestion,
  GitMerge,
  GitPullRequest,
  KeyRound,
  LoaderCircle,
  Maximize2,
  Minimize2,
  PlugZap,
  Undo2,
  X,
} from "lucide-react";
import { Fragment, lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { closeMenu, openMenu } from "~/components/work/ContextMenu";
import { stopTask } from "~/components/work/StopTask";
import { toast } from "~/components/Toast";
import { again, answers, load, useData } from "~/data/api";
import { ofProject, type Board, type BoardIssue, type BoardWork, type Column, type Placed } from "~/data/board";
import { setDraft, useDraft } from "~/data/drafts";
import { projectOf, type FrameData } from "~/data/frame";
import { taskOf, type IdeaView, type IssueView } from "~/data/own";
import { codePath, itemOf, logPath, workAddress, workOf, workPath, type Work } from "~/data/whole";
import type { PullQuestion } from "~/data/work";
import { t } from "~/i18n";
import { useShortcuts } from "~/lib/keyboard";
import { cn } from "~/lib/utils";
import { navigate } from "~/router";
import { ago } from "~/work/format";
import { Clock, Lines, MachineOf, Ref, standingOf, titleOf } from "./BoardBits";
import { actionsOf, answerText, answerWith, tryAgain, type Action } from "./boardActions";
import { BoardMenu } from "./BoardMenu";
import { Code } from "./Code";
import { Answered } from "./Editable";
import { ItemPanel } from "./ItemPanel";
import { Loading } from "./Loading";
import { focus, iconButton, touchButton } from "./look";
import { pullStanding, StateIcon, taskStanding, type Standing } from "./StateIcon";
import {
  askChanges,
  asksOf,
  changesKey,
  checked,
  choicesOf,
  decide,
  deedsOf,
  giveSecret,
  goWithout,
  inWords,
  merge,
  nextOf,
  optionsOf,
  ready,
  start,
  tell,
  waitOf,
  type Deed,
  type Sure,
} from "./workActions";
import { Ask, field, H3, Proofs, Rail, Rounds, Secret, Summary, tabsOf, type Choose, type Tab } from "./WorkParts";

// The session loads apart, so as not to weigh on the rest of the app.
const session = () => import("~/components/work/TaskSession");
const TaskSession = lazy(session);

const order: Column[] = ["waiting", "working", "issues", "ideas", "ended"];
const itemStanding: Record<string, Standing | undefined> = { idea: { state: "idea", place: "ideas" }, issue: { state: "issue", place: "issues" } };
const placesOf = (board: Board, column: Column) => board[column].map((card) => ({ column, card }) as Placed).filter(workOf);

// placeOf is the card of a work: in the column it was opened from, or else in the one it is now.
function placeOf(board: Board | undefined, id: string, column?: string): Placed | undefined {
  if (!board) return undefined;
  for (const c of [...order].sort((x, y) => Number(y === column) - Number(x === column))) {
    const found = placesOf(board, c).find((p) => workOf(p) === id);
    if (found) return found;
  }
  return undefined;
}

// firstWait is where going through what waits starts; none when nothing of it opens here.
export function firstWait(board: Board): string | undefined {
  const first = placesOf(board, "waiting")[0];
  return first && workAddress(workOf(first)!, "waiting", true);
}

interface Props {
  id: string;
  // column is the one it was opened from, and reviewing says the user goes through what waits.
  column?: string;
  reviewing: boolean;
  board?: Board;
  project: string;
  frame: FrameData;
  phone: boolean;
  wide: boolean;
  setWide: (wide: boolean) => void;
}

// WorkPanel is a piece of work, open at the right of the board, on the whole page or on all of a phone: drawn whole from
// one answer, with its code and its session asked for behind it.
export function WorkPanel({ id, column, reviewing, board: all, project, frame, phone, wide, setWide }: Props) {
  const board = useMemo(() => all && ofProject(all, project), [all, project]);
  const item = useMemo(() => itemOf(id), [id]);
  const path = workPath(id);
  const { data, error, status } = useData<Work | IdeaView | IssueView>(path);
  const work = item ? undefined : (data as Work | undefined);
  const view = item && (data as IdeaView | IssueView | undefined);
  // An issue with a task is that task's work by now, wherever it lives.
  const runs = view && "ref" in view ? taskOf(view)?.id : undefined;
  useEffect(() => {
    if (runs) navigate(workAddress(runs), true);
  }, [runs]);
  const placed = placeOf(board, id, column) ?? placeOf(all, id, column);
  const [tab, setTab] = useState<Tab>("summary");
  const body = useRef<HTMLDivElement>(null);

  const next = placed?.column ?? column;
  const beside = board && next ? placesOf(board, next as Column).filter((p, i, list) => list.findIndex((o) => workOf(o) === workOf(p)) === i) : [];
  const at = beside.findIndex((p) => workOf(p) === id);
  const open = (p: Placed) => navigate(workAddress(workOf(p)!, p.column, reviewing), true);
  const step = (by: number) => {
    const to = at < 0 ? undefined : beside[at + by];
    if (to) open(to);
  };
  const close = () => navigate("/");

  // Going through what waits, each one decided gives way to the next, whether the user decided it here or it left by itself.
  // decided are those kamar took, which may still wait: a pull request is there until kamar reads it again from GitHub.
  const decided = useRef(new Set<string>());
  const was = useRef(0);
  const waiting = reviewing && board ? placesOf(board, "waiting") : [];
  const here = waiting.findIndex((p) => workOf(p) === id);
  if (here >= 0) was.current = here;
  // Of what is open, something else may still wait, such as merging it once its decisions are settled: with nothing else
  // left, that is what comes next.
  const pass = (more = false) => {
    const left = (from: number) => waiting.slice(from).find((p) => workOf(p) !== id && !decided.current.has(workOf(p)!));
    const to = left(here < 0 ? was.current : here + 1) ?? left(0);
    if (to) return open(to);
    if (more) return;
    toast(t("detail.reviewed"));
    close();
  };
  const gone = reviewing && !!board && here < 0;
  useEffect(() => {
    if (gone) pass();
  }, [gone, id]);
  // done follows what the user decided: the next one, or the board again. It may come once they passed to another.
  const shown = useRef<string>(undefined);
  useLayoutEffect(() => {
    shown.current = id;
    return () => {
      shown.current = undefined;
    };
  }, [id]);
  const done = (taken = false) => {
    if (taken) decided.current.add(id);
    if (shown.current !== id) return;
    if (reviewing) pass();
    else close();
  };

  useEffect(() => setTab("summary"), [id]);
  // In braces: a browser whose scrollTo gives a promise would have React take it for the effect's cleanup.
  useEffect(() => {
    body.current?.scrollTo?.(0, 0);
  }, [id, tab]);
  // The board makes room for the panel: the card of what is open comes back into sight.
  const drawnBoard = !!board;
  useEffect(() => {
    if (wide || phone || !drawnBoard) return;
    const card = document.querySelector('[data-board] [aria-current="true"]');
    card?.closest("[data-board-column]")?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    card?.scrollIntoView?.({ block: "nearest" });
  }, [id, wide, phone, drawnBoard]);
  const near = [beside[at - 1], beside[at + 1]].map((p) => (p && at >= 0 && workPath(workOf(p)!)) || "").join(" ");
  const code = work && tabsOf(work).some((x) => x.tab === "changes") ? codePath(work) : undefined;
  const log = work?.task?.started ? logPath(work.task.id) : undefined;
  const drawn = !!data || path === null;
  // Those beside it come first, so that passing to them shows no wait; then its code and its session.
  useEffect(() => {
    if (!drawn) return;
    let left = false;
    void (async () => {
      await Promise.all(near.split(" ").filter(Boolean).map(load));
      if (log) void session();
      for (const path of [code, log]) if (path && !left) await load(path);
    })();
    return () => {
      left = true;
    };
  }, [drawn, near, code, log]);

  const behind = placed?.column === "issues" && placed.card.starts === "after" ? placed.card.after : undefined;
  const deeds = work ? deedsOf(work, !!behind) : [];
  // Once the last decision that waited is settled, what waits next takes its place; opened to look at, it stays.
  const settled = (talked = false) => {
    const waits = waiting.flatMap((p) => (workOf(p) === id && p.column === "waiting" ? [p.card] : []));
    if (!waits.some((w) => w.decisions) || shown.current !== id) return;
    if (talked) decided.current.add(id);
    pass(!talked && waits.some((w) => w.kind !== "decisions"));
  };
  const choose = (q: PullQuestion, i: number) => {
    const o = choicesOf(work!.decisions!, q)[i];
    const alone = !all?.waiting.some((card) => card.kind !== "decisions" && workOf({ column: "waiting", card }) === id);
    if (o && decide(work!.decisions!, q, o, alone)) settled(o.do === "talk");
  };
  const tabs = work ? tabsOf(work) : [];
  const now = tabs.some((x) => x.tab === tab) ? tab : "summary";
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
    { keys: "f", run: () => !phone && setWide(!wide) },
    { keys: "escape", run: close },
    ...[0, 1, 2, 3].map((i) => ({ keys: String(i + 1), run: () => pick(i) })),
  ]);
  useEffect(() => {
    const from = document.activeElement;
    return () => {
      if (from instanceof HTMLElement && document.activeElement === document.body) from.focus();
    };
  }, []);

  const repo = work?.task?.repo ?? work?.pull?.pull.split("#")[0];
  const named = placed?.card.project || (repo ? projectOf(frame.projects, repo) : "");
  const standing = placed ? standingOf(placed) : work?.task ? taskStanding(work.task) : work?.pull ? pullStanding(work.pull) : item && itemStanding[item.is];
  const where = placed?.column ?? (standing && ({ ideas: "ideas", issues: "issues", running: "working", waiting: "waiting", done: "ended" } as const)[standing.place]);
  const openWork = (to: string) => navigate(workAddress(to), true);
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
  const actions = placed
    ? actionsOf(placed, { frame, first: !!all && (all.issues[0] === placed.card || all.ideas[0] === placed.card) })
        .filter((a) => a.does !== "open")
        .map(follows)
    : [];
  const full = wide && !phone;
  const button = cn(phone ? touchButton : iconButton, "disabled:cursor-default disabled:opacity-35", focus);
  return (
    <aside
      aria-label={work?.task?.task ?? work?.pull?.title ?? placed?.card.title ?? t("detail.data")}
      className={cn(
        "flex min-w-0 flex-col bg-app-bg text-app text-app-fg",
        phone ? "fixed inset-0 z-40 text-[15px]" : full ? "flex-1" : "w-app-aside shrink-0 border-app-line border-s",
      )}
      data-panel="work"
      data-wide={full || undefined}
      data-work={id}
      onKeyDown={(e) => {
        // The first Escape leaves the field, where the keys of the panel do nothing.
        if (e.key !== "Escape" || !(e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement)) return;
        e.preventDefault();
        e.target.blur();
      }}
    >
      <header className={cn("flex shrink-0 items-center", phone ? "h-app-top-phone px-1" : cn("h-app-top gap-0.5 ps-5 pe-2.5", full && "border-app-line border-b"))}>
        {phone && (
          <button aria-label={t("common.back")} className={button} onClick={close} type="button">
            <ChevronLeft />
          </button>
        )}
        <span className="me-2 flex min-w-0 flex-1 items-center gap-1.75 overflow-hidden whitespace-nowrap font-medium text-app-mut">
          {full && (
            <>
              <button className={cn("cursor-pointer hover:text-app-fg", focus)} onClick={() => setWide(false)} type="button">
                {t("frame.board")}
              </button>
              <ChevronRight className="size-3 shrink-0" />
            </>
          )}
          {standing && <StateIcon standing={standing} />}
          {where && t(`board.${where}`)}
          {reviewing && <span className="truncate font-normal text-app-sm">· {t("detail.reviewing")}</span>}
        </span>
        {at >= 0 && beside.length > 1 && (
          <>
            <span className="me-0.5 shrink-0 text-app-mut text-app-xs tabular-nums" data-at="">
              {t("detail.at", { n: at + 1, of: beside.length })}
            </span>
            <button aria-label={t("detail.previous")} className={button} disabled={at === 0} onClick={() => step(-1)} title={t("detail.previous") + "  K"} type="button">
              <ChevronUp />
            </button>
            <button aria-label={t("detail.next")} className={button} disabled={at === beside.length - 1} onClick={() => step(1)} title={t("detail.next") + "  J"} type="button">
              <ChevronDown />
            </button>
          </>
        )}
        {actions.length > 0 && (
          <button
            aria-haspopup="menu"
            aria-label={t("board.more")}
            className={button}
            onClick={(e) => openMenu(e.currentTarget, () => <BoardMenu actions={actions} close={closeMenu} />)}
            title={t("board.more")}
            type="button"
          >
            <Ellipsis />
          </button>
        )}
        {!phone && (
          <>
            <button
              aria-label={t(full ? "detail.narrow" : "detail.wide")}
              className={button}
              onClick={() => setWide(!wide)}
              title={t(full ? "detail.narrow" : "detail.wide") + "  F"}
              type="button"
            >
              {full ? <Minimize2 /> : <Maximize2 />}
            </button>
            <button aria-label={t("common.close")} className={button} onClick={close} title={t("common.close") + "  Esc"} type="button">
              <X />
            </button>
          </>
        )}
      </header>
      {!data && error ? (
        <Failed gone={status === 404} path={path!} why={error} />
      ) : item && (view || placed) ? (
        <Answered.Provider value={answers(path, view)}>
          <ItemPanel board={all} done={() => done()} frame={frame} full={full} item={item} key={id} open={openWork} phone={phone} placed={placed} view={view} />
        </Answered.Provider>
      ) : !work && !placed ? (
        <Loading />
      ) : (
        <div
          className={cn(
            "flex min-h-0 flex-1",
            now === "session" ? "flex-col" : "overflow-y-auto [scrollbar-color:var(--app-track)_transparent] [scrollbar-width:thin]",
            full && now !== "session" && "items-start",
          )}
          data-work-body=""
          ref={body}
        >
          <div className={cn("min-w-0 px-5 pt-1.5 pb-2.5 phone:px-4", full && "mx-auto w-full max-w-198 px-9 pt-7.5", now === "session" ? "shrink-0 pb-0" : "flex-1")}>
            <Head placed={placed} wide={full} work={work} />
            {tabs.length > 1 && (
              <div className="mt-3.5 mb-4 flex gap-4.5 overflow-x-auto border-app-line border-b [scrollbar-width:none]" role="tablist">
                {tabs.map((x) => (
                  <button
                    aria-selected={x.tab === now}
                    className={cn(
                      "-mb-px flex h-8.5 shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap border-transparent border-b-2 font-medium text-app-mut hover:text-app-fg aria-selected:border-app-fg aria-selected:text-app-fg phone:h-app-touch",
                      focus,
                    )}
                    data-work-tab={x.tab}
                    key={x.tab}
                    onClick={() => setTab(x.tab)}
                    role="tab"
                    type="button"
                  >
                    {t(`detail.tab.${x.tab}`)}
                    {!!x.n && <span className="text-app-mut text-app-xs tabular-nums">{x.n}</span>}
                  </button>
                ))}
              </div>
            )}
            {work && now !== "session" && (
              <Body behind={behind} card={cardOf(work, placed)} choose={choose} done={done} go={setTab} pick={pick} settled={() => settled()} tab={now} work={work} />
            )}
            {work && !full && now === "summary" && (
              <div className="pb-5">
                <H3>{t("detail.data")}</H3>
                <Rail project={named} state={standing && <State standing={standing} />} work={work} />
              </div>
            )}
          </div>
          {work?.task && now === "session" && (
            <Suspense fallback={<Loading />}>
              <TaskSession quiet task={work.task} />
            </Suspense>
          )}
          {work && full && now !== "session" && (
            <div className="sticky top-0 min-h-full w-72 shrink-0 border-app-line border-s px-5.5 py-5 [&>h3]:mt-1.5">
              <H3>{t("detail.data")}</H3>
              <Rail project={named} state={standing && <State standing={standing} />} work={work} />
            </div>
          )}
        </div>
      )}
      {work && deeds.length > 0 && <Foot deeds={deeds} done={done} full={full} key={id} work={work} />}
    </aside>
  );
}

function State({ standing }: { standing: NonNullable<ReturnType<typeof standingOf>> }) {
  return (
    <>
      <StateIcon standing={standing} />
      {t(standing.state === "running" ? `frame.phase.${standing.phase || "setup"}` : `frame.state.${standing.state}`)}
    </>
  );
}

// cardOf is a running task as its card, for what the board and the panel show the same.
const cardOf = ({ task }: Work, placed?: Placed): BoardWork =>
  placed?.column === "working"
    ? { ...placed.card, state: task?.state === "stopping" ? "stopping" : placed.card.state, phase: task?.phase ?? placed.card.phase }
    : { task: task?.id, title: task?.task || "", state: task?.state === "stopping" ? "stopping" : "running", phase: task?.phase, additions: 0, deletions: 0 };

function Failed({ gone, path, why }: { gone: boolean; path: string; why: string }) {
  const Icon = gone ? FileQuestion : PlugZap;
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center text-app-mut" role="alert">
      <Icon className="size-5" />
      <p className="wrap-anywhere">{gone ? t("detail.gone") : why}</p>
      {!gone && (
        <button className={cn(plain, focus)} onClick={() => again(path)} type="button">
          {t("gate.retry")}
        </button>
      )}
    </div>
  );
}

function Head({ work, placed, wide }: { work?: Work; placed?: Placed; wide: boolean }) {
  const { task, pull } = work ?? {};
  const asks = task && isAsked({ task });
  const title =
    (task && asks && (task.secret ? t("detail.secretTitle") : (asksOf(task)?.question ?? task.question))) || task?.task || pull?.title || (placed ? titleOf(placed) : "");
  const since = task?.ended ?? pull?.created;
  return (
    <>
      <h2 className={cn(wide ? "text-[22px]" : "text-lg", "mb-1.75 text-pretty font-semibold leading-[1.32] tracking-[-.016em] wrap-anywhere")}>{title}</h2>
      <div className="mb-3 flex flex-wrap items-center gap-x-3.25 gap-y-1.5 text-app-mut text-app-sm">
        {pull && (
          <span className="flex items-center gap-1.25">
            <GitPullRequest className="size-3.25" />
            PR {pull.pull.split("#")[1]}
          </span>
        )}
        {task?.issue && <Ref card={{ title: "", issue: task.issue, issue_kind: task.issue_kind }} />}
        {!task && pull && <span>{pull.author}</span>}
        {task && <MachineOf always machine={task.machine || "server"} />}
        {task?.state === "running" ? <Clock since={task.started} /> : since && <span>{ago(since)}</span>}
        {pull && <Lines added={pull.additions} taken={pull.deletions} />}
      </div>
    </>
  );
}

interface BodyProps {
  work: Work;
  tab: Tab;
  card: BoardWork;
  // behind are the works it starts after.
  behind?: BoardIssue["after"];
  go: (tab: Tab) => void;
  pick: (i: number) => void;
  done: (taken?: boolean) => void;
  choose: Choose;
  settled: () => void;
}

// isAsked says whether a task waits for an answer or a key, which its Summary asks for in place of the rest.
const isAsked = ({ task }: Work) => !!task && (task.state === "waiting" || !!asksOf(task));

function Body({ work, tab, card, behind, go, pick, done, choose, settled }: BodyProps) {
  const { task } = work;
  if (tab === "proofs" && task) return <Proofs task={task} />;
  if (tab === "rounds" && task) return <Rounds task={task} />;
  if (tab === "changes") return <Code key={codePath(work)} path={codePath(work)!} running={task?.state === "running"} />;
  if (task?.state === "waiting" && task.secret) return <Key done={done} key={task.id} task={task} />;
  if (task && isAsked(work)) return <Ask pick={pick} task={task} />;
  return <Summary behind={behind} card={card} choose={choose} go={go} settled={settled} work={work} />;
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

const pressed =
  "flex h-8 min-w-0 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-app-row px-3 font-medium disabled:cursor-default disabled:opacity-42 phone:h-app-touch phone:text-app-touch [&>svg]:size-3.5";
const main = cn(pressed, "bg-app-primary text-app-primary-fg hover:opacity-88");
const plain = cn(pressed, "border border-app-line bg-app-card hover:bg-app-hov");

// Foot is what can be done with the work as it stands, always in sight.
function Foot({ work, deeds, full, done }: { work: Work; deeds: Deed[]; full: boolean; done: (taken?: boolean) => void }) {
  const { task } = work;
  const [asking, setAsking] = useState(false);
  const [sure, setSure] = useState<Sure>();
  const [busy, setBusy] = useState(false);
  const key = changesKey(work);
  const text = useDraft(key);
  const has = (d: Deed) => deeds.includes(d);
  const run = async (what: () => Promise<unknown>, then?: () => void) => {
    if (busy) return;
    setBusy(true);
    if (await what()) then?.();
    setBusy(false);
  };
  const doMerge = () =>
    run(
      () => merge(work),
      () => done(true),
    );
  const tryMerge = () =>
    run(
      async () => {
        const why = await checked(work);
        if (why) setSure(why);
        return why === undefined && (await merge(work));
      },
      () => done(true),
    );
  const row = cn("flex items-center gap-2 [&>button]:flex-1", full && "justify-end [&>button]:min-w-30 [&>button]:flex-none");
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
        <p className="mb-2 wrap-anywhere">
          {[sure.high && t("detail.sure.high"), sure.red.length > 0 && t("detail.sure.red", { names: sure.red.join(", ") })].filter(Boolean).join(" ")}
        </p>
        <div className={row}>
          <button className={cn(main, focus)} data-deed="sure" disabled={busy} onClick={() => void doMerge()} type="button">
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
        <div className={row}>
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
      <div className={cn("flex items-end gap-2", full && "mx-auto max-w-198")}>
        <textarea
          className={cn(field, "field-sizing-content max-h-32 min-h-8 min-w-0 flex-1 py-1.25 phone:min-h-app-touch phone:py-2.25")}
          rows={1}
          {...write(t("detail.tellHint"), () => void run(() => tell(task!)))}
        />
        <button className={cn(plain, focus)} data-deed="tell" disabled={busy || !text.trim()} onClick={() => void run(() => tell(task!))} type="button">
          {t("detail.tell")}
        </button>
        <button className={cn(plain, "text-app-red", focus)} data-deed="stop" onClick={() => stopTask(task!)} type="button">
          {t("detail.stop")}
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
        <button className={look("merge")} data-deed="merge" disabled={busy} onClick={() => void tryMerge()} type="button">
          {busy ? <LoaderCircle className="animate-spin motion-reduce:animate-none" /> : <GitMerge />}
          {t("detail.merge")}
        </button>
      ),
      ready: () => (
        <button className={look("ready")} data-deed="ready" disabled={busy} onClick={() => void run(() => ready(work))} type="button">
          <GitPullRequest />
          {t("detail.ready")}
        </button>
      ),
      changes: () => (
        <button className={look("changes")} data-deed="changes" onClick={() => setAsking(true)} type="button">
          {t("detail.changes")}
        </button>
      ),
      resume: () => (
        <button
          className={look("resume")}
          data-deed="resume"
          disabled={busy}
          onClick={() =>
            void run(async () => {
              const took = await tryAgain(task!.id, task!.task, text.trim() || undefined);
              if (took) setDraft(key, "");
              return took;
            })
          }
          type="button"
        >
          <Undo2 />
          {t("detail.resume")}
        </button>
      ),
    };
    const drawn = deeds.map((d) => [d, buttons[d]()] as const).filter(([, b]) => b);
    if (!drawn.length) return null;
    shown = (
      <div className={row}>
        {drawn.map(([d, b]) => (
          <Fragment key={d}>{b}</Fragment>
        ))}
      </div>
    );
  }
  return (
    <footer className="shrink-0 border-app-line border-t px-5 py-2.75 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))]" data-foot="">
      {shown}
    </footer>
  );
}
