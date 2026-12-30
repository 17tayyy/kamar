import { Bot, Brain, ChevronRight, Package, ShieldCheck, type LucideIcon } from "lucide-react";
import { Fragment, type ReactNode } from "react";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import { filterOf, isRow, type HistoryRow, type Kind } from "~/data/history";
import { locale, t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { at as whenIs, shortRepo, titled, took, usd, whyText, whyWords } from "~/work/format";
import { usePhone } from "~/work/phone";
import { Lines, Ref } from "./BoardBits";
import { BoardMenu } from "./BoardMenu";
import {
  actionsOfRow,
  againSays,
  arranged,
  capital,
  dateOf,
  foldOf,
  isNarrowed,
  openAt,
  opensIn,
  standingOfKind,
  sumOf,
  unfold,
  useView,
  type Section,
  type Sum,
} from "./historyView";
import { focus } from "./look";
import { Mark, ProjectMark } from "./ProjectMark";
import { StateIcon } from "./StateIcon";

// The rows of the history: the works by project, each with what it did, and in a quiet line what only happened.

const hour = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });
const dayAndHour = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", hour: "numeric", minute: "2-digit" });
const shortDay = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });

const under = "rounded-app-row text-start transition-colors duration-100 hover:bg-app-hov aria-[current=true]:bg-app-sel";
const line = cn("flex w-full min-w-0 gap-2.5 px-3 phone:items-start phone:py-2.75", under, focus, "focus-visible:-outline-offset-2");

// eventOf is what a row says of what only happened.
export function eventOf(r: HistoryRow): { icon: LucideIcon; color: string; title: string; sub: string } {
  if (r.type === "release")
    return {
      icon: Package,
      color: "text-app-done",
      title: t("history.release", { repo: shortRepo(r.repo || ""), name: r.title }),
      sub: r.changes ? tn("history.release.sub", r.changes) : "",
    };
  if (r.type === "flaky")
    return { icon: ShieldCheck, color: "text-app-amber", title: t("history.flaky"), sub: r.guard ? t("history.flaky.sub", { name: r.guard }) : t("history.flaky.none") };
  return { icon: Brain, color: "text-app-mut", title: t("history.brain"), sub: r.undone ? t("history.brain.undone") : tn("history.brain.sub", r.changes || 0) };
}

// hourOf is the hour of something of today, with its day when it is of another.
export function hourOf(at: string) {
  const d = new Date(at);
  return (d.toDateString() === new Date().toDateString() ? hour : dayAndHour).format(d);
}

const authorOf = (r: HistoryRow) => (r.author || "").replace(/\[bot\]$/, "");
const updates = (r: HistoryRow) => r.pulls!.every((p) => /^(dependabot|renovate)$/.test(authorOf(p)));

export const titleOf = (r: HistoryRow) => (r.type === "bots" ? tn(updates(r) ? "history.updates" : "prs.bots", r.pulls!.length) : titled(unmarked(r.title), r.issue));

// aboutOf is what a work did, and of the robots' pull requests where they are and who made them.
function aboutOf(r: HistoryRow) {
  if (r.type === "bots") {
    const repos = [...new Set(r.pulls!.map((p) => shortRepo(p.repo || "")))].join(", ");
    return authorOf(r) ? t("history.by", { repos, who: authorOf(r) }) : repos;
  }
  const version = r.type === "page" && (r.version || 0) > 1 && t("history.version", { n: r.version! });
  return [r.type === "pull" && !r.bot && !r.mine && r.author, version, r.gist && unmarked(r.gist)].filter(Boolean).join(" · ");
}

// What did not work out says why, in kamar's words when it has some, and whether it was done again.
const failsFor = (r: HistoryRow) => capital((whyWords(r.why) || whyText(r.why) || t("history.kind.failed")).replace(/[.:\s]+$/, ""));

function About({ r, className }: { r: HistoryRow; className?: string }) {
  if (r.kind === "failed")
    return (
      <span className="mt-0.5 flex min-w-0 gap-x-1.5 text-app-md text-app-mut phone:flex-col" data-why="">
        <span className="min-w-0 truncate text-app-red phone:line-clamp-2 phone:whitespace-normal phone:wrap-anywhere">{failsFor(r)}.</span>
        {r.again && <span className="shrink-0">{againSays(r)}.</span>}
      </span>
    );
  const says = aboutOf(r);
  return says ? (
    <span className={className} data-gist="">
      {says}
    </span>
  ) : null;
}

