import { CircleDot, Ellipsis, GitPullRequest, Play, RotateCcw, Square } from "lucide-react";
import type { DragEvent, ReactNode } from "react";
import { closeMenu, contextMenu, openMenu } from "~/components/work/ContextMenu";
import { asks, isReview, type Group, type Placed } from "~/data/board";
import { repoApart } from "~/data/frame";
import { workOf } from "~/data/whole";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { titled } from "~/work/format";
import {
  Ago,
  Behind,
  EndedAs,
  EndedAt,
  FactsOf,
  From,
  Gist,
  gistOf,
  goesOf,
  hintOf,
  Label,
  Lasts,
  LastTool,
  Lines,
  MachineOf,
  Priority,
  PullFacts,
  pullOf,
  pullStands,
  QueuedFor,
  rankOf,
  Ref,
  Spins,
  standingOf,
  StateWords,
  Steps,
  whole,
  workedOf,
} from "./BoardBits";
import { actionsOf, addressOf, isAway, publishes, type Action, type Around } from "./boardActions";
import { BoardMenu } from "./BoardMenu";
import { focus } from "./look";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";

export interface Setting extends Around {
  phone: boolean;
}

export interface Drag {
  onDragStart: (placed: Placed) => void;
  onDragEnd: () => void;
}

const line = "flex min-w-0 items-center gap-2 text-app-mut text-app-sm";
const quick = "grid h-5.5 w-6 cursor-pointer place-items-center rounded-app-badge text-app-mut hover:bg-app-hov hover:text-app-fg [&>svg]:size-3.25";

// The one thing done most with a card has its own button beside that of the menu, under the pointer.
const quickly: Partial<Record<Action["does"], typeof Play>> = { issue: CircleDot, start: Play, stop: Square, anew: RotateCcw };

// cover has the link of a card or a row take all of it, over what it says and under what can be pressed by itself.
export const cover = "outline-none after:absolute after:inset-0 after:z-1";

