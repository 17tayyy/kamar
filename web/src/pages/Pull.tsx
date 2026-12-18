import {
  MessageSquare,
  ChevronRight,
  CircleCheck,
  ExternalLink,
  FileCode2,
  GitCommitHorizontal,
  GitMerge,
  GitCompareArrows,
  Hand,
  History,
  ListChecks,
  LoaderCircle,
  Rocket,
  Sparkles,
  TriangleAlert,
} from "lucide-react";
import { useState, type ReactNode } from "react";
import { api, drafted, useData, type AutoMerge, type PullLine, type PullQuestions, type PullView, type Risk } from "../api";
import { Diffstat } from "../components/Diffstat";
import { Markdown } from "../components/Markdown";
import { Avatar } from "../components/People";
import { BriefGlyph, PullIcon, RiskGlyph } from "../components/Status";
import { Topbar } from "../components/Topbar";
import { ago, at } from "../format";
import { t, tn, type Key } from "../i18n";
import { link, navigate, query } from "../router";
import { Changes } from "../components/Changes";
import { Checks, Conversation, PullActions, Reviews, type Activity } from "../components/PullActivity";
import { toast } from "../components/Toast";
import { PullDecisions } from "../components/PullDecision";
import { Clamp, Fold, useFolds, words } from "../components/Fold";
import { briefOf, pullLines, pullOpens, pullParts, told as toldOf, type PullPart } from "../fold";

function Prop({ label, children }: { label: string; children: ReactNode }) {
  return (
    <dl className="prop">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </dl>
  );
}

function Items({ title, items }: { title?: string; items?: string[] }) {
  if (!items?.length) return null;
  return (
    <>
      {title && (
        <h3>
          {title} <span className="n">{items.length}</span>
        </h3>
      )}
      <ul>
        {items.map((c, i) => (
          <li key={i}>
            <Markdown text={c} />
          </li>
        ))}
      </ul>
    </>
  );
}

const order = { high: 0, medium: 1, low: 2 } as Record<string, number>;

