import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import type { Placed } from "~/data/board";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import {
  Alone,
  Clock,
  Doing,
  EndedAs,
  EndedAt,
  Files,
  From,
  hintOf,
  Label,
  Lines,
  MachineOf,
  NotedAt,
  Priority,
  noneTakes,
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
import { actionsOf } from "./boardActions";
import { CardLink, cover, nameOf, type Setting, useIsOpen } from "./BoardCard";
import { BoardMenu } from "./BoardMenu";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";

// BoardRow is a card of the board in a line, with the same things to say and to do.
export function BoardRow({ placed, setting }: { placed: Placed; setting: Setting }) {
  const { card } = placed;
  const actions = actionsOf(placed, setting);
  const isOpen = useIsOpen(placed);
  const running = placed.column === "working" && placed.card.state !== "queued" ? placed.card : undefined;
  return (
    <article
      aria-current={isOpen || undefined}
      className={cn(
        "relative isolate flex min-h-10 items-center gap-2.5 border-app-line border-b px-4.5 py-1.25 hover:bg-app-hov has-[[data-title]:focus-visible]:outline-2 has-[[data-title]:focus-visible]:outline-app-on",
        isOpen && "bg-app-hov",
      )}
      data-card={nameOf(placed)}
      data-column={placed.column}
      title={hintOf(placed)}
      {...contextMenu(actions.length ? () => <BoardMenu actions={actions} close={closeMenu} /> : null)}
    >
      <StateIcon standing={standingOf(placed)} />
      <h3 className="min-w-0 shrink truncate font-medium">
        <CardLink className={cover} placed={placed}>
          <span data-title="">{titleOf(placed)}</span>
        </CardLink>
      </h3>
      {running && <Doing className="min-w-0 flex-1 text-app-mut text-app-sm @max-[760px]:hidden" work={running} />}
      <span className="flex-1" />
      <span className="flex shrink-0 items-center gap-3.5 text-app-mut text-app-sm">
        {placed.column === "ideas" && <Files n={placed.card.files} />}
        {placed.column === "issues" && (
          <>
            <Undefined issue={placed.card} />
            <StartsWhen issue={placed.card} />
            <Files n={placed.card.files} />
            {placed.card.labels?.[0] && (
              <span className="flex max-w-30 @max-[760px]:hidden">
                <Label name={placed.card.labels[0]} />
              </span>
            )}
            <Alone issue={placed.card} />
            <Priority issue={placed.card} />
          </>
        )}
        {placed.column === "working" && !running && <QueuedFor className="truncate" work={placed.card} />}
        {running && (
          <>
            {(running.round || 0) > 1 && <span>{t("board.round", { n: running.round! })}</span>}
            <span className="font-medium text-app-amber">{t(`frame.phase.${running.phase || "setup"}`)}</span>
            <span className="w-16 @max-[760px]:hidden">
              <Steps phase={running.phase} />
            </span>
            <Lines added={running.additions} taken={running.deletions} />
          </>
        )}
        {placed.column === "waiting" && placed.card.pull && (
          <>
            {placed.card.pull.auto && <span>{t("prs.waits")}</span>}
            {placed.card.task && <Rounds n={placed.card.pull.rounds} />}
            <Lines added={placed.card.pull.additions} taken={placed.card.pull.deletions} />
            {placed.card.pull.risk && <Risk level={placed.card.pull.risk} />}
          </>
        )}
        {placed.column === "ended" && (
          <>
            <EndedAs kind={placed.card.kind} />
            <Took seconds={placed.card.worked} />
          </>
        )}
        <span className="@max-[760px]:hidden">{placed.column === "ideas" ? <From idea={placed.card} /> : <Ref card={placed.card} />}</span>
        {placed.column !== "ideas" && <MachineOf always bare={placed.column === "working" && !!noneTakes(placed.card)} machine={placed.card.machine} />}
        {card.project && (
          <span className="shrink-0" title={card.project}>
            <ProjectMark at={Math.max(0, setting.places.indexOf(card.project))} name={card.project} />
            <span className="sr-only">{card.project}</span>
          </span>
        )}
        <span className="flex min-w-11.5 justify-end">
          {placed.column === "ideas" && <NotedAt idea={placed.card} />}
          {running && <Clock since={running.since} />}
          {placed.column === "waiting" && <WaitsSince wait={placed.card} />}
          {placed.column === "ended" && <EndedAt when={placed.card.ended} />}
        </span>
      </span>
    </article>
  );
}
