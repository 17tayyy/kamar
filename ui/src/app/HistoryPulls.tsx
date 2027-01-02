import { Bot, ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { repoApart, type FrameData } from "~/data/frame";
import { idOf, isPrsNarrowed, isRow, prsAddress, prStates, type PrFilter, type PrRow } from "~/data/prs";
import { isToday, workdayOf } from "~/data/workday";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { navigate, query, useAddress, useQuery } from "~/router";
import { at as whenIs } from "~/work/format";
import { usePhone } from "~/work/phone";
import { Clock } from "./BoardBits";
import { FilterRow, Pick } from "./Filter";
import { Failed, None, Top } from "./HistoryDay";
import { Nothing, Pills, quietPick, reposOf } from "./HistoryFound";
import { Heading, hour, hourWide, Row, under } from "./HistoryRows";
import { dateOf, dayName, unfold, useView } from "./historyView";
import { rise } from "./look";
import { Older } from "./Older";
import { actionsOfRow, failsOf, historyRowOf, lineOf, openOf, robotsFold, shutOfDay, standingOfRow, stateName, useFiltering, type AllPulls } from "./prsView";
import { goesInOf } from "./workActions";

// All the pull requests kamar keeps, in the history: those open first, and then those that merged or closed, by days.

const date = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });

// goPulls puts a filter in the address, and leaves open what is.
export const goPulls = (filter: PrFilter) => navigate(prsAddress(filter, { work: query("work") || undefined }), true);

// Opened is when one that is open was opened, or how long kamar has been at it.
function Opened({ pull: r }: { pull: PrRow }) {
  const column = cn("shrink-0 text-end tabular-nums", hourWide);
  if (r.task_state === "running")
    return (
      <span className={column}>
        <Clock since={r.at} />
      </span>
    );
  const at = r.at ?? 0;
  return (
    <time className={column} dateTime={r.at} title={whenIs(r.at)}>
      {isToday(at) ? hour.format(new Date(at)) : date.format(dateOf(workdayOf(at)))}
    </time>
  );
}

function Pull({ pull: r, filter, mixed, repo, inside }: { pull: PrRow; filter: PrFilter; mixed: boolean; repo?: string; inside?: boolean }) {
  const over = r.state === "merged" || r.state === "closed";
  return (
    <Row
      as={{
        standing: standingOfRow(r),
        says: stateName(r),
        fails: failsOf(r),
        line: lineOf(r, usePhone()),
        hint: r.waits_turn && goesInOf(r),
        repo,
        when: over ? undefined : <Opened pull={r} />,
        to: prsAddress(filter, { work: idOf(r) }),
        actions: () => actionsOfRow(r),
      }}
      inside={inside}
      mixed={mixed}
      row={historyRowOf(r)}
    />
  );
}

// Group are those of a day, or the open ones, under a heading that folds them.
function Group({ day, name, n, open, children }: { day: string; name: string; n: number; open: boolean; children: ReactNode }) {
  const { unfolded } = useView();
  const shown = open || !unfolded.includes(shutOfDay(day));
  return (
    <section data-pulls={day}>
      <Heading name={name} open={shown} press={() => unfold(shutOfDay(day))} says={n} />
      {shown && children}
    </section>
  );
}

// Picks are the project, or its repository, and whose they are.
function Picks({ pulls, frame, project }: { pulls: AllPulls; frame: FrameData; project: string }) {
  const phone = usePhone();
  const { filter, data } = pulls;
  const className = phone ? undefined : quietPick;
  const projects = frame.projects.map((p) => p.name);
  const of = project || filter.project || "";
  const repos = of ? reposOf(frame, of) : [];
  return (
    <>
      {!project && (projects.length > 1 || filter.project) && (
        <Pick
          all={t("prs.allProjects")}
          className={className}
          go={(to) => goPulls({ ...filter, project: to, repo: "" })}
          label={t("prs.project")}
          of={projects}
          value={filter.project}
        />
      )}
      {(repos.length > 1 || filter.repo) && (
        <Pick all={t("prs.allRepos")} className={className} go={(repo) => goPulls({ ...filter, repo })} label={t("prs.repo")} of={repos} value={filter.repo} />
      )}
      {((data?.authors.length ?? 0) > 1 || filter.author) && (
        <Pick
          all={t("prs.allAuthors")}
          className={className}
          go={(author) => goPulls({ ...filter, author })}
          label={t("prs.author")}
          name={(who) => who.replace(/\[bot\]$/, "")}
          of={data?.authors ?? []}
          value={filter.author}
        />
      )}
    </>
  );
}

