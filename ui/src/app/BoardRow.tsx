import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import { asks, isReview, type BoardPull, type Placed } from "~/data/board";
import { repoApart } from "~/data/frame";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import {
  Ago,
  Alone,
  Behind,
  EndedAs,
  EndedAt,
  Files,
  gistOf,
  goesOf,
  hintOf,
  Label,
  Lasts,
  LastTool,
  Lines,
  MachineOf,
  Priority,
  pullOf,
  QueuedFor,
  Ref,
  Risk,
  standingOf,
  StateWords,
  Undefined,
  workedOf,
} from "./BoardBits";
import { actionsOf, publishes } from "./boardActions";
import { CardLink, cover, nameOf, type Setting, useIsOpen, workTitle } from "./BoardCard";
import { BoardMenu } from "./BoardMenu";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";

// BoardRow is a card of the board in a line, or in the few a title needs on a phone. How each stands, what it is known by
// and its title go one under the other all down the list; what not every row has goes after them.
export function BoardRow({ placed, setting }: { placed: Placed; setting: Setting }) {
  const { card } = placed;
  const actions = actionsOf(placed, setting);
  const isOpen = useIsOpen(placed);
  const { phone } = setting;
  const ranked = placed.column === "issues" && !!placed.card.priority;
  const title = (
    <h3 className={cn("min-w-0 font-medium", phone ? "line-clamp-4 wrap-anywhere" : "max-w-full truncate")}>
      <CardLink className={cover} group={setting.group} placed={placed}>
        <span data-title="">{workTitle(placed)}</span>
      </CardLink>
    </h3>
  );
  const mark = card.project ? (
    <span className="flex shrink-0" title={card.project}>
      <ProjectMark name={card.project} />
      <span className="sr-only">{card.project}</span>
    </span>
  ) : (
    !phone && <span className="w-4.5 shrink-0" />
  );
  return (
    <article
      aria-current={isOpen || undefined}
      className={cn(
        "relative isolate flex gap-2.5 rounded-app-row px-3 transition-colors duration-100 hover:bg-app-hov has-[[data-title]:focus-visible]:outline-2 has-[[data-title]:focus-visible]:outline-app-blue has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-app-blue has-[a:focus-visible]:-outline-offset-2 aria-[current=true]:bg-app-sel",
        phone ? "items-start py-2.75" : "h-10 items-center",
      )}
      data-card={nameOf(placed)}
      data-column={placed.column}
      title={hintOf(placed)}
      {...contextMenu(actions.length ? () => <BoardMenu actions={actions} close={closeMenu} /> : null)}
    >
      <span className={cn("mx-px flex shrink-0", phone && "h-lh items-center")}>
        <StateIcon standing={standingOf(placed)} />
      </span>
      {phone ? (
        <div className="min-w-0 flex-1">
          {title}
          <Why placed={placed} />
          <div className="mt-1.5 flex min-w-0 items-center gap-1.5 text-app-mut text-app-sm" data-under="">
            {mark}
            <RowRef placed={placed} />
            {refOf(placed) && !asksUser(placed) && placed.column !== "issues" && <span aria-hidden="true">·</span>}
            <Words className="min-w-0 truncate" placed={placed} setting={setting} />
            {ranked && <Priority issue={placed.card} />}
            <span className="ms-auto shrink-0 ps-2">
              <When placed={placed} />
            </span>
          </div>
        </div>
      ) : (
        <>
          {placed.column !== "ideas" && (
            <span className="min-w-14.5 shrink-0 text-app-mut text-app-sm">
              <RowRef placed={placed} />
            </span>
          )}
          {/* A title keeps two fifths of its row at least. What a row is about shows after it where there is room for some words
              of it, and else drops out of sight, as the facts do from the first one. */}
          <div className="flex h-5 min-w-[40cqw] flex-1 flex-wrap items-center gap-x-2.5 overflow-hidden">
            {title}
            <Beside className="min-w-0 flex-[1_1_150px] truncate text-app-md text-app-mut leading-5 @max-[600px]:hidden" placed={placed} />
          </div>
          <span className="flex min-w-0 items-center gap-4 text-app-mut text-app-sm">
            <span className="flex h-5 min-w-0 flex-row-reverse flex-wrap items-center gap-x-4 overflow-hidden empty:hidden @max-[900px]:hidden" data-facts="">
              <Facts placed={placed} setting={setting} />
            </span>
            {ranked && <Priority issue={placed.card} />}
            <Words className={cn("shrink-0 whitespace-nowrap", !asksUser(placed) && "@max-[600px]:hidden")} placed={placed} setting={setting} />
            {mark}
            <span className="flex w-13.5 shrink-0 justify-end">
              <When placed={placed} />
            </span>
          </span>
        </>
      )}
    </article>
  );
}

const asksUser = (p: Placed) => p.column === "waiting" && asks(p.card);

