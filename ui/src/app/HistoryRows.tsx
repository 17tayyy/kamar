import { Bot, Brain, ChevronDown, ChevronRight, FileText, Repeat, ShieldCheck, Tag, TriangleAlert, UserRound, type LucideIcon } from "lucide-react";
import { Fragment, useContext, type ReactNode } from "react";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import { filterOf, idOf, nameOf, type HistoryRow } from "~/data/history";
import { locale, t, tn, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, useAddress, useQuery } from "~/router";
import { plain as unmarked } from "~/work/fold";
import { at as whenIs, shortRepo, titled, took, usd, whyText, whyWords } from "~/work/format";
import { usePhone } from "~/work/phone";
import { Lines, Ref } from "./BoardBits";
import type { Action } from "./boardActions";
import { cover } from "./BoardCard";
import { BoardMenu } from "./BoardMenu";
import { clockOf } from "./historyAway";
import { foldOf, isShut, kindsOf, opensIn, projectOf, quietOf, shutOf, sumOf, type Band, type Quiet } from "./historyBands";
import { actionsOfRow, againSays, capital, dateOf, Marked, openAt, pageOf, unfold, useView } from "./historyView";
import { focus, plainButton } from "./look";
import { Mark, ProjectMark } from "./ProjectMark";
import { StateIcon, standingOfKind, type Standing } from "./StateIcon";

// The rows of the history: the works by what they were about, each with what it did, and what else happened.

export const hour = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });
// hourWide has the hours of all the rows in one column, with the "PM" of a clock of twelve.
export const hourWide = hour.resolvedOptions().hour12 ? "not-phone:min-w-14" : "not-phone:min-w-10";
const dayAndHour = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", hour: "numeric", minute: "2-digit" });
const shortDay = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: "UTC" });
const list = new Intl.ListFormat(locale, { type: "conjunction" });

export const under = cn("rounded-app-row text-start transition-colors duration-100 hover:bg-app-hov aria-[current=true]:bg-app-sel", focus, "focus-visible:-outline-offset-2");
const line = cn("flex w-full min-w-0 gap-2.5 px-3 phone:min-h-app-touch phone:items-start phone:px-2 phone:py-2.25", under);

const did: Record<string, Key> = { task: "history.guard.task", billing: "history.guard.billing", capped: "history.guard.capped" };

// eventOf is what a row says of what only happened.
export function eventOf(r: HistoryRow): { icon: LucideIcon; color: string; title: string; sub: string } {
  const repo = shortRepo(r.repo || "");
  if (r.type === "release")
    return { icon: Tag, color: "text-app-done", title: t("history.release", { repo, name: r.title }), sub: r.changes ? tn("history.release.sub", r.changes) : "" };
  if (r.type === "flaky")
    return { icon: ShieldCheck, color: "text-app-amber", title: t("history.flaky"), sub: r.guard ? t("history.flaky.sub", { name: r.guard }) : t("history.flaky.none") };
  if (r.type === "guard")
    return {
      icon: TriangleAlert,
      color: "text-app-amber",
      title: t("history.guard", { name: r.guard || t("history.guard.none"), repo }),
      sub: t(did[r.outcome || ""] ?? "history.guard.told"),
    };
  return { icon: Brain, color: "text-app-mut", title: t("history.brain"), sub: r.undone ? t("history.brain.undone") : tn("history.brain.sub", r.changes || 0) };
}

// hourOf is the hour of something of today, with its day when it is of another.
export function hourOf(at: string) {
  const d = new Date(at);
  return (d.toDateString() === new Date().toDateString() ? hour : dayAndHour).format(d);
}

const authorOf = (r: HistoryRow) => (r.author || "").replace(/\[bot\]$/, "");
const updates = (r: HistoryRow) => r.pulls!.every((p) => /^(dependabot|renovate)$/.test(authorOf(p)));

export const titleOf = (r: HistoryRow) => (r.type === "bots" ? tn(updates(r) ? "history.updates" : "prs.bots", r.pulls!.length) : titled(unmarked(nameOf(r)), r.issue));

// fullTitle is the title a work has where the one a row shows was given to it as its day was written.
const fullTitle = (r: HistoryRow) => (r.type === "bots" ? titleOf(r) : titled(unmarked(r.title), r.issue));