export function PullsPage({ pulls, frame, project }: { pulls: AllPulls; frame: FrameData; project: string }) {
  const phone = usePhone();
  const work = useQuery("work");
  const filtering = useFiltering();
  const { unfolded } = useView();
  useAddress();
  const { filter, data, failed, bringing, load } = pulls;
  const narrowed = isPrsNarrowed(filter);
  const mixed = !project && !filter.project && !filter.repo && frame.projects.length > 1;
  const opened = (rows: PrRow[]) => rows.some((r) => isRow(r, work));
  const of = project || filter.project;
  const apart = !filter.repo && (of ? reposOf(frame, of) : (data?.repos ?? [])).some((repo) => repoApart(frame.projects, repo));
  const drawn = (rows: PrRow[], inside?: boolean) =>
    rows.map((r) => <Pull filter={filter} inside={inside} key={r.pull} mixed={mixed} pull={r} repo={apart ? (repoApart(frame.projects, r.repo) ?? "") : undefined} />);
  const { own, robots } = data ? openOf(data) : { own: [], robots: [] };
  const robotsOut = unfolded.includes(robotsFold) || opened(robots);
  const counts = data?.counts;
  return (
    <section className={rise} data-look="pulls">
      {phone && (filtering || narrowed) && (
        <FilterRow go={(q) => goPulls({ ...filter, q })} label={t("prs.words")} on={narrowed} q={filter.q}>
          <Picks frame={frame} project={project} pulls={pulls} />
        </FilterRow>
      )}
      {/* With little room, the picks go beside the title, so that the pills have all of theirs. */}
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center">
        {!phone && (
          <div className="col-span-2 @max-[720px]:col-span-1">
            <Top title={t("prs.all")} />
          </div>
        )}
        <Pills
          className="ms-1 min-w-0 pt-3 @max-[720px]:order-last @max-[720px]:col-span-2 phone:pt-1.5"
          go={(is) => goPulls({ ...filter, state: is === "all" ? undefined : is })}
          label={t("prs.states")}
          of={[
            { is: "all" as const, name: t("prs.state.all"), n: counts && counts.open + counts.merged + counts.closed },
            ...prStates.map((is) => ({ is, name: t(`prs.state.${is}`), n: counts?.[is] })),
          ]}
          on={filter.state ?? "all"}
        />
        {!phone && (
          <div className="flex gap-1 pe-1 pt-3 @max-[720px]:pt-6">
            <Picks frame={frame} project={project} pulls={pulls} />
          </div>
        )}
      </div>
      {!data && (failed ? <Failed {...failed} /> : <None says={t("frame.loading")} />)}
      {data && (
        <>
          {data.open.length > 0 && (
            <Group day="open" n={data.open.length} name={t("prs.state.open")} open={opened(data.open)}>
              {drawn(own)}
              {robots.length > 0 && (
                <button
                  aria-expanded={robotsOut}
                  className={cn("flex h-10 w-full cursor-pointer items-center gap-2.5 px-3 phone:h-app-touch phone:px-2", under)}
                  data-fold={robotsFold}
                  onClick={() => unfold(robotsFold)}
                  type="button"
                >
                  <Bot aria-hidden="true" className="mx-px size-3.5 shrink-0 text-app-mut" />
                  <span className="font-medium">{tn("prs.bots", robots.length)}</span>
                  <ChevronRight aria-hidden="true" className={cn("-ms-1 size-3.5 text-app-mut", robotsOut && "rotate-90")} />
                </button>
              )}
              {robotsOut && drawn(robots, true)}
            </Group>
          )}
          {data.days.map((d) => (
            <Group day={d.day} key={d.day} n={d.rows.length} name={dayName(d.day, data.today)} open={opened(d.rows)}>
              {drawn(d.rows)}
            </Group>
          ))}
          {!data.open.length && !data.days.length && <Nothing>{t(narrowed || filter.state ? "prs.noneFound" : "prs.noneAtAll")}</Nothing>}
          {data.more && <Older bringing={bringing} load={load} n={data.days.length} />}
        </>
      )}
    </section>
  );
}
