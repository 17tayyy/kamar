import { CircleDot, Ellipsis, Play, RotateCcw, Square } from "lucide-react";
import type { DragEvent, ReactNode } from "react";
import { closeMenu, contextMenu, openMenu } from "~/components/work/ContextMenu";
import type { BoardIssue, BoardWait, BoardWork, Placed } from "~/data/board";
import { workOf } from "~/data/whole";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import {
  Ago,
  Alone,
  Asks,
  Doing,
  EndedAs,
  EndedAt,
  Files,
  hintOf,
  isUndefined,
  Label,
  Lasts,
  Lines,
  Priority,
  QueuedFor,
  Ref,
  StartsWhen,
  standingOf,
  Steps,
  Undefined,
} from "./BoardBits";
import { actionsOf, addressOf, isAway, publishes, type Action, type Around } from "./boardActions";
import { BoardMenu } from "./BoardMenu";
import { focus } from "./look";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";
import { goesInOf } from "./workActions";

export interface Setting extends Around {
  // places are the projects in their order, which is their color.
  places: string[];
  phone: boolean;
}

export interface Drag {
  onDragStart: (placed: Placed) => void;
  onDragEnd: () => void;
}

const foot = "flex min-h-4.5 min-w-0 items-center gap-1.75 text-app-mut text-app-xs phone:text-app";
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

// A task may wait twice, as with a question and with its pull request: what waits has a key of its own.
export const keyOf = ({ card }: Placed) =>
  ("key" in card && card.key) ||
  ("from" in card && card.id) ||
  card.task ||
  ("issue" in card && card.issue && ("kind" in card ? card.kind + " " : "") + card.issue) ||
  ("pull" in card && String(card.pull)) ||
  String(card.title);

// nameOf is what the page calls a card by.
export const nameOf = ({ card }: Placed) => card.task || ("issue" in card && card.issue) || ("id" in card && card.id) || ("key" in card && card.key) || "";

// useIsOpen says whether the work of a card is the one open beside the board.
export const useIsOpen = (placed: Placed) => {
  const work = workOf(placed);
  return useQuery("work") === work && !!work;
};

// workTitle is what a card is of. What a work asks is in the inbox.
export const workTitle = ({ card }: Placed) => unmarked(card.title);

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
  return (
    <article
      aria-current={isOpen || undefined}
      className={cn(
        "group relative isolate flex w-full shrink-0 flex-col gap-1.25 rounded-app-card border border-app-line px-2.5 py-2 transition-[border-color,box-shadow,transform] duration-150 ease-app hover:-translate-y-px hover:border-app-line2 motion-reduce:transform-none motion-reduce:transition-none has-[[data-title]:focus-visible]:outline-2 has-[[data-title]:focus-visible]:outline-app-on has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-app-on phone:gap-1.75 phone:px-3.25 phone:py-3 phone:text-[15px]",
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
          e.dataTransfer.setData("text/plain", workTitle(placed));
          drag.onDragStart(placed);
        },
        onDragEnd: drag.onDragEnd,
      })}
    >
      <div className={foot}>
        {card.project && (
          <span className="shrink-0" title={card.project}>
            <ProjectMark at={Math.max(0, setting.places.indexOf(card.project))} name={card.project} />
            {placed.column !== "ideas" && <span className="sr-only">{card.project}</span>}
          </span>
        )}
        {placed.column === "ideas" ? <span className="min-w-0 truncate">{card.project}</span> : <Ref card={placed.card} />}
        <span className="flex-1" />
        {(placed.column === "ideas" || placed.column === "issues") && <Files n={placed.card.files} />}
        {placed.column === "issues" && <Alone issue={placed.card} />}
        {placed.column === "issues" && <Priority issue={placed.card} />}
        {(placed.column === "ideas" || placed.column === "issues") && <Ago when={placed.card.at} />}
        {placed.column === "working" && !queued && <Lasts since={placed.card.since} />}
        {placed.column === "waiting" && <Ago when={placed.card.since} />}
        {placed.column === "ended" && <EndedAt when={placed.card.ended} />}
      </div>
      <h3 className="line-clamp-2 wrap-anywhere text-pretty font-medium leading-[1.38]">
        <CardLink className={cover} placed={placed}>
          <span data-title="">{workTitle(placed)}</span>
        </CardLink>
      </h3>
      {placed.column === "issues" && <IssueFoot issue={placed.card} />}
      {placed.column === "working" && <WorkFoot work={placed.card} />}
      {placed.column === "waiting" && <WaitFoot wait={placed.card} />}
      {placed.column === "ended" && (
        <div className={foot}>
          <StateIcon standing={standingOf(placed)} />
          <EndedAs doing={publishes(placed.card, setting.frame)} kind={placed.card.kind} />
        </div>
      )}
      {!setting.phone && actions.length > 0 && (
        <span className="absolute end-1.25 top-1.25 z-2 flex gap-px rounded-app-row border border-app-line bg-app-card p-px opacity-0 shadow-app transition-opacity duration-100 focus-within:opacity-100 group-hover:opacity-100">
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

// IssueFoot is what an issue says of itself, when it says anything: when it starts, that it is not defined, or its labels.
function IssueFoot({ issue }: { issue: BoardIssue }) {
  if (issue.starts !== "after" && !isUndefined(issue) && !issue.labels?.length) return null;
  return (
    <div className={foot}>
      <StartsWhen issue={issue} />
      <Undefined issue={issue} />
      {issue.labels?.slice(0, 2).map((name) => (
        <span className="flex min-w-0" key={name}>
          <Label name={name} />
        </span>
      ))}
    </div>
  );
}

function WorkFoot({ work }: { work: BoardWork }) {
  const standing = <StateIcon standing={standingOf({ column: "working", card: work })} />;
  if (work.state === "queued")
    return (
      <div className={cn(foot, "items-start")}>
        <span className="flex h-lh shrink-0 items-center">{standing}</span>
        <QueuedFor className="wrap-anywhere" work={work} />
      </div>
    );
  return (
    <>
      <Steps phase={work.phase} />
      <div className={foot}>
        {standing}
        <Doing bare className="min-w-0 flex-1" work={work} />
        <Lines added={work.additions} taken={work.deletions} />
      </div>
    </>
  );
}

// WaitFoot is a work that asks the user, or a pull request that goes in on its own or waits for its turn, which takes the
// lines it needs to say behind which one.
function WaitFoot({ wait }: { wait: BoardWait }) {
  const turn = wait.pull?.waits_turn && goesInOf(wait.pull);
  return (
    <div className={cn(foot, turn && "items-start")}>
      <span className="flex h-lh shrink-0 items-center">
        <StateIcon standing={standingOf({ column: "waiting", card: wait })} />
      </span>
      <Asks wait={wait} />
      {wait.pull?.auto && !turn && <span className="min-w-0 truncate">{t("prs.waits")}</span>}
      {turn && <span className="min-w-0 wrap-anywhere">{turn}</span>}
      <span className="flex-1" />
      {wait.pull && <Lines added={wait.pull.additions} taken={wait.pull.deletions} />}
    </div>
  );
}