// aboutOf is what a work did, and of the robots' pull requests where they are and who made them.
function aboutOf(r: HistoryRow) {
  if (r.type === "bots") {
    const repos = [...new Set(r.pulls!.map((p) => shortRepo(p.repo || "")))].join(", ");
    return authorOf(r) ? t("history.by", { repos, who: authorOf(r) }) : repos;
  }
  const version = r.type === "page" && (r.version || 0) > 1 && t("history.version", { n: r.version! });
  return [version, r.gist && unmarked(r.gist)].filter(Boolean).join(" · ");
}

// What did not work out says why, in kamar's words when it has some, and whether it was done again.
const failsFor = (r: HistoryRow) => capital((whyWords(r.why) || whyText(r.why) || t("history.kind.failed")).replace(/[.:\s]+$/, ""));

// Under is the line under a title: what went wrong, and what is said after it.
const Under = ({ fails, children }: { fails?: string; children?: ReactNode }) => (
  <span className="mt-0.5 flex min-w-0 gap-x-1.5 text-app-md text-app-mut phone:flex-col" data-why="">
    {fails && <span className={cn("min-w-0 truncate text-app-red", twoLines)}>{fails}</span>}
    {children}
  </span>
);
const twoLines = "phone:line-clamp-2 phone:whitespace-normal phone:wrap-anywhere";

const Why = ({ r }: { r: HistoryRow }) => <Under fails={failsFor(r) + "."}>{r.again && <span className="shrink-0">{againSays(r, clockOf(new Date(r.again)))}.</span>}</Under>;

// refOf is what a work is known by: its issue, or its pull request.
const hasRef = (r: HistoryRow) => !!(r.issue || r.pull);
const refOf = (r: HistoryRow) => (r.issue && r.type !== "review" ? <Ref card={r} plain /> : r.pull ? t("history.pull", { n: r.pull.split("#")[1] }) : null);

const roundsOf = (r: HistoryRow) => !!r.rounds && tn("board.rounds", r.rounds);
// verdictOf is what the review of a pull request said of it.
const verdictOf = (r: HistoryRow) =>
  r.verdict === "merge"
    ? t("history.review.merge")
    : r.verdict === "close"
      ? t("history.review.close")
      : r.findings
        ? tn("history.review.changes", r.findings)
        : t("history.review.change");

// When is the hour of a row. Where the rows of several days go together, dated is today and any other day goes with it.
function When({ r, dated }: { r: HistoryRow; dated?: string }) {
  return (
    <time className={cn("shrink-0 text-end tabular-nums", dated ? "not-phone:min-w-22" : hourWide)} dateTime={r.at} title={whenIs(r.at)}>
      {dated && r.day && r.day !== dated && shortDay.format(dateOf(r.day)) + ", "}
      {hour.format(new Date(r.at))}
    </time>
  );
}

const By = ({ r }: { r: HistoryRow }) => {
  const Icon = r.bot ? Bot : UserRound;
  return (
    <span className="inline-flex min-w-0 items-center gap-1" data-by="">
      <Icon aria-hidden="true" className="size-3.25 shrink-0" />
      <span className="truncate">{authorOf(r)}</span>
    </span>
  );
};
const isOthers = (r: HistoryRow) => !!r.author && !r.bot && !r.mine && r.type !== "bots";

