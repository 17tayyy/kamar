import { Check, CircleDot, CornerDownLeft, Ellipsis, GitPullRequest, KeyRound, Play, RotateCcw, Square } from "lucide-react";
import { useState, type DragEvent, type ReactNode } from "react";
import { closeMenu, contextMenu, openMenu } from "~/components/work/ContextMenu";
import { needsAgent } from "~/components/work/Decision";
import type { BoardEnded, BoardIdea, BoardIssue, BoardWait, BoardWork, Placed } from "~/data/board";
import { setDraft, useDraft } from "~/data/drafts";
import { workOf } from "~/data/whole";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { whyText } from "~/work/format";
import {
  Alone,
  Clock,
  Doing,
  EndedAs,
  EndedAt,
  Files,
  From,
  hintOf,
  isUndefined,
  Label,
  Lines,
  MachineOf,
  NotedAt,
  Priority,
  QueuedFor,
  Ref,
  Risk,
  Rounds,
  StartsWhen,
  standingOf,
  Steps,
  titleOf,
  Took,
  Undefined,
  WaitsSince,
} from "./BoardBits";
import { actionsOf, addressOf, answerText, answerWith, isAway, publishAgain, publishingSays, startScheduled, type Action, type Around } from "./boardActions";
import { BoardMenu } from "./BoardMenu";
import { focus } from "./look";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";

export interface Setting extends Around {
  // places are the projects in their order, which is their color.
  places: string[];
  phone: boolean;
}

export interface Drag {
  onDragStart: (placed: Placed) => void;
  onDragEnd: () => void;
}

const foot = "flex min-h-4.5 min-w-0 items-center gap-2 text-app-mut text-app-xs phone:text-app";
// over is what can be pressed by itself in a card, over the link that covers all of it.
const over = "relative z-2";
const quick = "grid h-5.5 w-6 cursor-pointer place-items-center rounded-app-badge text-app-mut hover:bg-app-hov hover:text-app-fg [&>svg]:size-3.25";

// The one thing done most with a card has its own button beside that of the menu, under the pointer.
const quickly: Partial<Record<Action["does"], typeof Play>> = { issue: CircleDot, start: Play, stop: Square, anew: RotateCcw };

// cover has the link of a card or a row take all of it, over what it says and under what can be pressed by itself.
export const cover = "outline-none after:absolute after:inset-0 after:z-1";

export function CardLink({ placed, className, children }: { placed: Placed; className?: string; children: ReactNode }) {
  const to = addressOf(placed);
  if (!to) return <span className={className}>{children}</span>;
  return (
    <a className={className} draggable={false} {...(isAway(to) ? { href: to, target: "_blank", rel: "noreferrer" } : link(to))}>
      {children}
    </a>
  );
}

// nameOf is what the page calls a card by.
export const nameOf = ({ card }: Placed) => card.task || ("issue" in card && card.issue) || ("id" in card && card.id) || ("key" in card && card.key) || "";

// useIsOpen says whether the work of a card is the one open beside the board.
export const useIsOpen = (placed: Placed) => {
  const work = workOf(placed);
  return useQuery("work") === work && !!work;
};