function fileGroup(path: string): "code" | "tests" | "generated" {
  if (/(^|\/)(go\.sum|package-lock\.json|pnpm-lock\.yaml|yarn\.lock|Cargo\.lock)$|(^|\/)(dist|vendor|node_modules)\//.test(path)) return "generated";
  if (/(_test\.go|\.test\.[jt]sx?|\.spec\.[jt]sx?)$|(^|\/)(tests?|__tests__)\//.test(path)) return "tests";
  return "code";
}

type Touched = PullView["files_touched"][number];

function File({ f }: { f: Touched | { path: string } }) {
  const i = f.path.lastIndexOf("/");
  return (
    <div className="file">
      <FileCode2 size={13} className="faint" />
      <span className="path">
        <span className="dir">{f.path.slice(0, i + 1)}</span>
        {f.path.slice(i + 1)}
      </span>
      {"additions" in f && <Diffstat add={f.additions} del={f.deletions} />}
    </div>
  );
}

function Files({ files }: { files: Touched[] }) {
  const groups = (["code", "tests", "generated"] as const).map((g) => ({ g, items: files.filter((f) => fileGroup(f.path) === g) })).filter((x) => x.items.length);
  return (
    <div className="boxed files">
      {groups.map(({ g, items }) => (
        <div key={g}>
          {groups.length > 1 && <div className="sub-head">{t(("pull.files." + g) as any)}</div>}
          {items.map((f) => (
            <File f={f} key={f.path} />
          ))}
        </div>
      ))}
    </div>
  );
}

const byLevel = (x: Risk, y: Risk) => (order[x.level] ?? 3) - (order[y.level] ?? 3);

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

function plain(md: string) {
  return md.replace(/\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/[*_`]/g, "");
}

function RiskRow({ r }: { r: Risk }) {
  return (
    <div className="risk">
      <span className="level">
        <RiskGlyph level={r.level} /> {t(("risk." + r.level) as any)}
      </span>
      <Markdown text={r.what} />
      {r.new && <span className="tag tint blue new">{t("pull.new")}</span>}
    </div>
  );
}

function ZoneRow({ z }: { z: Zone }) {
  const [open, setOpen] = useState(z.risks.length > 0);
  const top = z.risks[0]?.level;
  return (
    <div className={"zone" + (open ? " open" : "")}>
      <button className="zone-head" onClick={() => setOpen(!open)} aria-expanded={open}>
        <ChevronRight size={13} className="chev" />
        <span className="zone-name">{z.area || t("pull.whole")}</span>
        {!open && z.what && <span className="zone-what">{plain(z.what)}</span>}
        <span className="zone-meta">
          {z.risks.some((r) => r.new) && <span className="tag tint blue new">{t("pull.new")}</span>}
          {top ? <RiskGlyph level={top} count={z.risks.length} title={tn("pull.zoneRisks", z.risks.length)} /> : <span className="faint">{t("pull.noRisks")}</span>}
          {z.adds + z.dels > 0 && <Diffstat add={z.adds} del={z.dels} bar={false} />}
        </span>
      </button>
      {open && (
        <div className="zone-body">
          {z.what && <Markdown text={z.what} />}
          {z.risks.length > 0 && (
            <div className="zone-risks">
              {z.risks.map((r, i) => (
                <RiskRow r={r} key={i} />
              ))}
            </div>
          )}
          {z.files.length > 0 && (
            <div className="files zone-files">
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
  const [busy, setBusy] = useState(false);
  if (p.brief_asked)
    return (
      <div className="ask-brief">
        <LoaderCircle size={14} className="spin" /> <span>{t("pull.briefing")}</span>
      </div>
    );
  async function ask() {
    setBusy(true);
    try {
      await api(path + "/brief", {});
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="ask-brief">
      <Hand size={14} />
      <span className="why">{t(stale ? "pull.askStale" : "pull.askWhy")}</span>
      <button className="btn" disabled={busy} onClick={ask}>
        <Sparkles size={13} /> {t(stale ? "pull.askAgain" : "pull.askNow")}
      </button>
    </div>
  );
}

export function Pull({ owner, name, number }: { owner: string; name: string; number: string }) {
  const { data: p, error } = useData<PullView>(`/pulls/${owner}/${name}/${number}`);
  const { data: open } = useData<PullLine[]>(p?.overlaps_with?.length ? "/pulls?state=open&limit=200" : null);
  const { data: activity, error: activityError } = useData<Activity>(p ? `/pulls/${owner}/${name}/${number}/activity` : null);
  const { data: decided } = useData<PullQuestions>(p ? `/pulls/${owner}/${name}/${number}/decisions` : null);
  const repo = `${owner}/${name}`;
  const here = `/pulls/${owner}/${name}/${number}`;
  const part = query("part") as PullPart;
  const folds = useFolds<PullPart>("pull", here, p ? pullOpens(p, decided) : undefined, query("tab") === "" && pullParts.includes(part) ? part : undefined);
  const crumbs = [{ to: "/pulls", label: t("pulls.title") }, `${repo}#${number}`];
  if (error)
    return (
      <>
        <Topbar crumbs={crumbs} back="/pulls" />
        <div className="error" style={{ margin: 18 }}>
          {t("common.error", { why: error })}
        </div>
      </>
    );
  if (!p) return <Topbar crumbs={crumbs} back="/pulls" />;
  const b = briefOf(p);
  const risks = [...(b?.risks || [])].sort(byLevel);
  const top = risks[0]?.level;
  const zones = b ? zonesOf(b, p.files_touched) : [];
  const fresh = risks.filter((r) => r.new).length;
  const resolved = b?.resolved || [];
  const told = toldOf(b, decided);
  const adds = p.files_touched.reduce((n, f) => n + f.additions, 0);
  const dels = p.files_touched.reduce((n, f) => n + f.deletions, 0);
  const waiting = p.state === "open" || p.state === "draft";
  const next = p.state === "open" ? t("pull.next.merge") : p.state === "draft" ? t("pull.next.ready") : p.state === "merged" && !p.released_in ? t("pull.next.release") : "";
  const tab = query("tab") === "changes" ? "changes" : query("tab") === "conversation" ? "conversation" : "brief";
  const said = activity ? activity.comments.length + activity.line_comments.length + activity.reviews.filter((r) => r.body).length : 0;
  const lines = pullLines(p, decided, words);
  const fold = (id: PullPart, title: string, body: ReactNode) => (
    <Fold id={id} title={title} line={lines[id]} open={folds.open(id)} onToggle={() => folds.toggle(id)}>
      {body}
    </Fold>
  );
  const tabs = (
    <div className="seg" role="tablist">
      <button className={tab === "brief" ? "on" : ""} onClick={() => navigate(here, true)}>
        <Sparkles size={13} /> {t("pull.tabBrief")}
      </button>
      <button className={tab === "conversation" ? "on" : ""} onClick={() => navigate(here + "?tab=conversation", true)}>
        <MessageSquare size={13} /> {t("pull.tabConversation")} {said > 0 && <span className="n">{said}</span>}
      </button>
      <button className={tab === "changes" ? "on" : ""} onClick={() => navigate(here + "?tab=changes", true)}>
        <GitCompareArrows size={13} /> {t("pull.tabChanges")} <span className="n">{p.files_touched.length}</span>
      </button>
    </div>
  );
  if (tab === "changes")
    return (
      <>
        <Topbar crumbs={crumbs} back="/pulls">
          {tabs}
          <a className="btn" href={p.url} target="_blank" rel="noreferrer">
            <ExternalLink size={13} /> GitHub
          </a>
        </Topbar>
        <Changes repo={repo} number={number} head={p.head_sha} url={p.url} />
      </>
    );
  if (tab === "conversation")
    return (
      <>
        <Topbar crumbs={crumbs} back="/pulls">
          {tabs}
          <a className="btn" href={p.url} target="_blank" rel="noreferrer">
            <ExternalLink size={13} /> GitHub
          </a>
        </Topbar>
        <div className="scroll">
          <div className="pa-page">
            <h1>{p.title}</h1>
            {activity ? (
              <Conversation path={here} a={activity} url={p.url} />
            ) : activityError ? (
              <div className="error">{t("common.error", { why: activityError })}</div>
            ) : (
              <p className="faint">{t("common.loading")}</p>
            )}
          </div>
        </div>
      </>
    );
  return (
    <>
      <Topbar crumbs={crumbs} back="/pulls">
        {tabs}
        <a className="btn" href={p.url} target="_blank" rel="noreferrer">
          <ExternalLink size={13} /> GitHub
        </a>
      </Topbar>
      <div className="scroll">
        <div className="detail">
          <div className="detail-main">
            <div className="inner brief">
              <h1>{p.title}</h1>
              {p.brief_status === "stale" && b && (
                <div className="banner">
                  <History size={14} /> {t("pull.staleBanner", { sha: b.read_commit.slice(0, 7) })}
                </div>
              )}
              {(p.brief_status === "ask" || p.brief_asked || p.brief_status === "failed") && <AskBrief p={p} path={`/pulls/${owner}/${name}/${number}`} stale={!!b} />}
              {p.brief_status === "failed" && b && (
                <div className="banner">
                  <TriangleAlert size={14} /> {t("pull.failedBanner", { why: p.brief?.error || "", sha: b.read_commit.slice(0, 7) })}
                </div>
              )}
              {!b ? (
                p.brief_status !== "ask" &&
                !p.brief_asked && (
                  <div className="verdict">
                    <div className="lead faint" style={{ fontWeight: 500 }}>
                      {p.brief?.error || t("pull.noBrief")}
                    </div>
                  </div>
                )
              ) : (
                <div className="verdict">
                  <div className="lead">
                    <Clamp lines={5}>
                      <Markdown text={b.summary} />
                    </Clamp>
                  </div>
                  <div className="meta">
                    {top && (
                      <span>
                        <RiskGlyph level={top} /> {t(("risk." + top) as any)}
                      </span>
                    )}
                    {b.check && b.check.length > 0 && (
                      <span>
                        <ListChecks size={13} /> {tn("pull.toCheck", b.check.length)}
                      </span>
                    )}
                    <span>
                      <GitCommitHorizontal size={13} /> {t("pull.covers", { sha: b.read_commit.slice(0, 7) })}
                    </span>
                    <span>
                      <Diffstat add={adds} del={dels} bar={false} />
                    </span>
                  </div>
                  {b.compared_with && (
                    <div className="since">
                      <div className="since-head">
                        <GitCompareArrows size={13} /> {t("pull.since", { sha: b.compared_with.slice(0, 7) })}
                      </div>
                      {b.since && (
                        <Clamp lines={4}>
                          <Markdown text={b.since} />
                        </Clamp>
                      )}
                      <div className="since-counts">
                        {fresh > 0 && <span className="tag tint blue">{tn("pull.newRisks", fresh)}</span>}
                        {resolved.length > 0 && (
                          <span className="tag tint green">
                            <CircleCheck size={12} /> {tn("pull.resolvedCount", resolved.length)}
                          </span>
                        )}
                        {fresh === 0 && resolved.length === 0 && <span className="faint">{t("pull.sameRisks")}</span>}
                      </div>
                    </div>
                  )}
                </div>
              )}
              {b && (
                <>
                  <h3>{t("pull.why")}</h3>
                  <Clamp lines={4}>
                    <Markdown text={b.why} />
                  </Clamp>
                </>
              )}
              {p.overlaps_with && p.overlaps_with.length > 0 && (
                <>
                  <div className="block-title">
                    {t("pull.overlapsTitle")} <span className="n">{p.overlaps_with.length}</span>
                  </div>
                  {p.overlaps_with.map((n) => {
                    const other = open?.find((x) => x.pull === `${repo}#${n}`);
                    return (
                      <a className="overlap" key={n} {...link(`/pulls/${repo}/${n}`)}>
                        <PullIcon state={other?.state || "open"} size={14} />
                        <span className="faint num">#{n}</span>
                        <span style={{ flex: 1, minWidth: 0, fontWeight: 510 }}>{other?.title || ""}</span>
                        {other && <Avatar name={other.author} agent={!!other.task} />}
                      </a>
                    );
                  })}
                  <p className="faint" style={{ fontSize: 12, marginTop: 8 }}>
                    {t("pull.overlapsHint")}
                  </p>
                </>
              )}
              <div className="fd-list">
                {(!!decided?.questions.length || told.length > 0) &&
                  fold(
                    "decisiones",
                    t("pull.part.decisiones"),
                    <>
                      {decided && decided.questions.length > 0 && (
                        <>
                          <h3>
                            {t(decided.questions.some((q) => !q.answer || q.answer.choice === "talk" || drafted(q.answer)) ? "pd.title" : "pd.titleDone")}{" "}
                            <span className="n">{decided.questions.length}</span>
                          </h3>
                          <PullDecisions pq={decided} />
                        </>
                      )}
                      <Items title={t("pull.decisions")} items={told} />
                    </>,
                  )}
                {!!b?.check?.length && fold("mirar", t("pull.check"), <Items items={b.check} />)}
                {(risks.length > 0 || (resolved.length > 0 && !!b?.compared_with)) &&
                  fold(
                    "riesgos",
                    t("pull.part.riesgos"),
                    <>
                      {risks.length > 0 && (
                        <div className="zone-risks">
                          {risks.map((r, i) => (
                            <RiskRow r={r} key={i} />
                          ))}
                        </div>
                      )}
                      {resolved.length > 0 && b?.compared_with && (
                        <>
                          <h3>
                            {t("pull.resolved", { sha: b.compared_with.slice(0, 7) })} <span className="n">{resolved.length}</span>
                          </h3>
                          {resolved.map((r, i) => (
                            <div className="risk resolved" key={i}>
                              <span className="level">
                                <RiskGlyph level={r.level} /> {t(("risk." + r.level) as any)}
                              </span>
                              <div className="what">
                                <Markdown text={r.what} />
                                {r.how && (
                                  <div className="how">
                                    <CircleCheck size={13} />
                                    <Markdown text={r.how} />
                                  </div>
                                )}
                              </div>
                            </div>
                          ))}
                        </>
                      )}
                    </>,
                  )}
                {zones.length > 0 &&
                  fold(
                    "zonas",
                    t("pull.part.zonas"),
                    <div className="zones">
                      {zones.map((z) => (
                        <ZoneRow z={z} key={z.area || "-"} />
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
                          <h3>{t("pull.beyond")}</h3>
                          <Clamp>
                            <Markdown text={b.beyond} />
                          </Clamp>
                        </>
                      )}
                      {b.mixed && (
                        <>
                          <h3>{t("pull.mixed")}</h3>
                          <Clamp>
                            <Markdown text={b.mixed} />
                          </Clamp>
                        </>
                      )}
                    </>,
                  )}
              </div>
              <div className="block-title">
                {t("pull.files")} <span className="n">{p.files_touched.length}</span>
                <a className="link block-link" {...link(here + "?tab=changes")}>
                  {t("pull.seeChanges")}
                </a>
              </div>
              <Files files={p.files_touched} />
            </div>
          </div>
          <aside className="props">
            {next && (
              <div className="block next">
                <div className="label">{t("pull.next")}</div>
                <div className="what">{next}</div>
                {waiting && activity && <PullActions path={here} a={activity} base={p.base} />}
                {waiting && !activity && (
                  <a className="btn primary" href={p.url} target="_blank" rel="noreferrer">
                    <ExternalLink size={13} /> {t("pull.onGitHub")}
                  </a>
                )}
              </div>
            )}
            {p.automerge && <AutoMergeBlock v={p.automerge} />}
            <div className="block">
              <h4>{t("task.properties")}</h4>
              <Prop label={t("prop.status")}>
                <PullIcon state={p.state} size={14} /> <span className="strong">{t(("pull." + p.state) as any)}</span>
              </Prop>
              <Prop label={t("prop.repo")}>{repo}</Prop>
              {activity && (
                <Prop label={t("pull.ci")}>{activity.checks_forbidden ? <span className="faint">{t("pull.checksForbidden")}</span> : <Checks checks={activity.checks} />}</Prop>
              )}
              {activity && (
                <Prop label={t("pull.reviews")}>
                  <Reviews reviews={activity.reviews} />
                </Prop>
              )}
              <Prop label={t("prop.author")}>
                <Avatar name={p.author} agent={!!p.task} /> <span className="strong">{p.author}</span>
              </Prop>
              <Prop label={t("prop.branch")}>
                <span className="mono">
                  {p.head} → {p.base}
                </span>
              </Prop>
              <Prop label={t("prop.created")}>{ago(p.created)}</Prop>
              {p.merged && <Prop label={t("prop.merged")}>{at(p.merged)}</Prop>}
              {p.merged && (
                <Prop label={t("prop.production")}>
                  {p.released_in ? (
                    <span className="inline">
                      <Rocket size={13} color="var(--purple)" /> <span className="mono strong">{p.released_in}</span>
                    </span>
                  ) : (
                    <span className="faint">{t("pull.notReleased")}</span>
                  )}
                </Prop>
              )}
              {p.task && (
                <Prop label={t("prop.task")}>
                  <a className="link" {...link("/tasks/" + p.task)}>
                    {p.task}
                  </a>
                </Prop>
              )}
              <Prop label={t("prop.brief")}>
                {p.brief_status === "fresh" ? (
                  <span className="mono faint">{p.brief?.read_commit.slice(0, 7)}</span>
                ) : (
                  <>
                    <BriefGlyph status={p.brief_status} /> {t(("pulls.brief." + p.brief_status) as any)}
                  </>
                )}
              </Prop>
            </div>
          </aside>
        </div>
      </div>
    </>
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
    <div className="block automerge">
      <h4>{t("pull.am.title")}</h4>
      {v.mode !== "safe" ? (
        <p className="faint">{t("pull.am.off")}</p>
      ) : v.declined ? (
        <p className="faint">{t("pull.am.declined")}</p>
      ) : v.ready ? (
        <p className="am-ready">
          <GitMerge size={13} color="var(--green)" /> {t("pull.am.ready")}
        </p>
      ) : (
        <>
          <p>{t("pull.am.missing")}</p>
          <ul className="am-missing">
            {v.missing.map((m) => (
              <li key={m.code + (m.detail || "")}>{said(m)}</li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}
