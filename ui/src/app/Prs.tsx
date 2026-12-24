import {
  ChevronRight,
  CircleCheck,
  CircleX,
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  GitPullRequestDraft,
  Layers,
  ListFilter,
  Users,
  X,
  type LucideIcon,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { closeMenu, contextMenu } from "~/components/work/ContextMenu";
import type { FrameData } from "~/data/frame";
import { filterKeys, filterOf, idOf, isRow, moreClosed, prsAddress, type Filter, type PrGroup, type PrRow, type Prs } from "~/data/prs";
import { locale, t, type Key } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link, navigate, useAddress, useQuery } from "~/router";
import { whyText } from "~/work/format";
import { usePhone } from "~/work/phone";
import { Clock, EndedAt, Lines, Risk } from "./BoardBits";
import { BoardMenu } from "./BoardMenu";
import { focus, iconButton, plainButton, touchButton } from "./look";
import { ProjectMark } from "./ProjectMark";
import { actionsOfRow, loadOlder, showBots, showFilter, useShown, useView } from "./prsView";
import { goesInOf, undoneOf } from "./workActions";

const lower = (s: string) => s.charAt(0).toLowerCase() + s.slice(1);

// missOf is what a pull request lacks to be merged on its own, in words.
export function missOf({ code, detail = "" }: { code: string; detail?: string }): string {
  if (code === "checks" || code === "brief") return t(`inbox.am.no.${code}.${detail}` as Key);
  const [lines, max = ""] = detail.split("/");
  return code === "size" ? t("inbox.am.no.size", { lines, max }) : t(`inbox.am.no.${code}` as Key, { path: detail, state: detail });
}

// lineOf is the one sentence a row says.
export function lineOf(r: PrRow): string {
  if (r.state === "merged") return [t(r.alone ? "prs.alone" : "prs.person"), r.ships && t(`prs.${r.ships}`), undoneOf(r)].filter(Boolean).join(" · ");
  if (r.task_state === "queued") return t("prs.queued");
  if (r.task_state === "waiting") return t("prs.asks");
  if (r.task_state === "stopping") return t("prs.stopping");
  if (r.task_state) return [t(`board.doing.${r.phase || "setup"}`), r.round && t("prs.round", { n: r.round })].filter(Boolean).join(" · ");
  const goesIn = goesInOf(r);
  if (goesIn) return goesIn;
  if (r.stopped === "cancelled") return t("prs.cancelled");
  if (r.stopped) {
    const why = whyText(r.why);
    return why ? t("prs.failed", { why: lower(why) }) : t("prs.failedOnly");
  }
  if (r.misses) return t("prs.notAlone", { why: lower(missOf(r.misses)) });
  if (r.summary) return r.summary;
  if (r.reverts) return t("prs.undoes", { n: r.reverts });
  return r.author ? t("prs.by", { who: r.author }) : "";
}

const hour = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });

// When is the clock of one kamar is at, the hour of a merge and how long the rest wait.
function When({ row: r }: { row: PrRow }) {
  if (!r.at) return null;
  if (r.task_state === "running") return <Clock since={r.at} />;
  if (r.state !== "merged") return <EndedAt when={r.at} />;
  const at = hour.format(new Date(r.at));
  return (
    <time className="whitespace-nowrap tabular-nums" dateTime={r.at}>
      {dayOf(r.at).ago === 1 ? `${lower(t("prs.yesterday"))} ${at}` : at}
    </time>
  );
}

// iconOf is the pull request as it stands: open, a draft kamar or somebody is still at, merged or closed.
function iconOf(r: PrRow, group: PrGroup): [LucideIcon, string] {
  if (r.state === "merged") return [GitMerge, "text-app-violet"];
  if (r.state === "closed") return [GitPullRequestClosed, "text-app-red"];
  if (group === "working" || (group !== "yours" && r.state === "draft")) return [GitPullRequestDraft, "text-app-mut"];
  return r.stopped ? [GitPullRequest, "text-app-red"] : [GitPullRequest, "text-app-green"];
}