const pullOf = (r: HistoryRow) => (r.pull ? t("history.pull", { n: r.pull.split("#")[1] }) : "");

// When is the hour of a row. Where the rows of several days go together, dated is today and any other day goes with it.
function When({ r, dated }: { r: HistoryRow; dated?: string }) {
  return (
    <time className={cn("shrink-0 text-end", dated ? "not-phone:min-w-22" : "not-phone:min-w-9.5")} dateTime={r.at} title={whenIs(r.at)}>
      {dated && r.day && r.day !== dated && shortDay.format(dateOf(r.day)) + ", "}
      {hour.format(new Date(r.at))}
    </time>
  );
}

// Facts are the columns of a row. The less room the list has, the fewer: what is open beside it takes most of them.
function Facts({ r, dated }: { r: HistoryRow; dated?: string }) {
  const column = "flex shrink-0 justify-end whitespace-nowrap";
  return (
    <span className="ms-auto flex h-5 shrink-0 items-center gap-3.5 ps-2 text-app-mut text-app-sm tabular-nums" data-facts="">
      <span className={cn(column, "w-17 @max-[960px]:hidden")}>
        {!!r.rounds && <span title={t("board.roundsHint")}>{r.rounds === 1 ? t("board.firstTime") : t("board.rounds", { n: r.rounds })}</span>}
      </span>
      <span className={cn(column, "min-w-20 @max-[760px]:hidden")}>
        <Lines added={r.additions || 0} taken={r.deletions || 0} />
      </span>
      <span className={cn(column, "min-w-16.5 @max-[640px]:hidden")}>{!!r.worked && <span title={t("board.took")}>{took(r.worked)}</span>}</span>
      <span className={cn(column, "min-w-13 @max-[760px]:hidden")} data-cost="">
        {r.cost_usd !== undefined && <span title={t("history.cost")}>{usd(r.cost_usd)}</span>}
      </span>
      <span className={cn(column, "min-w-13 @max-[640px]:hidden")}>{r.issue ? <Ref card={r} plain /> : pullOf(r)}</span>
      <When dated={dated} r={r} />
    </span>
  );
}

// Meta says on a phone, under a work, what the columns do.
function Meta({ r, dated }: { r: HistoryRow; dated?: string }) {
  const { filter } = filterOf(useAddress());
  const says = [
    r.kind !== "production" && r.kind !== filter && r.kind !== "failed" && t(`history.kind.${r.kind!}`),
    r.issue ? <Ref card={r} plain /> : pullOf(r),
    !!r.worked && took(r.worked),
    <When dated={dated} r={r} />,
  ].filter(Boolean);
  return (
    <span className="mt-1 block text-app-md text-app-mut tabular-nums" data-meta="">
      {says.map((x, i) => (
        <Fragment key={i}>
          {i > 0 && " · "}
          {x}
        </Fragment>
      ))}
    </span>
  );
}

interface RowProps {
  row: HistoryRow;
  // two gives it a line for what it did, and dated is as in When.
  two?: boolean;
  dated?: string;
  // inside says it is one of the pull requests of a row of robots.
  inside?: boolean;
}