export function Card({ placed, setting, drag }: { placed: Placed; setting: Setting; drag?: Drag }) {
  const { card } = placed;
  const isOpen = useIsOpen(placed);
  const actions = actionsOf(placed, setting);
  const menu = () => <BoardMenu actions={actions} close={closeMenu} />;
  const fast = actions.find((a) => quickly[a.does] && placed.column !== "waiting");
  const Fast = fast && quickly[fast.does]!;
  const queued = placed.column === "working" && placed.card.state === "queued";
  // A long press on a phone opens the menu, and there a drag would take it.
  const drags = (placed.column === "ideas" || placed.column === "issues") && actions.length > 0 && !!drag && !setting.phone;
  const mark = card.project && (
    <span className="shrink-0" title={card.project}>
      <ProjectMark at={Math.max(0, setting.places.indexOf(card.project))} name={card.project} />
      <span className="sr-only">{card.project}</span>
    </span>
  );
  return (
    <article
      aria-current={isOpen || undefined}
      className={cn(
        "group relative isolate flex w-full shrink-0 flex-col gap-1.75 rounded-app-card border border-app-line px-2.75 pt-2.25 pb-2.5 hover:border-app-line2 has-[[data-title]:focus-visible]:outline-2 has-[[data-title]:focus-visible]:outline-app-on phone:gap-2.25 phone:rounded-app-main phone:px-3.25 phone:py-3 phone:text-[15px]",
        !queued && "bg-app-card shadow-app",
        // Open, its edge is that of the one chosen: dashes beside the ring leave it full of holes.
        queued && !isOpen && "border-dashed",
        drags && "active:cursor-grabbing",
        isOpen && "border-app-fg ring-1 ring-app-fg hover:border-app-fg",
      )}
      data-card={nameOf(placed)}
      data-column={placed.column}
      title={hintOf(placed)}
      {...contextMenu(actions.length ? menu : null)}
      {...(drags && {
        draggable: true,
        onDragStart: (e: DragEvent) => {
          e.dataTransfer.effectAllowed = "move";
          e.dataTransfer.setData("text/plain", titleOf(placed));
          drag.onDragStart(placed);
        },
        onDragEnd: drag.onDragEnd,
      })}
    >
      {placed.column !== "ideas" && (
        <div className="flex h-4 min-w-0 items-center gap-1.5 text-app-mut text-app-xs phone:h-4.5 phone:text-app">
          {mark}
          <Ref card={placed.card} />
          <span className="flex-1" />
          {placed.column === "issues" && <Alone issue={placed.card} />}
          {placed.column === "issues" && <Priority issue={placed.card} />}
          {queued && <MachineOf machine={placed.card.machine} />}
          {placed.column === "working" && !queued && <Clock since={placed.card.since} />}
          {placed.column === "waiting" && <WaitsSince wait={placed.card} />}
          {placed.column === "ended" && <EndedAt when={placed.card.ended} />}
        </div>
      )}
      <h3 className="wrap-anywhere text-pretty font-medium leading-[1.4]">
        <CardLink className={cover} placed={placed}>
          <span data-title="">{titleOf(placed)}</span>
        </CardLink>
      </h3>
      {placed.column === "ideas" && <IdeaFoot idea={placed.card} mark={mark} />}
      {placed.column === "issues" && <IssueFoot issue={placed.card} />}
      {placed.column === "working" && <WorkFoot work={placed.card} />}
      {placed.column === "waiting" && <WaitFoot wait={placed.card} />}
      {placed.column === "ended" && placed.card.lacks && <Lacks ended={placed.card} setting={setting} />}
      {placed.column === "ended" && <EndedFoot ended={placed.card} />}
      {!setting.phone && actions.length > 0 && (
        <span className="absolute end-1.25 top-1.25 z-2 flex gap-px rounded-app-row border border-app-line bg-app-card p-px opacity-0 shadow-app focus-within:opacity-100 group-hover:opacity-100">
          {Fast && (
            <button aria-label={t(fast.label)} className={cn(quick, focus)} onClick={() => void fast.run()} title={t(fast.label)} type="button">
              <Fast />
            </button>
          )}
          <button
            aria-haspopup="menu"
            aria-label={t("board.more")}
            className={cn(quick, focus)}
            onClick={(e) => openMenu(e.currentTarget, menu)}
            title={t("board.more")}
            type="button"
          >
            <Ellipsis />
          </button>
        </span>
      )}
    </article>
  );
}

function IdeaFoot({ idea, mark }: { idea: BoardIdea; mark: ReactNode }) {
  return (
    <div className={foot}>
      <From idea={idea} />
      <Files n={idea.files} />
      <span className="flex-1" />
      {mark}
      <NotedAt idea={idea} />
    </div>
  );
}