function Row({ row: r, group, frame, open }: { row: PrRow; group: PrGroup; frame: FrameData; open: boolean }) {
  const address = useAddress();
  const phone = usePhone();
  const at = frame.projects.findIndex((p) => p.name === r.project);
  const red = r.red || (r.checks && r.checks.passed < r.checks.of);
  const Check = red ? CircleX : CircleCheck;
  const [Icon, color] = iconOf(r, group);
  const small = "inline-flex shrink-0 items-center gap-1 tabular-nums [&_svg]:size-3.25";
  const mark = r.project && (
    <span className="shrink-0" title={r.project}>
      <ProjectMark at={Math.max(0, at)} name={r.project} />
      <span className="sr-only">{r.project}</span>
    </span>
  );
  const overlaps = !!r.overlaps?.length && (
    <span className={cn(small, "text-app-amber")} data-overlaps="" title={t("prs.overlaps", { n: r.overlaps.join(", ") })}>
      <Layers aria-hidden="true" />
      <span aria-hidden="true">{r.overlaps[0]}</span>
      <span className="sr-only">{t("prs.overlaps", { n: r.overlaps.join(", ") })}</span>
    </span>
  );
  // On a phone there is only room for the checks that fail.
  const checks = (r.checks || r.red) && (!phone || red) && (
    <span className={cn(small, red ? "text-app-red" : "[&_svg]:text-app-green")} data-checks={red ? "red" : "ok"} title={t(r.red ? "prs.red" : "prs.checks")}>
      <Check aria-hidden="true" />
      {r.checks ? <span className="phone:sr-only">{t("detail.at", { n: r.checks.passed, of: r.checks.of })}</span> : <span className="sr-only">{t("prs.red")}</span>}
    </span>
  );
  const says = (
    <span className="min-w-0 truncate" data-line="">
      {[r.number, lineOf(r)].filter(Boolean).join(" · ")}
    </span>
  );
  const when = (
    <span className={cn("shrink-0 text-end text-app-mut text-app-sm", r.state === "merged" ? "min-w-16.5" : "min-w-11")}>
      <When row={r} />
    </span>
  );
  return (
    <a
      aria-current={open || undefined}
      className={cn(
        "flex min-h-10 min-w-0 items-center gap-2.5 border-app-line border-b px-4.5 py-1.25 hover:bg-app-hov aria-[current=true]:bg-app-sel phone:min-h-13 phone:items-start phone:px-4 phone:py-2.75",
        focus,
        "focus-visible:-outline-offset-2",
      )}
      data-pr={idOf(r)}
      {...link(prsAddress(filterOf(address), { work: idOf(r) }))}
      {...contextMenu(() => <BoardMenu actions={actionsOfRow(r)} close={closeMenu} />)}
    >
      <Icon aria-hidden="true" className={cn("size-3.5 shrink-0 phone:mt-1", color)} />
      <span className="min-w-0 flex-1">
        <span className="flex min-w-0 items-center gap-1.75 phone:items-start">
          <span className="truncate font-medium phone:line-clamp-2 phone:whitespace-normal phone:text-app-touch">{r.title}</span>
          {r.state === "draft" && group === "others" && (
            <span className="shrink-0 rounded-app-badge border border-app-line px-1.25 text-app-2xs text-app-mut leading-4 phone:mt-0.75">{t("prs.draft")}</span>
          )}
        </span>
        <span className="flex min-w-0 items-center gap-2 text-app-mut text-app-sm phone:mt-0.5">
          {phone && mark}
          {says}
          {phone && (
            <>
              {overlaps}
              {checks}
              {r.risk && <Risk level={r.risk} />}
            </>
          )}
        </span>
      </span>
      {!phone && (
        <span className="flex shrink-0 items-center gap-3.5 text-app-mut text-app-sm">
          {overlaps}
          {checks}
          <Lines added={r.additions} taken={r.deletions} />
          {r.risk && <Risk level={r.risk} />}
          {mark}
        </span>
      )}
      {when}
    </a>
  );
}

function Header({ icon: Icon, color, title, n, note, children }: { icon?: LucideIcon; color?: string; title: string; n?: number; note?: string; children?: ReactNode }) {
  return (
    <h2 className="sticky top-0 z-10 flex h-8.5 items-center gap-2 border-app-line border-b bg-app-soft px-4.5 font-semibold text-app-sm phone:h-9.5 phone:px-4 phone:text-app-touch">
      {Icon && <Icon aria-hidden="true" className={cn("size-3.5 shrink-0", color)} />}
      <span className="truncate">{title}</span>
      {!!n && <span className="font-medium text-app-mut text-app-xs tabular-nums">{n}</span>}
      {note && <span className="font-normal text-app-mut text-app-xs">{note}</span>}
      <span className="flex-1" />
      {children}
    </h2>
  );
}

const dayName = new Intl.DateTimeFormat(locale, { weekday: "long", day: "numeric", month: "long" });

// dayOf is the day of a merge, as its heading says it, and how many days ago it was.
export function dayOf(when: string | undefined, now = new Date()) {
  const d = new Date(when || now);
  const start = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const ago = Math.round((start(now) - start(d)) / 86_400_000);
  const says = dayName.format(d);
  return { ago, says: ago <= 0 ? t("prs.today") : ago === 1 ? t("prs.yesterday") : says.charAt(0).toUpperCase() + says.slice(1) };
}