// Facts are the columns of a row. The less room the list has, the fewer: what is open beside it takes most of them. mixed
// says that rows of several projects go together, and each says its own.
function Facts({ r, dated, mixed, as, who }: { r: HistoryRow; dated?: string; mixed?: boolean; as?: As; who: boolean }) {
  const column = "flex shrink-0 justify-end whitespace-nowrap";
  const works = [roundsOf(r), !!r.worked && took(r.worked)].filter(Boolean).join(" · ");
  const cost = r.cost_usd !== undefined ? `${usd(r.cost_usd)}. ${t("history.cost")}` : undefined;
  return (
    <span className="ms-auto flex h-5 min-w-0 items-center gap-3.5 ps-2 text-app-mut text-app-sm tabular-nums" data-facts="">
      <span className={cn(column, "min-w-34 max-w-48 @max-[860px]:hidden")} data-cost={r.cost_usd} title={cost}>
        {who ? <By r={r} /> : works}
      </span>
      <span className={cn(column, "min-w-25 @max-[640px]:hidden")}>
        {r.type === "review" ? <span data-verdict="">{verdictOf(r)}</span> : <Lines added={r.additions || 0} taken={r.deletions || 0} />}
      </span>
      {as?.repo !== undefined && (
        <span className="min-w-12 max-w-28 shrink truncate text-end @max-[760px]:hidden" data-repo="" title={r.repo}>
          {as.repo}
        </span>
      )}
      {mixed && <Mark name={projectOf(r)} />}
      {as?.when ?? <When dated={dated} r={r} />}
    </span>
  );
}

// useSaysKind says whether a row has how it ended in words, on a phone: not what is as it should, nor what all of a filter are.
function useSaysKind(r: HistoryRow) {
  const { filter } = filterOf(useAddress());
  return usePhone() && !!r.kind && r.type !== "review" && r.type !== "bots" && r.kind !== "production" && r.kind !== "failed" && r.kind !== filter;
}

// Meta says on a phone, under a work, what the columns do.
function Meta({ r, who, repo, says: state }: { r: HistoryRow; who: boolean; repo?: string; says?: string }) {
  const lines = !!(r.additions || r.deletions);
  const says = [
    state,
    repo,
    refOf(r),
    r.type === "review" ? verdictOf(r) : roundsOf(r),
    !!r.worked && took(r.worked),
    who && authorOf(r),
    lines && <Lines added={r.additions || 0} taken={r.deletions || 0} />,
  ].filter(Boolean);
  return says.length ? (
    <span className="mt-0.5 block text-app-md text-app-mut tabular-nums [&>span]:inline-flex" data-meta="">
      {says.map((x, i) => (
        <Fragment key={i}>
          {i > 0 && " · "}
          {x}
        </Fragment>
      ))}
    </span>
  ) : null;
}

interface RowProps {
  row: HistoryRow;
  // dated is as in When, and mixed as in Facts.
  dated?: string;
  mixed?: boolean;
  // bare says that none of those it goes with has a reference, and leaves no room for it.
  bare?: boolean;
  // inside says it is one of the pull requests of a row of robots.
  inside?: boolean;
  as?: As;
}

// As is what a row says in the list of all the pull requests, where one may be open yet: how it stands, what went wrong
// with it, what is always said under its title, whole in hint, when it opened, and where it opens.
export interface As {
  standing: Standing;
  says: string;
  fails?: string;
  line?: string;
  hint?: string;
  // repo is its repository, where the project has several. It is empty for those that need none, which keep the place.
  repo?: string;
  when?: ReactNode;
  to: string;
  actions: () => Action[];
}