function IssueFoot({ issue }: { issue: BoardIssue }) {
  return (
    <div className={foot}>
      {issue.starts === "after" ? (
        <StartsWhen issue={issue} />
      ) : isUndefined(issue) ? (
        <Undefined issue={issue} />
      ) : (
        <span className="flex shrink-0 items-center gap-1 font-medium text-app-green">
          <Check className="size-3" />
          {t("board.ready")}
        </span>
      )}
      <span className="flex-1" />
      <Files n={issue.files} />
      {issue.labels?.[0] && (
        <span className="flex min-w-0" title={issue.labels.join(", ")}>
          <Label name={issue.labels[0]} />
        </span>
      )}
    </div>
  );
}

function WorkFoot({ work }: { work: BoardWork }) {
  if (work.state === "queued")
    return (
      <div className={cn(foot, "items-start")}>
        <span className="flex h-lh shrink-0 items-center">
          <StateIcon standing={standingOf({ column: "working", card: work })} />
        </span>
        <QueuedFor className="wrap-anywhere" work={work} />
      </div>
    );
  return (
    <>
      <Doing className="h-6.5 rounded-app-badge bg-app-soft px-2 text-app-fg2 text-app-xs phone:h-8 phone:text-app" work={work} />
      <Steps phase={work.phase} />
      <div className={cn(foot, "flex-wrap")}>
        <span className="shrink-0 font-medium text-app-amber">{t(`frame.phase.${work.phase || "setup"}`)}</span>
        {(work.round || 0) > 1 && <span className="shrink-0">{t("board.round", { n: work.round! })}</span>}
        <span className="ml-auto flex min-w-0 items-center gap-2">
          <Lines added={work.additions} taken={work.deletions} />
          <MachineOf machine={work.machine} />
        </span>
      </div>
    </>
  );
}

const option =
  "flex min-h-7.5 w-full min-w-0 cursor-pointer items-center gap-1.75 rounded-app-row border border-app-line px-2.25 py-1.25 text-start font-medium text-app-sm leading-[1.35] hover:border-app-fg hover:bg-app-soft phone:min-h-app-touch phone:px-3 phone:text-sm disabled:cursor-default disabled:border-app-line disabled:bg-transparent disabled:text-app-mut";

function WaitFoot({ wait }: { wait: BoardWait }) {
  const { pull } = wait;
  if (wait.kind === "question") return wait.options?.length ? <Options wait={wait} /> : <Words wait={wait} />;
  if (wait.kind === "secret")
    return (
      <p className={foot}>
        <KeyRound className="size-3 shrink-0" />
        <span className="min-w-0 truncate">{unmarked(wait.title)}</span>
      </p>
    );
  if (wait.kind === "scheduled")
    return (
      <button className={cn(option, over, focus)} onClick={() => void startScheduled(wait)} type="button">
        <Play className="size-3 shrink-0" />
        {t("board.menu.start")}
      </button>
    );
  if (!pull)
    return (
      <p className={foot}>
        {wait.kind === "decisions"
          ? tn("board.decisions", wait.decisions?.questions.length || 0, { number: wait.decisions?.number || "" })
          : wait.more
            ? tn("board.proposalMore", wait.more)
            : t(wait.setup === "failed" ? "board.setupFailed" : `board.${wait.kind as "proposal" | "setup"}`)}
      </p>
    );
  return (
    <>
      {pull.image && <Shot url={pull.image.url} />}
      {pull.auto && <p className="text-app-mut text-app-xs phone:text-app">{t("prs.waits")}</p>}
      <div className={foot}>
        {wait.task ? <Rounds n={pull.rounds} /> : <span className="min-w-0 truncate">{pull.author}</span>}
        {!wait.task && <span className="flex-1" />}
        <Lines added={pull.additions} taken={pull.deletions} />
        {pull.risk && <Risk level={pull.risk} />}
      </div>
      {wait.decisions && <p className={foot}>{tn("board.decisions", wait.decisions.questions.length, { number: wait.decisions.number })}</p>}
    </>
  );
}