export function CardLink({ placed, group, className, children }: { placed: Placed; group?: Group; className?: string; children: ReactNode }) {
  const to = addressOf(placed, group);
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

// workTitle is what a card is of, without the reference it has beside it. What a work asks is in the inbox.
export const workTitle = ({ card }: Placed) => titled(unmarked(card.title), "issue" in card ? card.issue : undefined);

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
        "group relative isolate flex w-full shrink-0 flex-col rounded-app-card border border-app-line p-3 transition-[border-color,box-shadow] duration-150 hover:border-app-line2 motion-reduce:transition-none has-[[data-title]:focus-visible]:outline-2 has-[[data-title]:focus-visible]:outline-app-blue has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-app-blue",
        !queued && "bg-app-card shadow-app",
        // Open, its edge is that of the one chosen: dashes beside the ring leave it full of holes.
        queued && !isOpen && "border-app-line2 border-dashed",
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
      <CardTop doing={placed.column === "ended" ? publishes(placed.card, setting.frame) : undefined} placed={placed} />
      <h3 className="mt-1.5 line-clamp-5 first:mt-0 shrink-0 wrap-anywhere text-pretty font-medium">
        <CardLink className={cover} group={setting.group} placed={placed}>
          <span data-title="">{workTitle(placed)}</span>
        </CardLink>
      </h3>
      <Gist className="mt-1">{gistOf(placed)}</Gist>
      <CardFacts placed={placed} />
      <CardFoot placed={placed} setting={setting} />
      {!setting.phone && actions.length > 0 && (
        <span className="absolute end-1.5 top-1.5 z-2 flex gap-px rounded-app-row border border-app-line bg-app-card p-px opacity-0 shadow-app transition-opacity duration-100 focus-within:opacity-100 group-hover:opacity-100">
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

// CardTop is what a card is known by, over its title, and at its end how it stands or how much it matters.
export function CardTop({ placed, doing }: { placed: Placed; doing?: string }) {
  const { card, column } = placed;
  const issue = column === "ideas" ? undefined : card.issue;
  const pull = pullOf(placed);
  const runs = column === "working" && card.state !== "queued";
  // An issue with neither a reference nor a priority starts by its title.
  if (column === "issues" && !issue && !pull && !card.priority) return null;
  return (
    <div className={cn(line, "min-h-4.5 shrink-0")} data-top="">
      {column === "ideas" && <From idea={card} />}
      {(issue || pull) && (
        <span className="flex shrink-0 items-center">
          {issue && <Ref bare card={card} />}
          {issue && pull && <Dot />}
          {pull && (
            <span className="flex items-center gap-1.5 whitespace-nowrap tabular-nums">
              {!issue && <GitPullRequest className="size-3.5 shrink-0" />}
              PR {pull}
            </span>
          )}
        </span>
      )}
      <span className={cn(whole, "min-w-3.5 justify-end gap-x-1.5 text-app-fg2")} data-stands={column}>
        {column === "issues" && !!card.priority && (
          <>
            <span>
              <Priority issue={card} />
            </span>
            <span aria-hidden="true" data-rank="">
              {rankOf(card)}
            </span>
          </>
        )}
        {column !== "ideas" && column !== "issues" && (
          <>
            <span>{runs ? <Spins /> : ((column === "waiting" ? pullStands(card)?.icon : undefined) ?? <StateIcon standing={standingOf(placed)} />)}</span>
            <span>{column === "ended" ? <EndedAs doing={doing} kind={card.kind} /> : <StateWords placed={placed} />}</span>
          </>
        )}
      </span>
    </div>
  );
}

const Dot = () => (
  <span aria-hidden="true" className="mx-0.75">
    ·
  </span>
);

const facts = "mt-2 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 text-app-mut text-app-sm empty:hidden";

// CardFacts are what else there is to know of a card: how far a work is, what it took, and what an issue goes after.
export function CardFacts({ placed }: { placed: Placed }) {
  switch (placed.column) {
    case "ideas":
      return (
        <div className={facts} data-facts="">
          {!!placed.card.files && <span>{tn("own.filesOn", placed.card.files)}</span>}
        </div>
      );
    case "issues":
      return (
        <div className={facts} data-facts="">
          <Behind issue={placed.card} />
          <FactsOf issue={placed.card} />
          {!!placed.card.labels?.length && (
            <span className="flex min-w-0 max-w-full flex-wrap gap-1.25">
              {placed.card.labels.slice(0, 2).map((name) => (
                <Label key={name} name={name} />
              ))}
            </span>
          )}
        </div>
      );
    case "working": {
      const work = placed.card;
      if (work.state === "queued")
        return (
          <div className={facts} data-facts="">
            <QueuedFor className="wrap-anywhere" work={work} />
          </div>
        );
      return (
        <>
          <div className={facts} data-facts="">
            <Steps phase={work.phase} />
            {!!work.round && <span className="shrink-0">{t("board.round", { n: work.round })}</span>}
            <span className="ms-auto flex">
              <Lines added={work.additions} taken={work.deletions} />
            </span>
          </div>
          <LastTool className="mt-1 text-app-mut text-app-sm" work={work} />
        </>
      );
    }
    case "waiting": {
      const { pull, ...wait } = placed.card;
      const goes = goesOf(placed);
      return (
        <div className={facts} data-facts="">
          {goes && <span className="min-w-0 wrap-anywhere">{goes}</span>}
          {asks(placed.card) ? !!wait.round && <span>{t("board.round", { n: wait.round })}</span> : pull && <PullFacts pull={pull} task={wait.task} />}
          <span className="ms-auto flex">
            <Lines added={(asks(placed.card) && wait.additions) || pull?.additions || 0} taken={(asks(placed.card) && wait.deletions) || pull?.deletions || 0} />
          </span>
        </div>
      );
    }
    case "ended":
      return (
        <div className={facts} data-facts="">
          {/* Each of them whole, and on the line of the changed ones where it fits. */}
          <span className="contents">
            {workedOf(placed.card).map((it, i, all) => (
              <span className="-me-3 whitespace-pre last:me-0" key={it}>
                {it + (i < all.length - 1 ? " · " : "")}
              </span>
            ))}
          </span>
          <span className="ms-auto flex">
            <Lines added={placed.card.additions || 0} taken={placed.card.deletions || 0} />
          </span>
        </div>
      );
  }
}

// CardFoot is whose a card is, where it runs and when. A pull request to review runs nowhere: it says its repository where
// its project has several.
function CardFoot({ placed, setting }: { placed: Placed; setting: Setting }) {
  const { card, column } = placed;
  const reviewed = column === "waiting" && isReview(card);
  const repo = reviewed ? repoApart(setting.frame.projects, card.repo) : "";
  return (
    <div className={cn(line, "mt-2.5")} data-foot="">
      {card.project && (
        <>
          <ProjectMark name={card.project} />
          <span className="min-w-0 truncate text-app-fg2">{card.project}</span>
        </>
      )}
      {repo && (
        <span className="-ms-2 flex min-w-0" data-repo="" title={card.repo}>
          <Dot />
          <span className="min-w-0 truncate">{repo}</span>
        </span>
      )}
      {column !== "ideas" && column !== "ended" && !reviewed && <MachineOf machine={card.machine} />}
      <span className="ms-auto shrink-0">
        {(column === "ideas" || column === "issues") && <Ago when={card.at} />}
        {column === "working" && <Lasts since={card.since} />}
        {column === "waiting" && <Ago when={card.since} />}
        {column === "ended" && <EndedAt when={card.ended} />}
      </span>
    </div>
  );
}
