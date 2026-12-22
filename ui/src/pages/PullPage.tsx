import {
  ChevronRight,
  CircleCheck,
  ExternalLink,
  FileCode2,
  GitCommitHorizontal,
  GitCompareArrows,
  GitMerge,
  Hand,
  History,
  ListOrdered,
  ListChecks,
  LoaderCircle,
  MessageSquare,
  Rocket,
  Sparkles,
  TriangleAlert,
  type LucideIcon,
} from "lucide-react";
import { useState, type ReactNode } from "react";
import { Button, buttonVariants } from "~/components/ui/button";
import { Changes } from "~/components/work/Changes";
import { Chip } from "~/components/work/Chip";
import { Diffstat } from "~/components/work/Diffstat";
import { Clamp, Fold, useFolds, words } from "~/components/work/Fold";
import { Markdown } from "~/components/work/Markdown";
import { NotUpdated } from "~/components/work/NotUpdated";
import { Avatar } from "~/components/work/People";
import { Checks, Conversation, PullActions, Reviews, type Activity } from "~/components/work/PullActivity";
import { PullDecisions } from "~/components/work/PullDecision";
import { Skeleton } from "~/components/work/Skeleton";
import { BriefGlyph, PullIcon, RiskGlyph } from "~/components/work/Status";
import { Topbar } from "~/components/work/Topbar";
import { act } from "~/data/act";
import { api, useData } from "~/data/api";
import { drafted, type AutoMerge, type PullLine, type PullQuestions, type PullView, type Risk } from "~/data/work";
import { t, tn, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, navigate, query, useAddress } from "~/router";
import { briefOf, plain, pullLines, pullOpens, pullParts, told as toldOf, type PullPart } from "~/work/fold";
import { ago, at } from "~/work/format";
import { turnText } from "~/work/pull";

const textLink = "text-foreground underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground";
const card = "rounded-xl border bg-card";
const heading = "mt-7 mb-2 flex items-center gap-2 font-medium text-muted-foreground text-xs";
const prose = "text-sm [&_p]:my-0 [&_p+p]:mt-2";

const riskName = (level: string) => t(("risk." + level) as Key);

function Prop({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid min-h-7.5 grid-cols-[92px_minmax(0,1fr)] items-center gap-2">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="flex min-w-0 items-center gap-1.5 wrap-anywhere">{children}</dd>
    </div>
  );
}

function Count({ n }: { n: number }) {
  return <span className="font-normal text-muted-foreground tabular-nums">{n}</span>;
}

function Items({ title, items }: { title?: string; items?: string[] }) {
  if (!items?.length) return null;
  return (
    <>
      {title && (
        <h3 className={heading}>
          {title} <Count n={items.length} />
        </h3>
      )}
      <ul className="flex list-disc flex-col gap-1.5 ps-4.5">
        {items.map((c, i) => (
          <li key={i}>
            <Markdown className={prose} text={c} />
          </li>
        ))}
      </ul>
    </>
  );
}

const order: Record<string, number> = { high: 0, medium: 1, low: 2 };
const byLevel = (x: Risk, y: Risk) => (order[x.level] ?? 3) - (order[y.level] ?? 3);

const groups = ["code", "tests", "generated"] as const;

