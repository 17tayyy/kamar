import { ExternalLink, Rocket } from "lucide-react";
import type { ReactNode } from "react";
import { useData, type PullView } from "../api";
import { Markdown } from "../components/Markdown";
import { BriefLabel, Label, PullIcon, RiskLabel } from "../components/Status";
import { Topbar } from "../components/Topbar";
import { at } from "../format";
import { t } from "../i18n";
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
      <h3>{title}</h3>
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

export function Pull({ owner, name, number }: { owner: string; name: string; number: string }) {
  const { data: p, error } = useData<PullView>(`/pulls/${owner}/${name}/${number}`);
  const crumbs = [{ to: "/pulls", label: t("nav.pulls") }, `${owner}/${name}#${number}`];
  if (error)
    return (
      <>
        <Topbar crumbs={crumbs} back="/pulls" />
        <div className="error" style={{ margin: 18 }}>{t("common.error", { why: error })}</div>
      </>
    );
  if (!p) return <Topbar crumbs={crumbs} back="/pulls" />;
  const b = p.brief && !p.brief.error ? p.brief : undefined;
  return (
    <>
      <Topbar crumbs={crumbs} back="/pulls">
        <a className="btn" href={p.url} target="_blank" rel="noreferrer">
          <ExternalLink size={13} /> GitHub
        </a>
      </Topbar>
      <div className="scroll">
        <div className="detail">
          <div className="detail-main">
            <div className="inner brief">
              <h1>{p.title}</h1>
              {!b ? (
                <p className="muted">{p.brief?.error || t("pull.noBrief")}</p>
              ) : (
                <>
                  <div className="description">
                    <Markdown text={b.summary} />
                  </div>
                  <h3>{t("pull.why")}</h3>
                  <Markdown text={b.why} />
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
                  {b.risks && b.risks.length > 0 && (
                    <>
                      <h3>{t("pull.risks")}</h3>
                      {b.risks.map((r, i) => (
                        <div className="risk" key={i}>
                          <RiskLabel level={r.level} />
                          <Markdown text={r.what} />
                        </div>
                      ))}
                    </>
                  )}
                  <Items title={t("pull.check")} items={b.check} />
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
                </>
              )}
              <div className="block-title">
                {t("pull.files")} <span className="n">{p.files_touched.length}</span>
              </div>
              <div className="boxed">
                {p.files_touched.map((f) => (
                  <div className="file" key={f.path}>
                    <span className="path">{f.path}</span>
                    <span className="add">+{f.additions}</span>
                    <span className="del">−{f.deletions}</span>
                  </div>
                ))}
              </div>
            </div>
          </div>
          <aside className="props">
            <h4>{t("task.properties")}</h4>
            <Prop label={t("prop.status")}>
              <PullIcon state={p.state} size={14} /> {t(("pull." + p.state) as any)}
            </Prop>
            <Prop label={t("prop.repo")}>{`${owner}/${name}`}</Prop>
            <Prop label={t("prop.author")}>{p.author}</Prop>
            <Prop label={t("prop.branch")}>
              <span className="mono" style={{ fontSize: 11.5 }}>
                {p.head} → {p.base}
              </span>
            </Prop>
            <Prop label={t("prop.created")}>{at(p.created)}</Prop>
            {p.merged && <Prop label={t("prop.merged")}>{at(p.merged)}</Prop>}
            {p.merged && (
              <Prop label={t("prop.production")}>
                {p.released_in ? (
                  <span className="inline">
                    <Rocket size={13} color="var(--purple)" /> <span className="mono">{p.released_in}</span>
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
            <Prop label={t("prop.brief")}>{p.brief_status === "fresh" ? <span className="faint mono">{p.brief?.read_commit.slice(0, 7)}</span> : <BriefLabel status={p.brief_status} />}</Prop>
            {p.overlaps_with?.length ? (
              <Prop label={t("prop.overlaps")}>
                <Label color="orange">#{p.overlaps_with.join(", #")}</Label>
              </Prop>
            ) : null}
          </aside>
        </div>
      </div>
    </>
  );
}