// PrsPage are the pull requests by what they wait for, each in one group, and the merged ones by day.
export function PrsPage({ data: all, frame }: { data: Prs; frame: FrameData }) {
  const project = useStored(projectKey);
  const address = useAddress();
  const work = useQuery("work");
  const { filtering } = useView();
  const filter = filterOf(address);
  const filtered = filterKeys.some((k) => filter[k]);
  const data = useShown(all, address, project, work)!;
  const rows = (group: PrGroup, list: PrRow[]) => list.map((r) => <Row frame={frame} group={group} key={idOf(r)} open={isRow(r, work)} row={r} />);
  const some = data.yours.length + data.others.length + data.bots.length + data.working.length + data.merged.length + (data.closed?.length || 0);
  // The days of the last two go together under the group, unless there are none or a filter looks in all of them.
  const together = !filtered && data.recent > 0;
  const days = useMemo(() => {
    const out: { says: string; first?: boolean; rows: PrRow[] }[] = [];
    for (const r of data.merged) {
      const { ago, says } = dayOf(r.at);
      const day = together && ago <= 1 ? "" : says;
      if (out.at(-1)?.says === day) out.at(-1)!.rows.push(r);
      else out.push({ says: day, rows: [r] });
    }
    return out;
  }, [data.merged, together]);
  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto text-app [scrollbar-color:var(--app-track)_transparent] [scrollbar-width:thin]" data-prs="">
      {(filtering || filtered) && <FilterRow data={all} filter={filter} />}
      {!data.yours.length && !filtered && (
        <p className="mx-4.5 my-4 rounded-app-card border border-app-line border-dashed px-4 py-6 text-center text-app-mut phone:mx-4" data-empty="">
          {t(some ? "prs.none" : "prs.noneAtAll")}
        </p>
      )}
      {!some && filtered && <p className="px-4 py-12 text-center text-app-mut">{t("prs.noneFound")}</p>}
      {data.yours.length > 0 && (
        <section data-group="yours">
          <Header color="text-app-green" icon={GitPullRequest} n={data.yours.length} title={t("prs.yours")}>
            <a
              className={cn("shrink-0 font-medium text-app-fg2 hover:text-app-fg", focus)}
              data-review=""
              {...link(prsAddress(filter, { work: idOf(data.yours[0]), review: true }))}
            >
              {t("detail.review")}
            </a>
          </Header>
          {rows("yours", data.yours)}
        </section>
      )}
      {data.others.length + data.bots.length > 0 && (
        <section data-group="others">
          <Header color="text-app-mut" icon={Users} n={data.others.length} title={t("prs.others")} />
          {rows("others", data.others)}
          {data.bots.length > 0 && (
            <>
              <button
                aria-expanded={data.unfolded}
                className={cn(
                  "flex min-h-10 w-full cursor-pointer items-center gap-2.5 border-app-line border-b px-4.5 text-start text-app-mut hover:bg-app-hov aria-expanded:[&>svg]:rotate-90 phone:min-h-13 phone:px-4",
                  focus,
                )}
                data-bots=""
                onClick={() => showBots(!data.unfolded)}
                type="button"
              >
                <ChevronRight className="size-3.5 shrink-0" />
                {data.bots.length === 1 ? t("prs.bots.one") : t("prs.bots", { n: data.bots.length })}
              </button>
              {data.unfolded && rows("bots", data.bots)}
            </>
          )}
        </section>
      )}
      {data.working.length > 0 && (
        <section data-group="working">
          <Header color="text-app-mut" icon={GitPullRequestDraft} n={data.working.length} title={t("prs.working")} />
          {rows("working", data.working)}
        </section>
      )}
      {data.merged.length > 0 && (
        <section data-group="merged">
          <Header color="text-app-violet" icon={GitMerge} n={together ? data.recent : undefined} note={together ? t("prs.lately") : undefined} title={t("prs.merged")} />
          {days.map((d) => (
            <div data-day={d.says} key={d.says}>
              {d.says && <Header title={d.says} />}
              {rows("merged", d.rows)}
            </div>
          ))}
          {data.before && <Older asks={!!data.closed?.length} bringing={data.bringing} load={() => void loadOlder(all, address, project)} n={data.merged.length} />}
        </section>
      )}
      {!!data.closed?.length && (
        <section data-group="closed">
          <Header color="text-app-red" icon={GitPullRequestClosed} n={Math.max(data.closed_all ?? 0, data.closed.length)} title={t("prs.closed")} />
          {rows("closed", data.closed)}
          {(data.closed_all ?? 0) > data.closed.length && (
            <a
              className={cn("flex min-h-11 items-center justify-center px-4 text-app-mut text-app-sm hover:text-app-fg", focus)}
              data-more-closed=""
              {...link(moreClosed(filter, work))}
            >
              {t("prs.older")}
            </a>
          )}
        </section>
      )}
    </div>
  );
}

