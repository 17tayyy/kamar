import type { ReactNode } from "react";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import type { Placed } from "~/data/board";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import {
  Ago,
  Alone,
  Asks,
  Behind,
  Doing,
  EndedAs,
  EndedAt,
  Files,
  gistOf,
  hintOf,
  Label,
  Lasts,
  Lines,
  MachineOf,
  Priority,
  pullOf,
  QueuedFor,
  Ref,
  Risk,
  standingOf,
  Steps,
  Undefined,
  workedOf,
} from "./BoardBits";
import { actionsOf, publishes } from "./boardActions";
import { CardLink, cover, nameOf, type Setting, useIsOpen, workTitle } from "./BoardCard";
import { BoardMenu } from "./BoardMenu";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";
import { goesInOf } from "./workActions";

// facts are what a row says beside its title: they leave a list made narrow by what is open beside it.
const facts = "contents @max-[600px]:hidden";

// BoardRow is a card of the board in a line, or in two or three on a phone. The states and the titles go one under the other
// all down the list, whatever the group: what not every row has goes after them.
export function BoardRow({ placed, setting }: { placed: Placed; setting: Setting }) {
  const { card } = placed;
  const actions = actionsOf(placed, setting);
  const isOpen = useIsOpen(placed);
  const { phone } = setting;
  const ranked = placed.column === "issues" && !!placed.card.priority;
  const title = (
    <h3
      className={cn(
        "min-w-0 font-medium",
        phone ? "line-clamp-2 flex-1 wrap-anywhere leading-[1.35]" : isNow(placed) ? "max-w-max flex-[1_1_40cqw] truncate" : "max-w-full truncate",
      )}
    >
      <CardLink className={cover} placed={placed}>
        <span data-title="">{workTitle(placed)}</span>
      </CardLink>
    </h3>
  );
  const mark = (
    <span className="flex w-4 shrink-0" title={card.project}>
      {card.project && (
        <>
          <ProjectMark at={Math.max(0, setting.places.indexOf(card.project))} name={card.project} />
          <span className="sr-only">{card.project}</span>
        </>
      )}
    </span>
  );
  return (
    <article
      aria-current={isOpen || undefined}
      className={cn(
        "relative isolate flex border-app-line/60 border-b px-4.5 transition-colors duration-100 hover:bg-app-hov has-[[data-title]:focus-visible]:outline-2 has-[[data-title]:focus-visible]:outline-app-on has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-app-on has-[a:focus-visible]:-outline-offset-2 aria-[current=true]:bg-app-sel aria-[current=true]:[--app-track:var(--app-line2)] phone:px-4",
        phone ? "items-start gap-2.5 py-2.75" : "h-8.5 items-center gap-2.5",
      )}
      data-card={nameOf(placed)}
      data-column={placed.column}
      title={hintOf(placed)}
      {...contextMenu(actions.length ? () => <BoardMenu actions={actions} close={closeMenu} /> : null)}
    >
      <span className={cn("flex shrink-0", phone && "h-5 items-center")}>
        <StateIcon standing={standingOf(placed)} />
      </span>
      {phone ? (
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-start gap-2">
            {title}
            <span className="shrink-0 text-app leading-5 text-app-mut">
              <When placed={placed} />
            </span>
          </div>
          <div className="mt-0.75 flex min-w-0 items-center gap-2 text-app text-app-mut">
            {placed.column === "waiting" && <Asks wait={placed.card} />}
            <Beside className="min-w-0 flex-1 truncate" placed={placed} />
            {placed.column === "issues" && <Priority issue={placed.card} />}
            <RowRef placed={placed} />
            {mark}
          </div>
        </div>
      ) : (
        <>
          {/* A title keeps two fifths of its row at least. What a row is about shows after it where there is room for some words
              of it, and else drops out of sight, as the facts do from the first one. */}
          <div className="flex h-5 min-w-[40cqw] flex-1 flex-wrap items-center gap-x-2.5 overflow-hidden leading-5">
            {title}
            <Beside className="min-w-0 flex-[1_1_150px] truncate text-app-mut text-app-sm leading-5 @max-[600px]:hidden" placed={placed} />
          </div>
          <span className="flex min-w-0 items-center gap-3 text-app-mut text-app-sm">
            {placed.column === "waiting" && <Asks wait={placed.card} />}
            {/* What goes first here takes no room: without it the reference, the only one left, would be cut and not leave. */}
            <span
              className={cn(
                "flex h-5.5 min-w-0 flex-row-reverse flex-wrap items-center gap-x-3 overflow-hidden before:-ms-3 before:h-full before:content-['']",
                !ranked && "@max-[600px]:hidden",
              )}
            >
              <span className={facts}>
                {/* One under way or ended with no reference keeps the place of it, for the lines of all to be in one column. */}
                <span className={cn("flex shrink-0 justify-end", isNow(placed) || placed.column === "ended" ? "min-w-18.5" : "empty:hidden")}>
                  <RowRef placed={placed} />
                </span>
              </span>
              {ranked && <Priority issue={placed.card} />}
              <span className={facts} data-facts="">
                <Facts placed={placed} setting={setting} />
              </span>
            </span>
            {mark}
            <span className="flex w-13 shrink-0 justify-end">
              <When placed={placed} />
            </span>
          </span>
        </>
      )}
    </article>
  );
}