function Shot({ url }: { url: string }) {
  const [gone, setGone] = useState(false);
  if (gone) return null;
  return (
    <img
      alt={t("board.shot")}
      className="h-22 w-full rounded-app-badge border border-app-line bg-app-soft object-cover object-top phone:h-30"
      decoding="async"
      draggable={false}
      loading="lazy"
      onError={() => setGone(true)}
      src={url}
    />
  );
}

function Options({ wait }: { wait: BoardWait }) {
  return (
    <div className="flex flex-col gap-1.75">
      {wait.options!.map((o) => (
        <button
          className={cn(option, over, focus)}
          data-option={o.option}
          disabled={wait.no_agent && needsAgent(o)}
          key={o.option}
          onClick={() => answerWith(wait, o)}
          title={o.effect && unmarked(o.effect)}
          type="button"
        >
          <span className="min-w-0 flex-1 wrap-anywhere">{unmarked(o.label)}</span>
          {o.option === wait.recommended && <span className="shrink-0 font-normal text-app-mut text-app-xs">{t("board.recommended")}</span>}
        </button>
      ))}
      {wait.no_agent && <NoAgent />}
    </div>
  );
}

// NoAgent says why a question, or some of its options, takes no answer here.
function NoAgent() {
  return <p className="text-app-mut text-app-xs phone:text-app">{t("decision.cannotGoOn")}</p>;
}

// Words answers a question that gives no options.
function Words({ wait }: { wait: BoardWait }) {
  const text = useDraft(wait.task!);
  if (wait.no_agent) return <NoAgent />;
  return (
    <form
      className={cn(over, "flex items-center gap-1.5")}
      onSubmit={(e) => {
        e.preventDefault();
        answerText(wait);
      }}
    >
      <input
        aria-label={t("board.answerHint")}
        className="h-7.5 min-w-0 flex-1 rounded-app-row border border-app-line bg-app-card px-2.25 text-app-sm outline-none placeholder:text-app-mut focus:border-app-mut phone:h-app-touch phone:text-base"
        onChange={(e) => setDraft(wait.task!, e.target.value)}
        placeholder={t("board.answerHint")}
        value={text}
      />
      <button
        aria-label={t("board.send")}
        className={cn(
          "grid size-7.5 shrink-0 cursor-pointer place-items-center rounded-app-row bg-app-primary text-app-primary-fg disabled:cursor-default disabled:opacity-40 phone:size-app-touch",
          focus,
        )}
        disabled={!text.trim()}
        type="submit"
      >
        <CornerDownLeft className="size-3.5" />
      </button>
    </form>
  );
}

// Lacks is why a work has no pull request, and what gives it one.
function Lacks({ ended, setting }: { ended: BoardEnded; setting: Setting }) {
  const says = ended.publishing && publishingSays(ended.machine, setting.frame.computers);
  return (
    <>
      <p className="line-clamp-3 wrap-anywhere text-app-fg2 text-app-sm phone:text-app" data-why="">
        {whyText(ended.why)}
      </p>
      {says && (
        <p className="text-app-mut text-app-sm phone:text-app" data-publishing="">
          {says}
        </p>
      )}
      {!ended.publishing && (
        <button className={cn(option, over, focus)} data-does="publish" onClick={() => void publishAgain(ended)} type="button">
          <GitPullRequest className="size-3 shrink-0" />
          {t(ended.lacks === "branch" ? "board.menu.push" : "board.menu.publish")}
        </button>
      )}
    </>
  );
}

function EndedFoot({ ended }: { ended: BoardEnded }) {
  return (
    <div className={foot}>
      <StateIcon standing={standingOf({ column: "ended", card: ended })} />
      <EndedAs kind={ended.kind} />
      <span className="flex-1" />
      <Took seconds={ended.worked} />
      <MachineOf bare machine={ended.machine} />
    </div>
  );
}