export function Row({ row: r, two, dated, inside }: RowProps) {
  const address = useAddress();
  const work = useQuery("work");
  const phone = usePhone();
  const { unfolded } = useView();
  const robots = r.type === "bots";
  const open = robots && (unfolded.includes(r.key) || opensIn(r.pulls!, work));
  // Why something did not work out always has its line.
  const tall = two || r.kind === "failed";
  const looks = cn(line, tall ? "py-2.5" : "h-10 items-center phone:h-auto", "phone:min-h-app-touch", inside && "ps-9.5 phone:ps-9.5");
  const says = titleOf(r);
  // A word too long for a line breaks before its end.
  const end = Math.max(says.lastIndexOf(" ") + 1, says.length - 12);
  const title = (
    // What is only said aloud stays in it, or the page would go sideways as far as an uncut title goes.
    <span className={cn("relative min-w-0 font-medium", tall || phone ? "line-clamp-2 wrap-anywhere phone:line-clamp-3" : "max-w-full truncate")} data-title="" title={says}>
      {says.slice(0, end)}
      {/* What goes after the last word stays on its line, and never on one of its own. */}
      <span className="whitespace-nowrap">
        {says.slice(end)}
        {robots && <ChevronRight className={cn("ms-1 inline size-3.5 align-[-2px] text-app-mut", open && "rotate-90")} />}
        {r.alone && (
          <span className="text-app-mut" title={t("history.aloneHint")}>
            <Bot aria-hidden="true" className="ms-1 inline size-3.5 align-[-2px]" />
            <span className="sr-only">{t("history.aloneHint")}</span>
          </span>
        )}
      </span>
    </span>
  );
  const shown = (
    <>
      <span className={cn("mx-px flex shrink-0 items-center", tall ? "h-5 phone:h-lh" : "phone:h-lh")} data-kind={r.kind} title={t(`history.kind.${r.kind!}`)}>
        <StateIcon standing={standingOfKind(r.kind!)} />
        {/* On a phone the rest are said under the title. */}
        {(!phone || r.kind === "production") && <span className="sr-only">{t(`history.kind.${r.kind!}`)}</span>}
      </span>
      {tall || phone ? (
        <span className="min-w-0 flex-1">
          {title}
          {tall && <About className="mt-0.5 line-clamp-1 wrap-anywhere text-app-md text-app-mut phone:line-clamp-2" r={r} />}
          {phone && <Meta dated={dated} r={r} />}
        </span>
      ) : (
        // What it did goes after its title where there is room for some words of it.
        <span className="flex h-5 min-w-[40cqw] flex-1 flex-wrap items-center gap-x-2.5 overflow-hidden">
          {title}
          <About className="min-w-0 flex-[1_1_150px] truncate text-app-md text-app-mut leading-5 @max-[640px]:hidden" r={r} />
        </span>
      )}
      {!phone && <Facts dated={dated} r={r} />}
    </>
  );
  if (robots)
    return (
      <>
        <button aria-expanded={open} className={cn(looks, "cursor-pointer")} data-row={r.key} onClick={() => unfold(r.key)} type="button">
          {shown}
        </button>
        {open && r.pulls!.map((p) => <Row dated={dated} inside key={p.key} row={p} />)}
      </>
    );
  const actions = r.type === "page" ? undefined : contextMenu(() => <BoardMenu actions={actionsOfRow(r)} close={closeMenu} />);
  return (
    <a aria-current={isRow(r, work) || undefined} className={looks} data-row={r.key} data-type={r.type} {...link(openAt(address, r))} {...actions}>
      {shown}
    </a>
  );
}

const quiet = cn(
  "flex min-h-app-row w-full min-w-0 items-center gap-2.5 px-3.25 text-app-md text-app-mut phone:min-h-app-touch [&>svg]:size-3.5 [&>svg]:shrink-0",
  under,
  focus,
  "focus-visible:-outline-offset-2",
);

// Event is what only happened, in a line that asks for nothing.
function Event({ row: r, inside, dated }: { row: HistoryRow; inside?: boolean; dated?: string }) {
  const address = useAddress();
  const work = useQuery("work");
  const { icon: Icon, title, sub } = eventOf(r);
  return (
    <a aria-current={isRow(r, work) || undefined} className={cn(quiet, inside && "ps-9.5")} data-row={r.key} data-type={r.type} {...link(openAt(address, r))}>
      <Icon aria-hidden="true" />
      <span className="min-w-0 truncate">
        <span className={r.type === "release" ? "font-medium text-app-fg2" : undefined}>{title}</span>
        {sub && <span className="phone:hidden"> · {sub}</span>}
      </span>
      <span className="ms-auto flex shrink-0 items-center gap-2 ps-2 text-app-sm tabular-nums">
        <Mark name={r.project} />
        <When dated={dated} r={r} />
      </span>
    </a>
  );
}

// Events are the times the brain or a guard did something in a section: from two of them, in a line that unfolds.
function Events({ where, type, rows, dated }: { where: string; type: "brain" | "flaky"; rows: HistoryRow[]; dated?: string }) {
  const work = useQuery("work");
  const { unfolded } = useView();
  if (rows.length < 2) return rows.map((r) => <Event dated={dated} key={r.key} row={r} />);
  const fold = foldOf(where, type);
  const open = unfolded.includes(fold) || opensIn(rows, work);
  const { icon: Icon } = eventOf(rows[0]);
  const changes = rows.reduce((n, r) => n + (r.changes || 0), 0);
  const projects = [...new Set(rows.map((r) => r.project))];
  const says = [t(`history.${type}.times`, { n: rows.length }), type === "brain" && changes > 0 && tn("history.brain.sub", changes)].filter(Boolean).join(" · ");
  return (
    <>
      <button aria-expanded={open} className={cn(quiet, "cursor-pointer phone:py-2")} data-fold={fold} onClick={() => unfold(fold)} type="button">
        <Icon aria-hidden="true" />
        <span className="min-w-0 truncate phone:whitespace-normal">{says}</span>
        {projects.map((name) => (
          <Mark key={name} name={name} />
        ))}
        <ChevronRight className={cn(open && "rotate-90")} />
      </button>
      {open && rows.map((r) => <Event dated={dated} inside key={r.key} row={r} />)}
    </>
  );
}