function fileGroup(path: string): (typeof groups)[number] {
  if (/(^|\/)(go\.sum|package-lock\.json|pnpm-lock\.yaml|yarn\.lock|Cargo\.lock)$|(^|\/)(dist|vendor|node_modules)\//.test(path)) return "generated";
  if (/(_test\.go|\.test\.[jt]sx?|\.spec\.[jt]sx?)$|(^|\/)(tests?|__tests__)\//.test(path)) return "tests";
  return "code";
}

type Touched = PullView["files_touched"][number];

function File({ f }: { f: Touched | { path: string } }) {
  const i = f.path.lastIndexOf("/");
  return (
    <div className="flex min-h-7.5 items-center gap-2.5 rounded-md px-2.5 hover:bg-accent/60" title={f.path}>
      <FileCode2 className="size-3.5 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1 truncate font-mono text-xs">
        <span className="text-muted-foreground">{f.path.slice(0, i + 1)}</span>
        {f.path.slice(i + 1)}
      </span>
      {"additions" in f && <Diffstat add={f.additions} del={f.deletions} />}
    </div>
  );
}

function Files({ files }: { files: Touched[] }) {
  const shown = groups.map((g) => ({ g, items: files.filter((f) => fileGroup(f.path) === g) })).filter((x) => x.items.length);
  return (
    <div className={cn(card, "p-1.5")}>
      {shown.map(({ g, items }) => (
        <div key={g}>
          {shown.length > 1 && <div className="px-2.5 pt-2 pb-1 text-muted-foreground text-xs">{t(`pull.files.${g}`)}</div>}
          {items.map((f) => (
            <File f={f} key={f.path} />
          ))}
        </div>
      ))}
    </div>
  );
}

// Zone is one area of a change with what it does there, its risks and its files; the zone with no area holds the
// risks of the change as a whole.
interface Zone {
  area: string;
  what?: string;
  risks: Risk[];
  files: (Touched | { path: string })[];
  adds: number;
  dels: number;
}

function zonesOf(b: NonNullable<PullView["brief"]>, touched: Touched[]): Zone[] {
  const byPath = new Map(touched.map((f) => [f.path, f]));
  const zones: Zone[] = (b.changes || []).map((c) => {
    const files = (c.files || []).map((path) => byPath.get(path) || { path });
    const adds = files.reduce((n, f) => n + ("additions" in f ? f.additions : 0), 0);
    const dels = files.reduce((n, f) => n + ("deletions" in f ? f.deletions : 0), 0);
    return { area: c.area, what: c.what, risks: [], files, adds, dels };
  });
  const whole: Zone = { area: "", risks: [], files: [], adds: 0, dels: 0 };
  for (const r of b.risks || []) (zones.find((z) => r.area && z.area === r.area) || whole).risks.push(r);
  const worst = (z: Zone) => Math.min(3, ...z.risks.map((r) => order[r.level] ?? 3));
  return (whole.risks.length ? [whole, ...zones] : zones)
    .map((z) => ({ ...z, risks: [...z.risks].sort(byLevel) }))
    .sort((x, y) => worst(x) - worst(y) || y.risks.length - x.risks.length || y.adds + y.dels - (x.adds + x.dels));
}

function NewTag() {
  return <Chip tone="blue">{t("pull.new")}</Chip>;
}

function RiskRow({ r, resolved }: { r: Risk & { how?: string }; resolved?: boolean }) {
  return (
    <div className="flex items-start gap-2.5 border-t py-2 first:border-t-0 max-sm:flex-wrap max-sm:gap-y-1">
      <span className={cn("mt-px inline-flex w-19 flex-none items-center gap-1.5 font-medium text-xs max-sm:w-auto", resolved && "text-muted-foreground opacity-72")}>
        <RiskGlyph level={r.level} /> {riskName(r.level)}
      </span>
      <div className="min-w-0 flex-1 max-sm:order-2 max-sm:basis-full">
        <Markdown className={cn(prose, resolved && "text-muted-foreground")} text={r.what} />
        {r.how && (
          <div className="mt-1 flex items-start gap-1.5">
            <CircleCheck className="mt-1 size-3.5 shrink-0 text-success-foreground" />
            <Markdown className={prose} text={r.how} />
          </div>
        )}
      </div>
      {r.new && <NewTag />}
    </div>
  );
}

function ZoneRow({ z }: { z: Zone }) {
  const [open, setOpen] = useState(z.risks.length > 0);
  const top = z.risks[0]?.level;
  return (
    <div className="border-t first:border-t-0">
      <button
        aria-expanded={open}
        className="flex min-h-9.5 w-full cursor-pointer items-center gap-2 rounded-xl px-3 text-left text-sm outline-none hover:bg-accent/60 focus-visible:ring-2 focus-visible:ring-ring"
        onClick={() => setOpen(!open)}
        type="button"
      >
        <ChevronRight className={cn("size-3.5 shrink-0 text-muted-foreground transition-transform", open && "rotate-90")} />
        <span className="max-w-[45%] shrink-0 truncate font-medium max-sm:max-w-none max-sm:flex-1 max-sm:shrink">{z.area || t("pull.whole")}</span>
        {!open && z.what && <span className="min-w-0 flex-1 truncate text-muted-foreground max-sm:hidden">{plain(z.what)}</span>}
        <span className="ms-auto inline-flex flex-none items-center gap-2.5 text-xs">
          {z.risks.some((r) => r.new) && <NewTag />}
          {top ? <RiskGlyph count={z.risks.length} level={top} title={tn("pull.zoneRisks", z.risks.length)} /> : <span className="text-muted-foreground">{t("pull.noRisks")}</span>}
          {z.adds + z.dels > 0 && <Diffstat add={z.adds} bar={false} del={z.dels} />}
        </span>
      </button>
      {open && (
        <div className="px-3.5 pb-3 ps-8.5 max-sm:ps-3.5">
          {z.what && <Markdown className={cn(prose, "text-muted-foreground")} text={z.what} />}
          {z.risks.length > 0 && (
            <div className="mt-1.5">
              {z.risks.map((r, i) => (
                <RiskRow key={i} r={r} />
              ))}
            </div>
          )}
          {z.files.length > 0 && (
            <div className="-mx-2.5 mt-1.5">
              {z.files.map((f) => (
                <File f={f} key={f.path} />
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

// AskBrief is what a pull request that kamar does not brief on its own shows, as one of a public repository: why, and
// a button to have it briefed as it is now; once asked, that kamar is on it.
function AskBrief({ p, path, stale }: { p: PullView; path: string; stale: boolean }) {
  const box = "mb-3 flex flex-wrap items-center gap-x-2.5 gap-y-2 rounded-lg bg-accent/60 px-3.5 py-3 text-sm [&>svg]:size-3.5 [&>svg]:shrink-0";
  if (p.brief_asked)
    return (
      <div className={box} role="status">
        <LoaderCircle className="animate-spin" /> {t("pull.briefing")}
      </div>
    );
  return (
    <div className={box}>
      <Hand />
      <span className="min-w-55 flex-1">{t(stale ? "pull.askStale" : "pull.askWhy")}</span>
      <Button onClick={() => act(() => api(path + "/brief", {}), { change: (at, data) => (at === path && data ? { ...data, brief_asked: true } : data) })} variant="outline">
        <Sparkles /> {t(stale ? "pull.askAgain" : "pull.askNow")}
      </Button>
    </div>
  );
}

function Banner({ icon: Icon, quiet, children }: { icon: LucideIcon; quiet?: boolean; children: ReactNode }) {
  return (
    <div className={cn("mb-4 flex items-center gap-2.5 rounded-lg px-3 py-2 text-xs wrap-anywhere", quiet ? "bg-muted" : "bg-warning/10 text-warning-foreground")}>
      <Icon className="size-3.5 shrink-0" /> <span className="min-w-0">{children}</span>
    </div>
  );
}

// Brief is what kamar read in the pull request, in a few lines: what it does, its worst risk, how much there is to
// check, the commit it covers, and what changed since the brief before.
function Brief({ p, b, risks }: { p: PullView; b: NonNullable<PullView["brief"]>; risks: Risk[] }) {
  const adds = p.files_touched.reduce((n, f) => n + f.additions, 0);
  const dels = p.files_touched.reduce((n, f) => n + f.deletions, 0);
  const fresh = risks.filter((r) => r.new).length;
  const resolved = b.resolved?.length || 0;
  const top = risks[0]?.level;
  return (
    <div className={cn(card, "px-4.5 py-4 text-base")}>
      <Clamp lines={5}>
        <Markdown className="font-medium text-base leading-normal [&_p]:my-0 [&_p+p]:mt-2" text={b.summary} />
      </Clamp>
      <div className="mt-2.5 flex flex-wrap items-center gap-x-3.5 gap-y-1.5 text-muted-foreground text-xs [&>span]:inline-flex [&>span]:items-center [&>span]:gap-1.5 [&_svg]:size-3.5">
        {top && (
          <span>
            <RiskGlyph level={top} /> {riskName(top)}
          </span>
        )}
        {!!b.check?.length && (
          <span>
            <ListChecks /> {tn("pull.toCheck", b.check.length)}
          </span>
        )}
        <span>
          <GitCommitHorizontal /> {t("pull.covers", { sha: b.read_commit.slice(0, 7) })}
        </span>
        <Diffstat add={adds} bar={false} del={dels} />
      </div>
      {b.compared_with && (
        <div className="mt-3 rounded-lg bg-accent/60 px-3 py-2.5 text-sm">
          <div className="mb-1 flex items-center gap-1.5 text-muted-foreground text-xs">
            <GitCompareArrows className="size-3.5 shrink-0" /> {t("pull.since", { sha: b.compared_with.slice(0, 7) })}
          </div>
          {b.since && (
            <Clamp lines={4}>
              <Markdown className={prose} text={b.since} />
            </Clamp>
          )}
          <div className="mt-2 flex flex-wrap items-center gap-1.5 text-xs">
            {fresh > 0 && <Chip tone="blue">{tn("pull.newRisks", fresh)}</Chip>}
            {resolved > 0 && <Chip tone="green">{tn("pull.resolvedCount", resolved)}</Chip>}
            {fresh === 0 && resolved === 0 && <span className="text-muted-foreground">{t("pull.sameRisks")}</span>}
          </div>
        </div>
      )}
    </div>
  );
}

// Overlaps are the open pull requests that touch the same files.
function Overlaps({ repo, numbers }: { repo: string; numbers: number[] }) {
  const { data: open } = useData<PullLine[]>("/pulls?state=open&limit=200");
  return (
    <>
      <h2 className="mt-8 mb-3 flex items-center gap-2 font-medium text-sm">
        {t("pull.overlapsTitle")} <Count n={numbers.length} />
      </h2>
      <div className="flex flex-col gap-1.5">
        {numbers.map((n) => {
          const other = open?.find((x) => x.pull === `${repo}#${n}`);
          return (
            <a className={cn(card, "flex items-center gap-2.5 px-3 py-2.5 hover:bg-accent/60")} key={n} {...link(`/pulls/${repo}/${n}`)}>
              <PullIcon size={14} state={other?.state || "open"} />
              <span className="text-muted-foreground tabular-nums">#{n}</span>
              <span className="min-w-0 flex-1 font-medium">{other?.title}</span>
              {other && <Avatar agent={!!other.task} name={other.author} />}
            </a>
          );
        })}
      </div>
      <p className="mt-2 text-muted-foreground text-xs">{t("pull.overlapsHint")}</p>
    </>
  );
}

const tabs = [
  { id: "brief", icon: Sparkles, label: "pull.tabBrief" },
  { id: "conversation", icon: MessageSquare, label: "pull.tabConversation" },
  { id: "changes", icon: GitCompareArrows, label: "pull.tabChanges" },
] as const;

export function PullPage({ repo, number }: { repo: string; number: string }) {
  useAddress();
  const here = `/pulls/${repo}/${number}`;
  const { data: p, error } = useData<PullView>(here);
  const { data: activity, error: activityError } = useData<Activity>(p ? here + "/activity" : null);
  const { data: decided } = useData<PullQuestions>(p ? here + "/decisions" : null);
  const part = pullParts.find((x) => x === query("part"));
  const tab = tabs.find((x) => x.id === query("tab"))?.id || "brief";
  const folds = useFolds<PullPart>("pull", here, p && pullOpens(p, decided), tab === "brief" ? part : undefined);
  const crumbs = [{ to: "/pulls", label: t("pulls.title") }, `${repo}#${number}`];
  if (!p)
    return (
      <>
        <Topbar back="/pulls" crumbs={crumbs} />
        {error ? <p className="m-4 text-destructive-foreground text-sm">{t("common.error", { why: error })}</p> : <Skeleton />}
      </>
    );
  const said = activity ? activity.comments.length + activity.line_comments.length + activity.reviews.filter((r) => r.body).length : 0;
  const counts = { brief: 0, conversation: said, changes: p.files_touched.length };
  const bar = (
    <>
      <Topbar back="/pulls" crumbs={crumbs}>
        <div className="flex items-center gap-0.5 rounded-lg bg-muted p-0.5" role="tablist">
          {tabs.map(({ id, icon: Icon, label }) => (
            <button
              aria-selected={tab === id}
              className={cn(
                "flex h-7 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-md px-2 text-xs outline-none focus-visible:ring-2 focus-visible:ring-ring",
                tab === id ? "bg-popover text-foreground shadow-xs dark:bg-accent" : "text-muted-foreground hover:text-foreground",
              )}
              key={id}
              onClick={() => navigate(id === "brief" ? here : `${here}?tab=${id}`, true)}
              role="tab"
              type="button"
            >
              <Icon className="size-3.5 max-sm:hidden" /> {t(label)} {counts[id] > 0 && <Count n={counts[id]} />}
            </button>
          ))}
        </div>
        <a aria-label="GitHub" className={buttonVariants({ variant: "outline" })} href={p.url} rel="noreferrer" target="_blank">
          <ExternalLink /> <span className="max-md:hidden">GitHub</span>
        </a>
      </Topbar>
      {error && <NotUpdated why={error} />}
    </>
  );
  if (tab === "changes")
    return (
      <>
        {bar}
        <Changes head={p.head_sha} number={number} repo={repo} url={p.url} />
      </>
    );
  if (tab === "conversation")
    return (
      <>
        {bar}
        <div className="min-h-0 flex-1 overflow-y-auto">
          <div className="mx-auto max-w-205 px-8 pt-7 pb-15 max-md:px-4 max-md:pt-5 max-md:pb-10">
            <h1 className="mb-4.5 font-medium text-xl leading-[1.3] wrap-anywhere">{p.title}</h1>
            {activity ? (
              <Conversation a={activity} path={here} url={p.url} />
            ) : activityError ? (
              <p className="text-destructive-foreground text-sm">{t("common.error", { why: activityError })}</p>
            ) : (
              <Skeleton />
            )}
          </div>
        </div>
      </>
    );

  const b = briefOf(p);
  const risks = [...(b?.risks || [])].sort(byLevel);
  const zones = b ? zonesOf(b, p.files_touched) : [];
  const resolved = (b?.compared_with && b.resolved) || [];
  const told = toldOf(b, decided);
  const lines = pullLines(p, decided, words);
  const fold = (id: PullPart, title: string, body: ReactNode) => (
    <Fold id={id} line={lines[id]} onToggle={() => folds.toggle(id)} open={folds.open(id)} title={title}>
      {body}
    </Fold>
  );
  return (
    <>
      {bar}
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="grid min-h-full grid-cols-[minmax(0,1fr)_336px] max-lg:flex max-lg:flex-col">
          <div className="min-w-0 px-12 pt-8.5 pb-18 max-lg:px-8 max-lg:pb-8 max-md:px-4 max-md:pt-5.5">
            <div className="mx-auto max-w-190">
              <h1 className="mb-4 font-medium text-xl leading-[1.3] wrap-anywhere">{p.title}</h1>
              {p.waits_turn && (
                <Banner icon={ListOrdered} quiet>
                  {turnText(p.waits_turn)}
                </Banner>
              )}
              {p.brief_status === "stale" && b && <Banner icon={History}>{t("pull.staleBanner", { sha: b.read_commit.slice(0, 7) })}</Banner>}
              {(p.brief_status === "ask" || p.brief_asked || p.brief_status === "failed") && <AskBrief p={p} path={here} stale={!!b} />}
              {p.brief_status === "failed" && b && <Banner icon={TriangleAlert}>{t("pull.failedBanner", { why: p.brief?.error || "", sha: b.read_commit.slice(0, 7) })}</Banner>}
              {b ? (
                <>
                  <Brief b={b} p={p} risks={risks} />
                  <h3 className={heading}>{t("pull.why")}</h3>
                  <Clamp lines={4}>
                    <Markdown className={prose} text={b.why} />
                  </Clamp>
                </>
              ) : (
                p.brief_status !== "ask" && !p.brief_asked && <div className={cn(card, "px-4.5 py-4 text-muted-foreground")}>{p.brief?.error || t("pull.noBrief")}</div>
              )}
              {!!p.overlaps_with?.length && <Overlaps numbers={p.overlaps_with} repo={repo} />}
              <div className="mt-8 border-b empty:hidden">
                {(!!decided?.questions.length || told.length > 0) &&
                  fold(
                    "decisiones",
                    t("pull.part.decisiones"),
                    <>
                      {!!decided?.questions.length && (
                        <>
                          <h3 className={heading}>
                            {t(decided.questions.some((q) => !q.answer || q.answer.choice === "talk" || drafted(q.answer)) ? "pd.title" : "pd.titleDone")}{" "}
                            <Count n={decided.questions.length} />
                          </h3>
                          <PullDecisions pq={decided} />
                        </>
                      )}
                      <Items items={told} title={t("pull.decisions")} />
                    </>,
                  )}
                {!!b?.check?.length && fold("mirar", t("pull.check"), <Items items={b.check} />)}
                {(risks.length > 0 || resolved.length > 0) &&
                  fold(
                    "riesgos",
                    t("pull.part.riesgos"),
                    <>
                      {risks.length > 0 && (
                        <div>
                          {risks.map((r, i) => (
                            <RiskRow key={i} r={r} />
                          ))}
                        </div>
                      )}
                      {resolved.length > 0 && (
                        <>
                          <h3 className={heading}>
                            {t("pull.resolved", { sha: b!.compared_with!.slice(0, 7) })} <Count n={resolved.length} />
                          </h3>
                          <div>
                            {resolved.map((r, i) => (
                              <RiskRow key={i} r={r} resolved />
                            ))}
                          </div>
                        </>
                      )}
                    </>,
                  )}
                {zones.length > 0 &&
                  fold(
                    "zonas",
                    t("pull.part.zonas"),
                    <div className={card}>
                      {zones.map((z) => (
                        <ZoneRow key={z.area || "-"} z={z} />
                      ))}
                    </div>,
                  )}
                {(b?.beyond || b?.mixed) &&
                  fold(
                    "demas",
                    t("pull.part.demas"),
                    <>
                      {b.beyond && (
                        <>
                          <h3 className={heading}>{t("pull.beyond")}</h3>
                          <Clamp>
                            <Markdown className={prose} text={b.beyond} />
                          </Clamp>
                        </>
                      )}
                      {b.mixed && (
                        <>
                          <h3 className={heading}>{t("pull.mixed")}</h3>
                          <Clamp>
                            <Markdown className={prose} text={b.mixed} />
                          </Clamp>
                        </>
                      )}
                    </>,
                  )}
              </div>
              <h2 className="mt-8 mb-3 flex items-center gap-2 font-medium text-sm">
                {t("pull.files")} <Count n={p.files_touched.length} />
                <a className={cn(textLink, "ms-auto font-normal text-xs")} {...link(here + "?tab=changes")}>
                  {t("pull.seeChanges")}
                </a>
              </h2>
              <Files files={p.files_touched} />
            </div>
          </div>
          <Side activity={activity} p={p} path={here} repo={repo} />
        </div>
      </div>
    </>
  );
}

// Side is what can be done with the pull request now and its facts: beside the brief, and on a narrow screen what can
// be done goes before it and the facts after.
function Side({ p, repo, path, activity }: { p: PullView; repo: string; path: string; activity?: Activity }) {
  const waiting = p.state === "open" || p.state === "draft";
  const next = p.state === "open" ? t("pull.next.merge") : p.state === "draft" ? t("pull.next.ready") : p.state === "merged" && !p.released_in ? t("pull.next.release") : "";
  const block = "max-lg:mx-8 max-md:mx-4";
  return (
    <aside className="flex flex-col gap-5.5 border-s px-4.5 py-5 max-lg:contents">
      {next && (
        <section className={cn(card, block, "px-3.5 py-3 max-lg:order-first max-lg:mt-4")}>
          <div className="text-muted-foreground text-xs">{t("pull.next")}</div>
          <div className="mt-0.5 font-medium">{next}</div>
          {waiting && (
            <div className="mt-2.5">
              {activity ? (
                <PullActions a={activity} base={p.base} path={path} stacked turn={p.waits_turn} />
              ) : (
                <a className={cn(buttonVariants(), "w-full")} href={p.url} rel="noreferrer" target="_blank">
                  <ExternalLink /> {t("pull.onGitHub")}
                </a>
              )}
            </div>
          )}
        </section>
      )}
      {p.automerge && (
        <div className={cn(block, "max-lg:border-t max-lg:pt-5")}>
          <AutoMergeBlock v={p.automerge} />
        </div>
      )}
      <section className={cn(block, "max-lg:mt-5 max-lg:border-t max-lg:pt-5 max-lg:pb-8")}>
        <h4 className="mb-2 text-muted-foreground text-xs">{t("task.properties")}</h4>
        <dl>
          <Prop label={t("prop.status")}>
            <PullIcon size={14} state={p.state} /> {t(`pull.${p.state}`)}
          </Prop>
          <Prop label={t("prop.repo")}>{repo}</Prop>
          {activity && (
            <Prop label={t("pull.ci")}>
              {activity.checks_forbidden ? <span className="text-muted-foreground">{t("pull.checksForbidden")}</span> : <Checks checks={activity.checks} />}
            </Prop>
          )}
          {activity && (
            <Prop label={t("pull.reviews")}>
              <Reviews reviews={activity.reviews} />
            </Prop>
          )}
          <Prop label={t("prop.author")}>
            <Avatar agent={!!p.task} name={p.author} /> {p.author}
          </Prop>
          <Prop label={t("prop.branch")}>
            <span className="font-mono text-xs">
              {p.head} → {p.base}
            </span>
          </Prop>
          <Prop label={t("prop.created")}>{ago(p.created)}</Prop>
          {p.merged && <Prop label={t("prop.merged")}>{at(p.merged)}</Prop>}
          {p.merged && (
            <Prop label={t("prop.production")}>
              {p.released_in ? (
                <>
                  <Rocket className="size-3.5 shrink-0 text-merged-foreground" /> <span className="font-mono text-xs">{p.released_in}</span>
                </>
              ) : (
                <span className="text-muted-foreground">{t("pull.notReleased")}</span>
              )}
            </Prop>
          )}
          {p.task && (
            <Prop label={t("prop.task")}>
              <a className={textLink} {...link("/tasks/" + p.task)}>
                {p.task}
              </a>
            </Prop>
          )}
          <Prop label={t("prop.brief")}>
            {p.brief_status === "fresh" ? (
              <span className="font-mono text-muted-foreground text-xs">{p.brief?.read_commit.slice(0, 7)}</span>
            ) : (
              <>
                <BriefGlyph status={p.brief_status} /> {t(`pulls.brief.${p.brief_status}`)}
              </>
            )}
          </Prop>
        </dl>
      </section>
    </aside>
  );
}

// AutoMergeBlock says whether kamar merges the pull request of one of its tasks by itself and, when not, what it lacks.
function AutoMergeBlock({ v }: { v: AutoMerge }) {
  const said = (m: AutoMerge["missing"][number]) => {
    if (m.code === "checks" || m.code === "brief") return t(`pull.am.miss.${m.code}.${m.detail}` as Key);
    if (m.code === "size") {
      const [lines, max] = (m.detail || "").split("/");
      return t("pull.am.miss.size", { lines, max });
    }
    return t(`pull.am.miss.${m.code}` as Key, { path: m.detail || "" });
  };
  return (
    <section className="text-xs leading-normal">
      <h4 className="mb-2 text-muted-foreground">{t("pull.am.title")}</h4>
      {v.mode !== "safe" || v.declined ? (
        <p className="text-muted-foreground">{t(v.mode !== "safe" ? "pull.am.off" : "pull.am.declined")}</p>
      ) : v.ready ? (
        <p>
          <GitMerge className="me-1 inline size-3.5 text-success-foreground" /> {t("pull.am.ready")}
        </p>
      ) : (
        <>
          <p>{t("pull.am.missing")}</p>
          <ul className="mt-1.5 list-disc ps-4.5">
            {v.missing.map((m) => (
              <li key={m.code + (m.detail || "")}>{said(m)}</li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}
