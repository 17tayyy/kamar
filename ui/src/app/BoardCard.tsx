import { CircleDot, Ellipsis, Play, RotateCcw, Square } from "lucide-react";
import type { DragEvent, ReactNode } from "react";
import { closeMenu, contextMenu, openMenu } from "~/components/work/ContextMenu";
import { asks, type BoardEnded, type BoardIssue, type BoardWait, type BoardWork, type Placed } from "~/data/board";
import { workOf } from "~/data/whole";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import {
  Ago,
  Asks,
  Behind,
  EndedAs,
  EndedAt,
  FactsOf,
  From,
  Gist,
  gistOf,
  hintOf,
  Label,
  Lasts,
  LastTool,
  Lines,
  MachineOf,
  phaseText,
  Priority,
  pullOf,
  QueuedFor,
  rankOf,
  Ref,
  standingOf,
  Steps,
  workedOf,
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

const line = "flex min-h-4.5 min-w-0 items-center gap-1.75 text-app-mut text-app-xs phone:text-app";
const foot = "mt-2.25";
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
        "group relative isolate flex w-full shrink-0 flex-col rounded-app-card border border-app-line px-3 pt-2.5 pb-2.75 transition-[border-color,box-shadow,transform] duration-150 ease-app hover:-translate-y-px hover:border-app-line2 motion-reduce:transform-none motion-reduce:transition-none has-[[data-title]:focus-visible]:outline-2 has-[[data-title]:focus-visible]:outline-app-on has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-app-on phone:px-3.5 phone:pt-3 phone:pb-3.25 phone:text-[15px]",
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
      <CardTop placed={placed} places={setting.places} />
      <h3 className="mt-1.5 line-clamp-2 shrink-0 wrap-anywhere text-pretty font-[550] leading-[1.4]">
        <CardLink className={cover} placed={placed}>
          <span data-title="">{workTitle(placed)}</span>
        </CardLink>
      </h3>
      {/* What is under way has more to say under it. */}
      <Gist className={cn("mt-1", (placed.column === "waiting" || (placed.column === "working" && !queued)) && "line-clamp-2")}>{gistOf(placed)}</Gist>
      {placed.column === "ideas" && (
        <div className={cn(line, foot, "gap-x-2.5")}>
          <From idea={placed.card} />
          {!!placed.card.files && <span className="shrink-0">{tn("own.filesOn", placed.card.files)}</span>}
        </div>
      )}
      {placed.column === "issues" && <IssueFoot issue={placed.card} />}
      {placed.column === "working" && <WorkFoot work={placed.card} />}
      {placed.column === "waiting" && <WaitFoot wait={placed.card} />}
      {placed.column === "ended" && <EndedFoot doing={publishes(placed.card, setting.frame)} ended={placed.card} />}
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

// CardTop is whose a card is, over its title: its project, its reference and its pull request, or the name of the project
// with neither, and at its end how much it matters and when.
function CardTop({ placed, places }: { placed: Placed; places: string[] }) {
  const { card, column } = placed;
  const issue = column === "ideas" ? undefined : card.issue;
  const pull = pullOf(placed);
  const named = !issue && !pull;
  return (
    <div className={cn(line, "shrink-0")} data-top="">
      {card.project && (
        <span className="shrink-0" title={card.project}>
          <ProjectMark at={Math.max(0, places.indexOf(card.project))} name={card.project} />
        </span>
      )}
      {card.project && <span className={named ? "min-w-0 truncate" : "sr-only"}>{card.project}</span>}
      {issue && <Ref bare card={card} />}
      {issue && pull && <Dot />}
      {pull && <span className="min-w-0 truncate tabular-nums">PR {pull}</span>}
      {/* Beside a long reference what goes out of sight is how much it matters, and neither of them is cut. */}
      <span className="flex h-4.5 min-w-min flex-1 flex-row-reverse flex-wrap items-center gap-x-1.75 overflow-hidden phone:h-5">
        {(column === "ideas" || column === "issues") && <Ago when={card.at} />}
        {column === "working" && <Lasts since={card.since} />}
        {column === "waiting" && <Ago when={card.since} />}
        {column === "ended" && <EndedAt when={card.ended} />}
        {column === "issues" && !!card.priority && (
          <span className="flex h-full items-center gap-1">
            <Priority issue={card} />
            <span aria-hidden="true" className="@max-[300px]:hidden" data-rank="">
              {rankOf(card)}
            </span>
          </span>
        )}
      </span>
    </div>
  );
}

const Dot = () => <span aria-hidden="true">·</span>;

// Said are things a card says one after the other, with a dot between them. What a narrow card has no room for drops out of
// sight whole, from the last one.
function Said({ children }: { children: ReactNode[] }) {
  const said = children.filter(Boolean);
  if (!said.length) return null;
  return (
    <div className="flex h-4.5 min-w-0 shrink-0 flex-wrap items-center gap-x-1.25 overflow-hidden text-app-mut text-app-xs phone:h-5 phone:text-app">
      {said.map((what, i) => (
        <span className="flex h-full min-w-0 max-w-full items-center gap-1.25" key={i}>
          {i > 0 && <Dot />}
          {what}
        </span>
      ))}
    </div>
  );
}

const roundOf = (n?: number) => !!n && <span className="inline-block shrink-0 first-letter:uppercase">{t("board.round", { n })}</span>;

// IssueFoot is what else there is to know of an issue: what it goes after, its labels, what it takes, who opened it and where
// it is to run.
function IssueFoot({ issue }: { issue: BoardIssue }) {
  return (
    <div className="mt-2.25 flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1 text-app-mut text-app-xs empty:hidden phone:text-app" data-facts="">
      <Behind issue={issue} />
      {!!issue.labels?.length && (
        <span className="flex min-w-0 max-w-full gap-1.25">
          {issue.labels.slice(0, 2).map((name) => (
            <Label key={name} name={name} />
          ))}
        </span>
      )}
      <FactsOf issue={issue} />
      <MachineOf always machine={issue.machine} />
    </div>
  );
}

function WorkFoot({ work }: { work: BoardWork }) {
  const standing = <StateIcon standing={standingOf({ column: "working", card: work })} />;
  if (work.state === "queued")
    return (
      <div className={cn(line, foot, "items-start")}>
        <span className="flex h-lh shrink-0 items-center">{standing}</span>
        <QueuedFor className="wrap-anywhere" work={work} />
      </div>
    );
  return (
    <>
      <span className="mt-2.5 mb-1.75 block">
        <Steps phase={work.phase} />
      </span>
      <div className={cn(line, "items-start")}>
        <span className="flex h-lh shrink-0 items-center">{standing}</span>
        <span className="min-w-0 wrap-anywhere font-medium text-app-fg2" data-phase="">
          {phaseText(work)}
        </span>
        <span className="flex-1" />
        <Lines added={work.additions} taken={work.deletions} />
      </div>
      <LastTool className="min-h-4.5 text-app-mut text-app-xs phone:text-app" work={work} />
      <Said>{[roundOf(work.round), work.machine && <MachineOf always machine={work.machine} />]}</Said>
    </>
  );
}

// WaitFoot is a work that asks the user, or a pull request that goes in on its own or waits for its turn, which takes the
// lines it needs to say behind which one.
function WaitFoot({ wait }: { wait: BoardWait }) {
  const { pull, machine } = wait;
  const goes = pull && !asks(wait) && ((pull.waits_turn && goesInOf(pull)) || (pull.auto && t("prs.waits")));
  const lines = asks(wait)
    ? { added: wait.additions || pull?.additions || 0, taken: wait.deletions || pull?.deletions || 0 }
    : { added: pull?.additions || 0, taken: pull?.deletions || 0 };
  return (
    <>
      <div className={cn(line, foot, "items-start")}>
        <span className="flex h-lh shrink-0 items-center">
          <StateIcon standing={standingOf({ column: "waiting", card: wait })} />
        </span>
        <Asks wait={wait} />
        {goes && <span className="min-w-0 wrap-anywhere">{goes}</span>}
        <span className="flex-1" />
        <Lines {...lines} />
      </div>
      <Said>
        {[
          asks(wait) ? roundOf(wait.round) : !!pull?.rounds && <span className="shrink-0">{tn("board.rounds", pull.rounds)}</span>,
          machine && <MachineOf always machine={machine} />,
        ]}
      </Said>
    </>
  );
}

function EndedFoot({ ended, doing }: { ended: BoardEnded; doing?: string }) {
  return (
    <>
      <div className={cn(line, foot, "items-start")}>
        <span className="flex h-lh shrink-0 items-center">
          <StateIcon standing={standingOf({ column: "ended", card: ended })} />
        </span>
        <EndedAs doing={doing} kind={ended.kind} />
        <span className="flex-1" />
        <Lines added={ended.additions || 0} taken={ended.deletions || 0} />
      </div>
      <Said>
        {workedOf(ended).map((what) => (
          <span className="shrink-0 whitespace-nowrap tabular-nums" key={what}>
            {what}
          </span>
        ))}
      </Said>
    </>
  );
}