// isNow says whether a card is under way: what it does or waits for matters more than the end of a long title.
const isNow = ({ column }: Placed) => column === "working" || column === "waiting";

// RowRef is the reference of a card, or its pull request with none.
function RowRef({ placed }: { placed: Placed }) {
  if (placed.column === "ideas") return null;
  if (placed.card.issue) return <Ref bare card={placed.card} />;
  const pull = pullOf(placed);
  return pull ? <span className="shrink-0 whitespace-nowrap tabular-nums">PR {pull}</span> : null;
}

// Beside is what a row says after its title: what its agent does, why it waits, or what it is about.
function Beside({ placed, className }: { placed: Placed; className: string }) {
  const says = (what: ReactNode, title?: string) => (
    <span className={className} data-beside="" title={title}>
      {what}
    </span>
  );
  if (placed.column === "working")
    return placed.card.state === "queued" ? <QueuedFor className={className} work={placed.card} /> : <Doing className={className} work={placed.card} />;
  const pull = placed.column === "waiting" ? placed.card.pull : undefined;
  const goes = pull && placed.column === "waiting" && placed.card.kind === "pull" ? (pull.waits_turn ? goesInOf(pull) : pull.auto && t("prs.waits")) : "";
  if (goes) return says(goes, goes);
  const gist = gistOf(placed);
  return gist ? says(gist) : null;
}

function When({ placed }: { placed: Placed }) {
  if (placed.column === "working") return <Lasts since={placed.card.since} />;
  if (placed.column === "waiting") return <Ago when={placed.card.since} />;
  if (placed.column === "ended") return <EndedAt when={placed.card.ended} />;
  return <Ago when={placed.card.at} />;
}

// wide are what only a wide list has room for beside the rest.
const wide = "@max-[1300px]:hidden";

// Facts go from the end of the row to its start: those that leave first where they do not fit are the last.
function Facts({ placed, setting }: { placed: Placed; setting: Setting }) {
  switch (placed.column) {
    case "ideas":
      return <Files n={placed.card.files} />;
    case "issues":
      return (
        <>
          {placed.card.labels
            ?.slice(0, 2)
            .map((name, i) => (
              <span className={cn("flex max-w-30", i ? "@max-[900px]:hidden" : "@max-[760px]:hidden")} key={name}>
                <Label name={name} />
              </span>
            ))
            .reverse()}
          <Files n={placed.card.files} />
          <Alone issue={placed.card} />
          <Undefined issue={placed.card} />
          <span className="flex min-w-0 max-w-57.5 empty:hidden @max-[900px]:hidden">
            <Behind issue={placed.card} />
          </span>
        </>
      );
    case "working":
      if (placed.card.state === "queued") return null;
      return (
        <>
          <Changed added={placed.card.additions} taken={placed.card.deletions} />
          <Computer machine={placed.card.machine} />
          <Round n={placed.card.round} />
          <span className="w-22 shrink-0 @max-[760px]:hidden">
            <Steps phase={placed.card.phase} />
          </span>
        </>
      );
    case "waiting": {
      const { pull, round, machine, additions, deletions } = placed.card;
      return (
        <>
          <Changed added={pull?.additions || additions || 0} taken={pull?.deletions || deletions || 0} />
          <Computer machine={machine} />
          <Round n={round} />
          {pull?.risk && <Risk level={pull.risk} />}
        </>
      );
    }
    case "ended": {
      const { kind, additions = 0, deletions = 0 } = placed.card;
      return (
        <>
          <span className="flex min-w-35.5 max-w-60 justify-end">
            <EndedAs doing={publishes(placed.card, setting.frame)} kind={kind} />
          </span>
          <Changed added={additions} taken={deletions} />
          <span className={cn("shrink-0 whitespace-nowrap tabular-nums", wide)}>{workedOf(placed.card).join(" · ")}</span>
        </>
      );
    }
  }
}

const Round = ({ n }: { n?: number }) => (n ? <span className={cn("inline-block shrink-0 whitespace-nowrap first-letter:uppercase", wide)}>{t("board.round", { n })}</span> : null);

const Computer = ({ machine }: { machine?: string }) => (
  <span className="flex min-w-0 max-w-40 empty:hidden @max-[900px]:hidden">
    <MachineOf always machine={machine} />
  </span>
);

// Changed are the lines of a work, one under the other all down the list.
const Changed = ({ added, taken }: { added: number; taken: number }) => (
  <span className="flex min-w-22 shrink-0 justify-end">
    <Lines added={added} taken={taken} />
  </span>
);