// Words say how a row stands beside its title: what it asks for goes last out of a list made narrow.
function Words({ placed, setting, className }: { placed: Placed; setting: Setting; className: string }) {
  if (placed.column === "ended")
    return (
      <span className={cn("flex min-w-19.5 justify-end whitespace-pre phone:min-w-0", className)}>
        {setting.group === "review" && <span className="text-app-fg2">{`PR ${pullOf(placed)} · `}</span>}
        <EndedAs doing={publishes(placed.card, setting.frame)} kind={placed.card.kind} />
      </span>
    );
  if (placed.column === "issues") return setting.phone ? <Behind issue={placed.card} /> : null;
  if (placed.column === "ideas") return null;
  if (placed.column === "working" && placed.card.state === "queued") return setting.phone ? <QueuedFor className={className} work={placed.card} /> : null;
  return (
    <span className={cn("text-end text-app-fg2 @min-[900px]:min-w-35.5", className)}>
      {/* The reference of a row is that of its issue: its pull request goes with how it stands. */}
      {placed.column === "waiting" && placed.card.kind === "pull" && placed.card.issue && `PR ${pullOf(placed)} · `}
      <StateWords placed={placed} />
      {(placed.column === "working" || asksUser(placed)) && !!placed.card.round && (
        <span className="@max-[600px]:hidden">{" · " + t("board.round", { n: placed.card.round })}</span>
      )}
    </span>
  );
}

// Why is what a phone says of what runs, of a work that did not come out, or of a pull request that goes in on its own.
function Why({ placed }: { placed: Placed }) {
  if (placed.column === "working" && placed.card.state !== "queued") return <LastTool className="mt-0.75 text-app-md text-app-mut" work={placed.card} />;
  const says = placed.column === "ended" ? hintOf(placed) : goesOf(placed);
  return says ? <p className="mt-0.75 line-clamp-2 wrap-anywhere text-app-md text-app-mut">{says}</p> : null;
}

const refOf = (p: Placed) => p.column !== "ideas" && (p.card.issue || pullOf(p));

// RowRef is the reference of a card, or its pull request with none.
function RowRef({ placed }: { placed: Placed }) {
  if (placed.column === "ideas") return null;
  if (placed.card.issue) return <Ref card={placed.card} plain />;
  const pull = pullOf(placed);
  return pull ? <span className="shrink-0 whitespace-nowrap tabular-nums">PR {pull}</span> : null;
}

// Beside is what a row says after its title: what its agent does, why it waits, or what it is about.
function Beside({ placed, className }: { placed: Placed; className: string }) {
  const about = goesOf(placed) || gistOf(placed);
  const says = about ? (
    <span className={className} data-beside="" title={goesOf(placed) || undefined}>
      {about}
    </span>
  ) : null;
  if (placed.column !== "working") return says;
  if (placed.card.state === "queued") return <QueuedFor className={className} work={placed.card} />;
  return (
    <LastTool className={className} work={placed.card}>
      {says}
    </LastTool>
  );
}

function When({ placed }: { placed: Placed }) {
  if (placed.column === "working") return <Lasts since={placed.card.since} />;
  if (placed.column === "waiting") return <Ago when={placed.card.since} />;
  if (placed.column === "ended") return <EndedAt when={placed.card.ended} />;
  return <Ago when={placed.card.at} />;
}

// Facts go from the end of the row to its start: those that leave first where they do not fit are the last.
function Facts({ placed, setting }: { placed: Placed; setting: Setting }) {
  switch (placed.column) {
    case "ideas":
      return <Files n={placed.card.files} />;
    case "issues":
      return (
        <>
          <span className="flex min-w-0 max-w-57.5 empty:hidden">
            <Behind issue={placed.card} />
          </span>
          <Undefined issue={placed.card} />
          <Alone issue={placed.card} />
          <Files n={placed.card.files} />
          {placed.card.labels
            ?.slice(0, 2)
            .map((name, i) => (
              <span className={cn("flex max-w-30", i && "@max-[1010px]:hidden")} key={name}>
                <Label name={name} />
              </span>
            ))
            .reverse()}
        </>
      );
    case "working":
      if (placed.card.state === "queued") return null;
      return (
        <>
          <Changed added={placed.card.additions} taken={placed.card.deletions} />
          <Computer machine={placed.card.machine} />
        </>
      );
    case "waiting": {
      const { pull, machine, additions, deletions } = placed.card;
      return (
        <>
          <Changed added={pull?.additions || additions || 0} taken={pull?.deletions || deletions || 0} />
          {pull?.risk && <Risk level={pull.risk} />}
          {isReview(placed.card) ? <From pull={pull!} repo={placed.card.repo} setting={setting} task={placed.card.task} /> : <Computer machine={machine} />}
          {!!pull?.rounds && <span className={wide}>{tn("board.rounds", pull.rounds)}</span>}
        </>
      );
    }
    case "ended":
      return (
        <>
          <Changed added={placed.card.additions ?? 0} taken={placed.card.deletions ?? 0} />
          <span className={wide}>{workedOf(placed.card).join(" · ")}</span>
        </>
      );
  }
}

// wide is what only a wide list has room for beside the rest.
const wide = "shrink-0 whitespace-nowrap tabular-nums @max-[1010px]:hidden";

// From is whose a pull request to review is: its repository, where its project has several, and who opened it, unless a work
// did.
const From = ({ pull, repo, task, setting }: { pull: BoardPull; repo?: string; task?: string; setting: Setting }) => (
  <span className="max-w-50 truncate empty:hidden @max-[1010px]:hidden" data-repo="" title={repo}>
    {[repoApart(setting.frame.projects, repo), !task && t("board.by", { who: pull.author.split("@")[0] })].filter(Boolean).join(" · ")}
  </span>
);

const Computer = ({ machine }: { machine?: string }) => (
  <span className="flex min-w-0 max-w-40 empty:hidden @max-[1010px]:hidden">
    <MachineOf always machine={machine} />
  </span>
);

// Changed are the lines of a work, one under the other all down the list.
const Changed = ({ added, taken }: { added: number; taken: number }) => (
  <span className="flex min-w-20.5 shrink-0 justify-end">
    <Lines added={added} taken={taken} />
  </span>
);