// Band heads the works of a project, or what waits in a repository, and stays at the top while they go by.
export function Band({ project, name, says, end }: { project?: string; name: string; says?: ReactNode; end?: ReactNode }) {
  return (
    <h3 className="sticky top-0 z-10 bg-app-bg pt-2 font-normal" data-band={name}>
      <span className="flex min-h-9 items-center gap-x-2.5 gap-y-0.5 rounded-app-row bg-app-band px-3 text-app-md phone:min-h-10 phone:flex-wrap phone:py-1.5">
        {project && (
          <span className="-mx-px flex shrink-0">
            <ProjectMark name={project} />
          </span>
        )}
        <span className="font-medium">{name}</span>
        <span className="min-w-0 truncate text-app-mut phone:whitespace-normal">{says}</span>
        {end && <span className="ms-auto shrink-0 text-app-mut text-app-sm phone:w-full phone:ps-6.5">{end}</span>}
      </span>
    </h3>
  );
}

const inKinds: Kind[] = ["to_release", "production", "merged", "done", "report", "cancelled"];
export const kindsOf = ({ kinds }: Sum): [Kind, string][] => inKinds.flatMap((k) => (kinds[k] ? [[k, tn(`history.sum.${k as Exclude<Kind, "failed">}`, kinds[k])]] : []));

export const Failed = ({ n }: { n: number }) => (n ? <span className="font-medium text-app-red">{tn("history.failed", n)}</span> : null);

function More({ n, fold }: { n: number; fold: string }) {
  return (
    <button
      className={cn(
        "flex h-app-row w-full cursor-pointer items-center rounded-app-row ps-9.5 pe-3 text-app-md text-app-mut hover:bg-app-hov hover:text-app-fg phone:h-app-touch",
        focus,
      )}
      data-more={fold}
      onClick={() => unfold(fold)}
      type="button"
    >
      {t("history.more", { n })}
    </button>
  );
}

// Rows are those of a section. first says the page is about it, and gives each work two lines and more of them before the
// rest is folded; with a filter or some words nothing is, as it is what the user looks for.
export function Rows({ section: { where, rows }, first, today }: { section: Section; first?: boolean; today: string }) {
  const work = useQuery("work");
  const address = useAddress();
  const whole = isNarrowed(address);
  // With a filter by how they ended, all of them say the same.
  const counted = !filterOf(address).filter;
  const dated = rows.some((r) => r.day !== rows[0].day) ? today : undefined;
  const { unfolded } = useView();
  const { releases, bands, brain, flaky } = arranged(rows);
  const most = first ? 20 : 8;
  return (
    <>
      {releases.map((r) => (
        <Event dated={dated} key={r.key} row={r} />
      ))}
      {bands.map(({ project, rows: its }) => {
        const sum = sumOf(its);
        const fold = `more:${where}:${project}`;
        const cut = whole || its.length <= most + 2 || unfolded.includes(fold) || opensIn(its.slice(most), work) ? its.length : most;
        return (
          <section key={project}>
            <Band
              name={project}
              project={project}
              says={
                counted && (
                  <>
                    {kindsOf(sum)
                      .map(([, says]) => says)
                      .join(" · ")}
                    {sum.failed > 0 && kindsOf(sum).length > 0 && " · "}
                    <Failed n={sum.failed} />
                  </>
                )
              }
            />
            <div className="pt-1">
              {its.slice(0, cut).map((r) => (
                <Row dated={dated} key={r.key} row={r} two={first} />
              ))}
            </div>
            {cut < its.length && <More fold={fold} n={its.length - cut} />}
          </section>
        );
      })}
      {(brain.length > 0 || flaky.length > 0) && (
        <div className="pt-1.5">
          <Events dated={dated} rows={brain} type="brain" where={where} />
          <Events dated={dated} rows={flaky} type="flaky" where={where} />
        </div>
      )}
    </>
  );
}
