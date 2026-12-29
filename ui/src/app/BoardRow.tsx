import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import type { Placed } from "~/data/board";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import {
  Ago,
  Alone,
  Asks,
  Doing,
  EndedAs,
  EndedAt,
  Files,
  hintOf,
  Label,
  Lasts,
  Lines,
  Priority,
  QueuedFor,
  Ref,
  Risk,
  StartsWhen,
  standingOf,
  Steps,
  Undefined,
} from "./BoardBits";
import { actionsOf, publishes } from "./boardActions";
import { CardLink, cover, nameOf, type Setting, useIsOpen, workTitle } from "./BoardCard";
import { BoardMenu } from "./BoardMenu";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";
import { goesInOf } from "./workActions";

// facts are what a row says beside its title, whose room they never take: they leave a list made narrow by what is open beside it.
const facts = "contents @max-[600px]:hidden";

// hasRef says whether a card has a reference to show, and with none in the whole list no row leaves room for it.
export const hasRef = ({ card }: Placed) => !!card.issue || ("pull" in card && !!card.pull);

// BoardRow is a card of the board in a line. The states and the titles go one under the other all down the list, whatever
// the group.
export function BoardRow({ placed, setting, refs }: { placed: Placed; setting: Setting; refs: boolean }) {
  const { card } = placed;
  const actions = actionsOf(placed, setting);
  const isOpen = useIsOpen(placed);
  const running = placed.column === "working" && placed.card.state !== "queued" ? placed.card : undefined;
  const turn = placed.column === "waiting" && placed.card.pull?.waits_turn && goesInOf(placed.card.pull);
  return (
    <article
      aria-current={isOpen || undefined}
      className="relative isolate grid h-8.5 grid-cols-[auto_minmax(40%,1fr)_auto] items-center gap-2.5 border-app-line/60 border-b px-4.5 transition-colors duration-100 hover:bg-app-hov has-[[data-title]:focus-visible]:outline-2 has-[[data-title]:focus-visible]:outline-app-on has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-app-on has-[a:focus-visible]:-outline-offset-2 aria-[current=true]:bg-app-sel aria-[current=true]:[--app-track:var(--app-line2)] phone:h-11.5 phone:px-4"
      data-card={nameOf(placed)}
      data-column={placed.column}
      title={hintOf(placed)}
      {...contextMenu(actions.length ? () => <BoardMenu actions={actions} close={closeMenu} /> : null)}
    >
      <span className="flex items-center gap-2.5">
        {refs && (
          <span className="contents @max-[600px]:hidden">
            <span className="flex w-3.25 shrink-0">{placed.column === "issues" && <Priority issue={placed.card} />}</span>
            <span className="flex w-16 shrink-0 overflow-hidden text-app-mut text-app-sm">{placed.column !== "ideas" && <Ref card={placed.card} />}</span>
          </span>
        )}
        <StateIcon standing={standingOf(placed)} />
      </span>
      <span className="flex min-w-0 items-center gap-2.5">
        <h3 className="min-w-0 truncate font-medium">
          <CardLink className={cover} placed={placed}>
            <span data-title="">{workTitle(placed)}</span>
          </CardLink>
        </h3>
        {placed.column === "waiting" && <Asks wait={placed.card} />}
        {running && <Doing className="min-w-0 flex-1 text-app-mut text-app-sm @max-[760px]:hidden" work={running} />}
        {placed.column === "working" && !running && <QueuedFor className="min-w-0 flex-1 truncate text-app-mut text-app-sm @max-[600px]:hidden" work={placed.card} />}
        {placed.column === "issues" && (
          <span className="flex min-w-0 shrink items-center gap-2.5 text-app-mut text-app-sm @max-[600px]:hidden">
            <StartsWhen issue={placed.card} />
            <Undefined issue={placed.card} />
            <Alone issue={placed.card} />
          </span>
        )}
        {placed.column === "waiting" && placed.card.pull?.auto && !turn && (
          <span className="min-w-20 flex-1 truncate text-app-mut text-app-sm @max-[600px]:hidden" title={t("prs.waits")}>
            {t("prs.waits")}
          </span>
        )}
        {turn && (
          <span className="min-w-20 flex-1 truncate text-app-mut text-app-sm @max-[600px]:hidden" title={turn}>
            {turn}
          </span>
        )}
      </span>
      <span className="flex min-w-0 items-center justify-end gap-2.5 overflow-hidden text-app-mut text-app-sm">
        <span className={facts} data-facts="">
          {(placed.column === "ideas" || placed.column === "issues") && <Files n={placed.card.files} />}
          {placed.column === "issues" &&
            placed.card.labels?.slice(0, 2).map((name, i) => (
              <span className={cn("flex max-w-30", i ? "@max-[900px]:hidden" : "@max-[760px]:hidden")} key={name}>
                <Label name={name} />
              </span>
            ))}
          {running && (
            <>
              <span className="w-22 shrink-0 @max-[760px]:hidden">
                <Steps phase={running.phase} />
              </span>
              <Changed added={running.additions} taken={running.deletions} />
            </>
          )}
          {placed.column === "waiting" && placed.card.pull && (
            <>
              <span className="flex min-w-3.25 shrink-0">{placed.card.pull.risk && <Risk level={placed.card.pull.risk} />}</span>
              <Changed added={placed.card.pull.additions} taken={placed.card.pull.deletions} />
            </>
          )}
          {placed.column === "ended" && <EndedAs doing={publishes(placed.card, setting.frame)} kind={placed.card.kind} />}
        </span>
        {placed.column === "issues" && (
          <span className={cn("flex shrink-0", refs && "hidden @max-[600px]:flex")}>
            <Priority issue={placed.card} />
          </span>
        )}
        <span className="flex w-4 shrink-0" title={card.project}>
          {card.project && (
            <>
              <ProjectMark at={Math.max(0, setting.places.indexOf(card.project))} name={card.project} />
              <span className="sr-only">{card.project}</span>
            </>
          )}
        </span>
        <span className="flex w-13 shrink-0 justify-end">
          {placed.column === "ideas" && <Ago when={placed.card.at} />}
          {placed.column === "issues" && <Ago when={placed.card.at} />}
          {running && <Lasts since={running.since} />}
          {placed.column === "waiting" && <Ago when={placed.card.since} />}
          {placed.column === "ended" && <EndedAt when={placed.card.ended} />}
        </span>
      </span>
    </article>
  );
}

// Changed are the lines of a work, one under the other all down the list.
const Changed = ({ added, taken }: { added: number; taken: number }) => (
  <span className="flex min-w-22 shrink-0 justify-end">
    <Lines added={added} taken={taken} />
  </span>
);
