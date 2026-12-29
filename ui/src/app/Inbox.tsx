import { CheckCheck } from "lucide-react";
import { useMemo } from "react";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import { ofProject, type Board, type BoardResolved, type Placed } from "~/data/board";
import { repoApart, type FrameData } from "~/data/frame";
import { workAddress, workOf } from "~/data/whole";
import { t, tn } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { usePhone } from "~/work/phone";
import { Ago, EndedAt, standingOf, titleOf } from "./BoardBits";
import { actionsOf } from "./boardActions";
import { cover, keyOf, nameOf } from "./BoardCard";
import { BoardMenu } from "./BoardMenu";
import { moreOf, resolvedAt, useInbox, whereOf } from "./inboxView";
import { enters, focus, leaves, rise } from "./look";
import { ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";
import { useLeaving } from "./useLeaving";
import { WithRepo } from "./WithRepo";

const useShown = (data: Board) => {
  const project = useStored(projectKey);
  const board = useMemo(() => ofProject(data, project), [data, project]);
  return { project, board, items: useInbox(board) };
};

// InboxTop is what the header says of the inbox.
export function InboxTop({ data }: { data: Board }) {
  const n = useShown(data).items.length;
  return n ? (
    <span className="min-w-0 truncate text-app-mut text-app-sm" data-slot="inbox-summary">
      {tn("frame.waiting", n)}
    </span>
  ) : null;
}

// InboxPage is what waits for the user, the latest first, over what they settled today. What is open of it is at its side,
// and on a phone over it.
export function InboxPage({ data, frame }: { data: Board; frame: FrameData }) {
  const phone = usePhone();
  const { project, board, items } = useShown(data);
  const rows = useLeaving(items, keyOf, project);
  const asked = useQuery("work");
  // Where there is room the first of them is open with no address of its own.
  const open = asked || (phone ? "" : items.map(workOf).find(Boolean));
  const resolved = board.resolved ?? [];
  const places = frame.projects.map((p) => p.name);
  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto overflow-x-hidden p-1.5 text-app phone:pb-8 phone:text-[15px]" data-inbox="">
      {rows.length > 0 ? (
        <ul>
          {rows.map(({ key, item, out, fresh }) => (
            <li className={cn("grid grid-rows-[1fr]", out ? leaves : fresh && enters)} data-out={out || undefined} inert={out} key={key}>
              <div className="min-h-0 overflow-hidden">
                <Row frame={frame} isOpen={!out && !!open && workOf(item) === open} placed={item} places={places} />
              </div>
            </li>
          ))}
        </ul>
      ) : (
        <div className={cn("flex flex-col items-center justify-center gap-1 px-6 py-14 text-balance text-center", !resolved.length && "flex-1", rise)} data-slot="inbox-empty">
          <CheckCheck aria-hidden="true" className="mb-2 size-6 text-app-green" />
          <p className="font-semibold text-sm">{t("inbox.empty")}</p>
          <p className="max-w-70 text-app-mut">{t("inbox.emptyText")}</p>
        </div>
      )}
      {resolved.length > 0 && (
        <section aria-label={t("inbox.resolved")} className={cn(!rows.length && "mx-auto w-full max-w-93")} data-resolved="">
          <h2 className="px-2.5 pt-3.5 pb-1 font-medium text-app-mut text-app-xs">{t("inbox.resolved")}</h2>
          {resolved.map((r) => (
            <Resolved at={places.indexOf(r.project ?? "")} isOpen={!!asked && resolvedAt(r) === workAddress(asked, "waiting")} key={r.at + r.title} of={r} />
          ))}
        </section>
      )}
    </div>
  );
}

interface RowProps {
  placed: Placed;
  isOpen: boolean;
  places: string[];
  frame: FrameData;
}

function Row({ placed, isOpen, places, frame }: RowProps) {
  const { card } = placed;
  const work = workOf(placed);
  const title = titleOf(placed);
  const more = moreOf(placed);
  // The link covers what is in the row, so the whole name of the repository goes on all of it.
  const repo = placed.column === "waiting" && (placed.card.pull || placed.card.decisions) && repoApart(frame.projects, card.repo) ? card.repo : undefined;
  // It is opened by pressing it.
  const actions = actionsOf(placed, { frame, first: false }).filter((a) => a.does !== "open");
  const at = Math.max(0, places.indexOf(card.project ?? ""));
  return (
    <article
      aria-current={isOpen || undefined}
      className="relative isolate grid grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-x-2.5 rounded-app-row bg-(--app-over) px-2.5 py-2 transition-colors duration-150 [--app-over:transparent] hover:[--app-over:var(--app-hov)] has-[[data-title]:focus-visible]:outline-2 has-[[data-title]:focus-visible]:outline-app-on has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-app-on aria-[current=true]:[--app-over:var(--app-sel)] phone:py-3"
      data-card={nameOf(placed)}
      data-kind={placed.column === "waiting" ? placed.card.kind : "failed"}
      title={placed.column === "ended" ? more : repo}
      {...contextMenu(actions.length ? () => <BoardMenu actions={actions} close={closeMenu} /> : null)}
    >
      <span className="relative mt-0.5" title={card.project}>
        <ProjectMark at={at} large name={card.project ?? ""} />
        {card.project && <span className="sr-only">{card.project}</span>}
        <span className="absolute -end-1.5 -bottom-1.5 rounded-full bg-[linear-gradient(var(--app-over),var(--app-over))] bg-app-bg p-0.5">
          <StateIcon standing={standingOf(placed)} />
        </span>
      </span>
      <span className="min-w-0">
        <h3 className="truncate font-medium">
          <a className={cover} draggable={false} {...link(workAddress(work!, "waiting"))}>
            <span data-title="">{title}</span>
          </a>
        </h3>
        <p className="text-app-mut text-app-sm phone:text-app">
          <WithRepo projects={frame.projects} repo={repo}>
            <span className="truncate">{more === title ? whereOf(placed) : more}</span>
          </WithRepo>
        </p>
      </span>
      <span className="pt-px text-app-mut text-app-xs phone:text-app-sm">
        <Ago when={placed.column === "waiting" ? placed.card.since : placed.column === "ended" ? placed.card.ended : undefined} />
      </span>
    </article>
  );
}

function Resolved({ of, at, isOpen }: { of: BoardResolved; at: number; isOpen: boolean }) {
  const to = resolvedAt(of);
  const what = (
    <>
      <ProjectMark at={Math.max(0, at)} name={of.project ?? ""} />
      <span className="min-w-0 flex-1 truncate">{unmarked(of.title)}</span>
      <span className="shrink-0 text-app-xs phone:text-app-sm">{t(`inbox.how.${of.how}`)}</span>
      <span className="flex min-w-9 shrink-0 justify-end text-app-xs phone:text-app-sm">
        <EndedAt when={of.at} />
      </span>
    </>
  );
  const look = cn("flex h-8 min-w-0 items-center gap-2.5 rounded-app-row px-2.5 text-app-mut phone:h-app-touch", rise);
  return to ? (
    <a aria-current={isOpen || undefined} className={cn(look, "hover:bg-app-hov hover:text-app-fg2 aria-[current=true]:bg-app-sel", focus)} data-how={of.how} {...link(to)}>
      {what}
    </a>
  ) : (
    <p className={look} data-how={of.how}>
      {what}
    </p>
  );
}
