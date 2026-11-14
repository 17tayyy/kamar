import { ExternalLink, FileCode2, GitCommitHorizontal, History, ListChecks, Rocket } from "lucide-react";
import type { ReactNode } from "react";
import { useData, type PullLine, type PullView } from "../api";
import { Diffstat } from "../components/Diffstat";
import { Markdown } from "../components/Markdown";
import { AskStrange } from "../components/AskStrange";
import { Avatar } from "../components/People";
import { BriefGlyph, PullIcon, RiskGlyph } from "../components/Status";
import { Topbar } from "../components/Topbar";
import { ago, at } from "../format";
import { t, tn } from "../i18n";
import { link } from "../router";

function Prop({ label, children }: { label: string; children: ReactNode }) {
  return (
    <dl className="prop">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </dl>
  );
}

function Items({ title, items }: { title: string; items?: string[] }) {
  if (!items?.length) return null;
  return (
    <>
      <h3>
        {title} <span className="n">{items.length}</span>
      </h3>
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

function Files({ files }: { files: PullView["files_touched"] }) {
  const groups = (["code", "tests", "generated"] as const).map((g) => ({ g, items: files.filter((f) => fileGroup(f.path) === g) })).filter((x) => x.items.length);
  return (
    <div className="boxed files">
      {groups.map(({ g, items }) => (
        <div key={g}>
          {groups.length > 1 && <div className="sub-head">{t(("pull.files." + g) as any)}</div>}
          {items.map((f) => {
            const i = f.path.lastIndexOf("/");
            return (
              <div className="file" key={f.path}>
                <FileCode2 size={13} className="faint" />
                <span className="path">
                  <span className="dir">{f.path.slice(0, i + 1)}</span>
                  {f.path.slice(i + 1)}
                </span>
                <Diffstat add={f.additions} del={f.deletions} />
              </div>
            );
          })}
        </div>
      ))}
    </div>
  );
}

export function Pull({ owner, name, number }: { owner: string; name: string; number: string }) {
  const { data: p, error } = useData<PullView>(`/pulls/${owner}/${name}/${number}`);
  const { data: open } = useData<PullLine[]>(p?.overlaps_with?.length ? "/pulls?state=open&limit=200" : null);
  const repo = `${owner}/${name}`;
  const crumbs = [{ to: "/pulls", label: t("nav.pulls") }, `${repo}#${number}`];
  if (error)
    return (
      <>
        <Topbar crumbs={crumbs} back="/pulls" />
        <div className="error" style={{ margin: 18 }}>{t("common.error", { why: error })}</div>
      </>
    );
  if (!p) return <Topbar crumbs={crumbs} back="/pulls" />;
  const b = p.brief && !p.brief.error ? p.brief : undefined;
  const risks = [...(b?.risks || [])].sort((x, y) => (order[x.level] ?? 3) - (order[y.level] ?? 3));
  const top = risks[0]?.level;
  const adds = p.files_touched.reduce((n, f) => n + f.additions, 0);
  const dels = p.files_touched.reduce((n, f) => n + f.deletions, 0);
  const waiting = p.state === "open" || p.state === "draft";
  const next = p.state === "open" ? t("pull.next.merge") : p.state === "draft" ? t("pull.next.ready") : p.state === "merged" && !p.released_in ? t("pull.next.release") : "";
  return (
    <>
      <Topbar crumbs={crumbs} back="/pulls">
        <AskStrange items={[{ kind: "pull", ref: `${repo}#${number}`, title: p.title }]} />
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
              {!b ? (
                <div className="verdict">
                  <div className="lead faint" style={{ fontWeight: 500 }}>
                    {p.brief?.error || t("pull.noBrief")}
                  </div>
                </div>
              ) : (
                <div className="verdict">
                  <div className="lead">
                    <Markdown text={b.summary} />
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
                </div>
              )}
              {b && (
                <>
                  <h3>{t("pull.why")}</h3>
                  <Markdown text={b.why} />
                  <Items title={t("pull.check")} items={b.check} />
                  {risks.length > 0 && (
                    <>
                      <h3>
                        {t("pull.risks")} <span className="n">{risks.length}</span>
                      </h3>
                      {risks.map((r, i) => (
                        <div className="risk" key={i}>
                          <span className="level">
                            <RiskGlyph level={r.level} /> {t(("risk." + r.level) as any)}
                          </span>
                          <Markdown text={r.what} />
                        </div>
                      ))}
                    </>
                  )}
                  <Items title={t("pull.decisions")} items={b.decisions} />
                  {b.beyond && (
                    <>
                      <h3>{t("pull.beyond")}</h3>
                      <Markdown text={b.beyond} />
                    </>
                  )}
                  {b.mixed && (
                    <>
                      <h3>{t("pull.mixed")}</h3>
                      <Markdown text={b.mixed} />
                    </>
                  )}
                  {b.changes && b.changes.length > 0 && (
                    <>
                      <h3>{t("pull.changes")}</h3>
                      <ul>
                        {b.changes.map((c, i) => (
                          <li key={i}>
                            <Markdown text={`**${c.area}**: ${c.what}`} />
                          </li>
                        ))}
                      </ul>
                    </>
                  )}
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
              <div className="block-title">
                {t("pull.files")} <span className="n">{p.files_touched.length}</span>
              </div>
              <Files files={p.files_touched} />
            </div>
          </div>
          <aside className="props">
            {next && (
              <div className="block next">
                <div className="label">{t("pull.next")}</div>
                <div className="what">{next}</div>
                {waiting && (
                  <a className="btn primary" href={p.url} target="_blank" rel="noreferrer">
                    <ExternalLink size={13} /> {t("pull.onGitHub")}
                  </a>
                )}
              </div>
            )}
            <div className="block">
              <h4>{t("task.properties")}</h4>
              <Prop label={t("prop.status")}>
                <PullIcon state={p.state} size={14} /> <span className="strong">{t(("pull." + p.state) as any)}</span>
              </Prop>
              <Prop label={t("prop.repo")}>{repo}</Prop>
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
                {p.brief_status === "fresh" ? <span className="mono faint">{p.brief?.read_commit.slice(0, 7)}</span> : <><BriefGlyph status={p.brief_status} /> {t(("pulls.brief." + p.brief_status) as any)}</>}
              </Prop>
            </div>
          </aside>
        </div>
      </div>
    </>
  );
}