// Older brings the days before as it comes into sight, or only when asked: with the closed ones under it, they would never
// be reached.
function Older({ asks, bringing, load, n }: { asks: boolean; bringing: string; load: () => void; n: number }) {
  const at = useRef<HTMLButtonElement>(null);
  const run = useRef(load);
  run.current = load;
  useEffect(() => {
    if (asks || bringing || !at.current || typeof IntersectionObserver === "undefined") return;
    const seen = new IntersectionObserver((all) => all.some((x) => x.isIntersecting) && run.current(), { rootMargin: "400px" });
    seen.observe(at.current);
    return () => seen.disconnect();
  }, [asks, bringing, n]);
  return (
    <button className={cn("min-h-11 w-full cursor-pointer px-4 text-center text-app-mut text-app-sm hover:text-app-fg", focus)} data-older="" onClick={load} ref={at} type="button">
      {t(bringing === "failed" ? "prs.retry" : asks && !bringing ? "prs.older" : "prs.loading")}
    </button>
  );
}

// go puts a filter in the address, and leaves open what is.
const go = (filter: Filter) => navigate(prsAddress(filter, { work: new URLSearchParams(location.search).get("work") || undefined }), true);

function FilterRow({ data, filter }: { data: Prs; filter: Filter }) {
  const [words, setWords] = useState(filter.q || "");
  const now = useRef(filter);
  now.current = filter;
  useEffect(() => {
    if (words.trim() === (now.current.q || "")) return;
    const timer = window.setTimeout(() => go({ ...now.current, q: words.trim() }), 250);
    return () => window.clearTimeout(timer);
  }, [words]);
  // Taken off from the button of the header, the words go too.
  useEffect(() => {
    if (!filter.q) setWords("");
  }, [filter.q]);
  const box = cn(
    "h-7.5 min-w-0 rounded-app-row border border-app-line bg-app-card px-2.25 text-app-fg outline-none placeholder:text-app-mut phone:h-app-touch phone:text-base",
    focus,
  );
  const pick = (key: "repo" | "author", label: string, all: string, of: string[]) => (
    <select aria-label={label} className={cn(box, "max-w-55 phone:max-w-none phone:flex-1")} onChange={(e) => go({ ...filter, [key]: e.target.value })} value={filter[key] || ""}>
      <option value="">{all}</option>
      {[...new Set([...of, ...(filter[key] ? [filter[key]!] : [])])].map((x) => (
        <option key={x} value={x}>
          {x}
        </option>
      ))}
    </select>
  );
  return (
    <div className="flex flex-wrap items-center gap-2 border-app-line border-b px-4.5 py-2 phone:px-4" data-filter="" role="search">
      <input
        aria-label={t("prs.words")}
        autoFocus={!filterKeys.some((k) => filter[k])}
        className={cn(box, "w-60 phone:w-full")}
        onChange={(e) => setWords(e.target.value)}
        placeholder={t("prs.words")}
        type="search"
        value={words}
      />
      {pick("repo", t("prs.repo"), t("prs.allRepos"), data.repos)}
      {pick("author", t("prs.author"), t("prs.allAuthors"), data.authors)}
      <label className="flex cursor-pointer items-center gap-1.75 text-app-fg2 phone:min-h-app-touch phone:w-full">
        <input checked={!!filter.closed} onChange={(e) => go({ ...filter, closed: e.target.checked ? "1" : "" })} type="checkbox" />
        {t("prs.withClosed")}
      </label>
    </div>
  );
}

// PrsTop is the filter in the header: how to open it, that there is one, and how to take it off with one press.
export function PrsTop() {
  const { filtering } = useView();
  const phone = usePhone();
  const filter = filterOf(useAddress());
  const on = filterKeys.some((k) => filter[k]);
  const button = cn(phone ? touchButton : iconButton, focus);
  return (
    <>
      {!phone && <span className="flex-1" />}
      {on && (
        <button
          aria-label={t("prs.unfilter")}
          className={cn(plainButton, "h-6.5 px-2 text-app-sm phone:px-2.5", focus)}
          data-unfilter=""
          onClick={() => {
            showFilter(false);
            go({});
          }}
          title={t("prs.unfilter")}
          type="button"
        >
          {!phone && t("prs.filtering")}
          <X />
        </button>
      )}
      <button
        aria-label={t("prs.filter")}
        aria-pressed={on || filtering}
        className={cn(button, "relative aria-pressed:bg-app-sel aria-pressed:text-app-fg")}
        data-filter-button=""
        onClick={() => showFilter(!filtering)}
        title={t("prs.filter")}
        type="button"
      >
        <ListFilter />
        {on && <i aria-hidden="true" className="absolute end-1 top-1 size-1.5 rounded-full bg-app-on" />}
      </button>
    </>
  );
}