export function Row({ row: r, dated, mixed, bare, inside, as }: RowProps) {
  const address = useAddress();
  const work = useQuery("work");
  const phone = usePhone();
  const { unfolded } = useView();
  const [marked, saysKind] = [useContext(Marked), useSaysKind(r)];
  const robots = r.type === "bots";
  const open = robots && (unfolded.includes(r.key) || opensIn(r.pulls!, work));
  // Why something did not work out always has its line, as what is to come of one that is open.
  const tall = as ? !!(as.fails || as.line) : r.kind === "failed";
  const looks = cn(line, tall ? "py-2" : "h-10 items-center phone:h-auto", inside && "ps-9.5 phone:ps-9.5");
  const says = titleOf(r);
  // A word too long for a line breaks before its end.
  const end = Math.max(says.lastIndexOf(" ") + 1, says.length - 12);
  const title = (
    // What is only said aloud stays in it, or the page would go sideways as far as an uncut title goes.
    <span
      className={cn("relative min-w-0 font-medium", phone ? "line-clamp-3 wrap-anywhere" : tall ? "block truncate" : "max-w-full truncate @max-[640px]:flex-1")}
      data-title=""
      title={fullTitle(r)}
    >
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
  const about = !tall && aboutOf(r);
  const who = isOthers(r) || (!!as && !!r.bot);
  const icon = "mx-px flex shrink-0 items-center";
  const state = as?.says ?? (r.kind && t(`history.kind.${r.kind}`));
  // What is always said of an open one has how it stands.
  const said = saysKind && !as?.line ? state : undefined;
  const shown = (
    <>
      {r.type === "review" || robots ? (
        <span className={cn(icon, "text-app-mut phone:h-lh [&>svg]:size-3.5")}>{robots ? <Bot aria-hidden="true" /> : <ShieldCheck aria-hidden="true" />}</span>
      ) : (
        <span className={cn(icon, tall ? "h-5 phone:h-lh" : "phone:h-lh")} data-kind={r.kind} title={state}>
          <StateIcon standing={as?.standing ?? standingOfKind(r.kind!)} />
          {!said && <span className="sr-only">{state}</span>}
        </span>
      )}
      {!phone && !robots && !bare && <span className={cn("w-15 shrink-0 text-app-md text-app-mut tabular-nums", tall && "h-5 leading-5")}>{refOf(r)}</span>}
      {tall || phone ? (
        <span className="min-w-0 flex-1">
          {title}
          {tall && !as && <Why r={r} />}
          {tall && as && (
            <Under fails={as.fails && as.line ? as.fails + "." : as.fails}>
              {as.line && (
                <span className={cn("min-w-0 truncate", twoLines)} data-line="" title={as.hint}>
                  {as.line}
                </span>
              )}
            </Under>
          )}
          {phone && <Meta r={r} repo={as?.repo} says={said} who={who} />}
        </span>
      ) : (
        // What it did goes after its title where there is room for some words of it.
        <span className="flex h-5 min-w-[28cqw] flex-1 flex-wrap items-center gap-x-2.5 overflow-hidden">
          {title}
          {about && (
            <span className="min-w-0 flex-[1_1_150px] truncate text-app-md text-app-mut leading-5 @max-[640px]:hidden" data-gist="">
              {about}
            </span>
          )}
        </span>
      )}
      {phone ? (
        <span className="h-lh shrink-0 text-app-mut text-app-sm">{as?.when ?? <When dated={dated} r={r} />}</span>
      ) : (
        <Facts as={as} dated={dated} mixed={mixed} r={r} who={who} />
      )}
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
  const actions = r.type === "page" || r.type === "review" ? undefined : contextMenu(() => <BoardMenu actions={as ? as.actions() : actionsOfRow(r)} close={closeMenu} />);
  return (
    <a aria-current={marked === r.key || undefined} className={looks} data-row={r.key} data-type={r.type} {...link(as?.to ?? openAt(address, r))} {...actions}>
      {shown}
    </a>
  );
}

const quiet = cn(
  "flex min-h-10 w-full min-w-0 items-center gap-2.5 px-3 phone:min-h-app-touch phone:px-2 [&>svg]:mx-px [&>svg]:size-3.5 [&>svg]:shrink-0 [&>svg]:text-app-mut",
  under,
);
const words = "min-w-0 truncate phone:whitespace-normal phone:py-2.25";
const Says = ({ title, sub }: { title: string; sub?: string }) => (
  <span className={words}>
    <span className="font-medium">{title}</span>
    {sub && (
      <span className="ms-2.5 text-app-md text-app-mut phone:ms-0 phone:block" data-gist="">
        {sub}
      </span>
    )}
  </span>
);

// Event is what only happened, in a line that asks for nothing.
function Event({ row: r, inside, dated }: { row: HistoryRow; inside?: boolean; dated?: string }) {
  const address = useAddress();
  const marked = useContext(Marked);
  const { icon: Icon, title, sub } = eventOf(r);
  return (
    <a aria-current={marked === r.key || undefined} className={cn(quiet, inside && "ps-9.5 phone:ps-9.5")} data-row={r.key} data-type={r.type} {...link(openAt(address, r))}>
      <Icon aria-hidden="true" />
      <Says sub={sub} title={title} />
      <span className="ms-auto flex shrink-0 items-center gap-3.5 ps-2 text-app-mut text-app-sm tabular-nums">
        <Mark name={r.project} />
        <When dated={dated} r={r} />
      </span>
    </a>
  );
}

// timesOf is what the same did several times, in one line.
function timesOf(rows: HistoryRow[]): [string, string] {
  const [first] = rows;
  if (first.type === "guard") {
    const at = [...rows].sort((x, y) => Date.parse(x.at) - Date.parse(y.at)).map((r) => hour.format(new Date(r.at)));
    return [
      eventOf(first).title,
      t("history.guard.times", { n: rows.length, hours: at.length > 5 ? list.format([...at.slice(0, 4), t("history.guard.others", { n: at.length - 4 })]) : list.format(at) }),
    ];
  }
  const changes = rows.reduce((n, r) => n + (r.changes || 0), 0);
  return [t(`history.${first.type as "brain" | "flaky"}.times`, { n: rows.length }), changes > 0 ? tn("history.brain.sub", changes) : ""];
}

// Events are the times the brain or a guard did something: from two of them, in a line that unfolds.
function Events({ where, of, dated }: { where: string; of: Quiet; dated?: string }) {
  const work = useQuery("work");
  const { unfolded } = useView();
  const { rows } = of;
  if (rows[0].type === "bots") return <Row dated={dated} row={rows[0]} />;
  if (rows.length < 2) return <Event dated={dated} row={rows[0]} />;
  const fold = foldOf(where, of);
  const open = unfolded.includes(fold) || opensIn(rows, work);
  const { icon: Icon } = eventOf(rows[0]);
  const [title, sub] = timesOf(rows);
  const projects = [...new Set(rows.map((r) => r.project))];
  return (
    <>
      <button aria-expanded={open} className={cn(quiet, "cursor-pointer")} data-fold={fold} onClick={() => unfold(fold)} type="button">
        <Icon aria-hidden="true" />
        <Says sub={sub} title={title} />
        <ChevronRight className={cn(open && "rotate-90")} />
        <span className="ms-auto flex shrink-0 items-center gap-3.5 text-app-mut text-app-sm">
          {projects.map((name) => (
            <Mark key={name} name={name} />
          ))}
          <When dated={dated} r={rows.at(-1)!} />
        </span>
      </button>
      {open && rows.map((r) => <Event dated={dated} inside key={r.key} row={r} />)}
    </>
  );
}

const band =
  "flex min-h-9 w-full items-center gap-x-2.5 gap-y-0.5 rounded-app-row bg-app-band px-3 text-start text-app-md phone:min-h-app-touch phone:flex-wrap phone:px-2 phone:py-1.5";

// Heading heads some rows, and stays at the top while they go by. With press it folds them.
export function Heading({ icon, name, says, end, open, press }: { icon?: ReactNode; name: string; says?: ReactNode; end?: ReactNode; open?: boolean; press?: () => void }) {
  const all = (
    <>
      {press && <ChevronDown aria-hidden="true" className={cn("size-3.5 shrink-0 text-app-mut", !open && "-rotate-90")} />}
      {icon && <span className="-mx-px flex shrink-0 text-app-mut [&>svg]:size-3.5">{icon}</span>}
      <span className="font-medium">{name}</span>
      <span className="min-w-0 truncate text-app-mut tabular-nums phone:whitespace-normal">{says}</span>
    </>
  );
  return (
    <h3 className="sticky top-0 z-10 bg-app-bg pt-3 font-normal" data-band={name}>
      <span className="relative flex">
        {press ? (
          <button aria-expanded={open} className={cn(band, "cursor-pointer hover:text-app-fg", focus)} onClick={press} type="button">
            {all}
          </button>
        ) : (
          <span className={band}>{all}</span>
        )}
        {end && <span className="absolute inset-y-0 end-3 flex items-center text-app-mut text-app-sm tabular-nums phone:end-2">{end}</span>}
      </span>
    </h3>
  );
}

const icons: Partial<Record<Band["is"], ReactNode>> = {
  reports: <FileText />,
  reviews: <ShieldCheck />,
  versions: <Tag />,
  auto: <Repeat />,
  failed: <StateIcon standing={standingOfKind("failed")} />,
  merged: <StateIcon standing={standingOfKind("merged")} />,
};

// Reports are what was reported, each with what it answers.
function Reports({ rows }: { rows: HistoryRow[] }) {
  const address = useAddress();
  const marked = useContext(Marked);
  return (
    <div className="grid grid-cols-3 gap-3 px-3 pt-2.5 pb-1 @max-[760px]:grid-cols-2 @max-[480px]:grid-cols-1 phone:grid-cols-1 phone:px-2">
      {rows.map((r) => (
        <article
          aria-current={marked === r.key || undefined}
          className="relative flex min-w-0 flex-col rounded-app-card border border-app-line bg-app-card px-3 py-2.5 shadow-app hover:border-app-line2 aria-[current=true]:border-app-fg aria-[current=true]:ring-1 aria-[current=true]:ring-app-fg has-[a:focus-visible]:outline-2 has-[a:focus-visible]:outline-app-blue"
          data-row={r.key}
          key={r.key}
        >
          <p className="flex items-center gap-1.75 text-app-mut text-app-sm">
            <FileText aria-hidden="true" className="size-3.5" />
            <time className="tabular-nums" dateTime={r.at} title={whenIs(r.at)}>
              {hour.format(new Date(r.at))}
            </time>
            <Mark name={r.project} />
            {!!r.worked && <span className="ms-auto tabular-nums">{took(r.worked)}</span>}
          </p>
          <h4 className="mt-1.5 text-pretty font-medium wrap-anywhere">
            <a className={cover} title={fullTitle(r)} {...link(openAt(address, r))}>
              {titleOf(r)}
            </a>
          </h4>
          {aboutOf(r) && (
            <p className="mt-1 line-clamp-5 text-app-fg2 text-app-md wrap-anywhere" data-gist="">
              {aboutOf(r)}
            </p>
          )}
          {r.type === "work" && r.page && (
            <a className={cn(plainButton, "relative z-2 mt-2.5 self-start", focus)} data-page={r.page} {...link(pageOf(address, r))}>
              <FileText />
              {t("history.menu.page")}
            </a>
          )}
        </article>
      ))}
    </div>
  );
}

// Ended is how many rows a heading has, and how they ended when it is not all in the same way.
const Ended = ({ rows }: { rows: HistoryRow[] }) => (
  <>
    {rows.length}
    {kindsOf(rows).map(([kind, n]) => (
      <Fragment key={kind}>
        {" · "}
        {kind === "failed" ? <span className="text-app-red">{tn("history.failed", n)}</span> : tn(`history.sum.${kind}`, n)}
      </Fragment>
    ))}
  </>
);

// Bands are the rows of a day, or of what is new. cards has the reports in cards, with what each answers.
export function Bands({ where, bands, dated, cards }: { where: string; bands: Band[]; dated?: string; cards?: boolean }) {
  const work = useQuery("work");
  const { unfolded } = useView();
  return bands.map((b) => {
    const open = !isShut(unfolded, where, b) || opensIn(b.rows, work);
    const { worked } = sumOf(b.rows);
    const mixed = b.is !== "works" && new Set(b.rows.map(projectOf)).size > 1;
    return (
      <section data-is={b.is} key={b.key}>
        <Heading
          end={b.is === "works" && worked > 0 && <span className="@max-[480px]:hidden">{t("history.worked", { time: took(worked) })}</span>}
          icon={b.project ? <ProjectMark name={b.project} /> : icons[b.is]}
          name={b.name}
          open={open}
          press={() => unfold(shutOf(where, b))}
          says={b.is === "auto" ? quietOf(b.rows).length : b.is === "works" || b.is === "merged" ? <Ended rows={b.rows} /> : b.rows.length}
        />
        {open &&
          (b.is === "auto" ? (
            quietOf(b.rows).map((q) => <Events dated={dated} key={q.key} of={q} where={where} />)
          ) : b.is === "versions" ? (
            b.rows.map((r) => <Event dated={dated} key={r.key} row={r} />)
          ) : b.is === "reports" && cards ? (
            <Reports rows={b.rows} />
          ) : (
            b.rows.map((r) => (idOf(r) || r.pulls ? <Row bare={!b.rows.some(hasRef)} dated={dated} key={r.key} mixed={mixed} row={r} /> : null))
          ))}
      </section>
    );
  });
}
