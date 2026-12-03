import { ExternalLink, Link2, Rocket } from "lucide-react";
import { useState } from "react";
import { useData, type NextRelease, type PullLine, type Release, type Status } from "../api";
import { Select } from "../components/Select";
import { More } from "../components/More";
import { Empty } from "../components/Empty";
import { Skeleton } from "../components/Skeleton";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { locale, t, tn } from "../i18n";
import { scoped, useProject } from "../project";
import { link, navigate } from "../router";
import { contextMenu } from "../components/ContextMenu";
import { copyLink } from "../components/Menu";
import { toast } from "../components/Toast";
import { releasePath } from "./Release";
import { actorName, nextPath, onMergeLine } from "./NextRelease";
import { ReleaseRepos, releaseRepos } from "./ReleasesNav";

// ReleaseItems are what a release can do, on a right click on it.
function ReleaseItems({ r, close }: { r: Release; close: () => void }) {
  const page = releasePath(r.repo, r.name);
  return (
    <>
      <button
        role="menuitem"
        onClick={() => {
          close();
          navigate(page);
        }}
      >
        <ExternalLink size={13} /> {t("ctx.open")}
      </button>
      {r.repo.includes("/") && (
        <a role="menuitem" className="menu-link" href={`https://github.com/${r.repo}/releases/tag/${encodeURIComponent(r.name)}`} target="_blank" rel="noreferrer" onClick={close}>
          <ExternalLink size={13} /> {t("ctx.onGitHub")}
        </a>
      )}
      <div className="menu-sep" />
      <button
        role="menuitem"
        onClick={() => {
          close();
          copyLink(page, () => toast(t("common.linkCopied")));
        }}
      >
        <Link2 size={13} /> {t("common.copyLink")}
      </button>
    </>
  );
}

const day = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" });
const hour = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" });

// Releases is what reached production as a timeline, newest first: where each repository stands now, then what
// merged since its latest release and still waits for the next, a gap only kamar sees, then each release.
export function Releases() {
  const project = useProject();
  const [limit, setLimit] = useState(60);
  const [repo, setRepo] = useState("");
  const { data, error } = useData<Release[]>(scoped(`/releases?limit=${limit}&repo=${encodeURIComponent(repo)}`, project));
  const { data: all } = useData<Release[]>(scoped("/releases?limit=200", project));
  const repos = [...new Set((all || []).map((r) => r.repo))].sort();
  const { data: merged } = useData<PullLine[]>(scoped("/pulls?state=merged&limit=200", project));
  const released = new Set((data || []).flatMap((r) => r.pulls.map((p) => `${r.repo}#${p.number}`)));
  const latest = new Map<string, Release>();
  for (const r of data || []) if (!latest.has(r.repo)) latest.set(r.repo, r);
  const { data: status } = useData<Status>(scoped("/status", project));
  const onMerge = new Set((status?.repos || []).filter((r) => r.on_merge).map((r) => r.repo));
  const waiting = (merged || []).filter((p) => {
    const repo = p.pull.split("#")[0];
    const last = latest.get(repo);
    return last && !onMerge.has(repo) && !released.has(p.pull) && new Date(p.merged || 0).getTime() > new Date(last.at).getTime();
  });
  const followed = (status?.repos || []).map((r) => r.repo).filter((r) => r.includes("/") && (!repo || r === repo));
  const nextRepos = [...new Set([...latest.keys(), ...followed])];
  const pending = nextRepos.map((repo) => ({
    repo,
    pulls: waiting.filter((p) => p.pull.startsWith(repo + "#")),
    holder: status?.releases_held?.find((h) => h.repo === repo)?.holder,
  }));
  const many = nextRepos.length > 1;
  return (
    <>
      <Topbar crumbs={[t("nav.releases")]}>
        {repos.length > 1 && (
          <Select
            value={repo}
            onChange={setRepo}
            label={t("prop.repo")}
            align="right"
            options={[{ value: "", label: t("pulls.allRepos") }, ...repos.map((r) => ({ value: r, label: r }))]}
          />
        )}
      </Topbar>
      <div className="scroll">
        {error && (
          <div className="error" style={{ margin: 14 }}>
            {t("common.error", { why: error })}
          </div>
        )}
        {!data && !error && <Skeleton />}
        {data?.length === 0 && pending.length === 0 && <Empty kind="shipped" title={t("releases.empty")} desc={t("releases.none")} />}
        {data && (data.length > 0 || pending.length > 0) && (
          <div className="timeline">
            {releaseRepos(status).length > 0 && (
              <div className="rn rn-phone mobile-only">
                <div className="side-label">{t("relnav.byRepo")}</div>
                <ReleaseRepos repos={releaseRepos(status)} />
              </div>
            )}
            {latest.size > 0 && (
              <div className="prod-now">
                {[...latest.values()].map((r) => (
                  <a className="prod-repo" key={r.repo} {...link(releasePath(r.repo, r.name))}>
                    <span className="faint prod-repo-name">{r.repo}</span>
                    <span className="prod-release">
                      <Rocket size={14} color="var(--purple)" />
                      <b className="mono">{r.name}</b>
                    </span>
                    <span className="faint">
                      {t("releases.inProduction")} {ago(r.at)}
                    </span>
                  </a>
                ))}
              </div>
            )}
            {pending.length > 0 && (
              <div className="tl-item">
                <div className="tl-when">{t("releases.next")}</div>
                <div className="tl-node pending" />
                <div className="tl-card pending">
                  <div className="tl-head">
                    <span style={{ fontWeight: 590 }}>{t("releases.pending")}</span>
                    <span className="faint tl-count">{tn("releases.pullsN", waiting.length)}</span>
                  </div>
                  {pending.map((g) => (
                    <div key={g.repo}>
                      <a className="tl-repo faint" {...link(nextPath(g.repo))}>
                        {many && g.repo + " · "}
                        {onMerge.has(g.repo) ? (
                          <OnMergeState repo={g.repo} />
                        ) : (
                          <>
                            {g.holder && t("next.heldBy", { who: actorName(g.holder.by, g.holder.you) }) + " · "}
                            {t("next.open")} ›
                          </>
                        )}
                      </a>
                      {g.pulls.map((p) => (
                        <a className="tl-pull" key={p.pull} {...link("/pulls/" + p.pull.replace("#", "/"))}>
                          <span className="faint num">#{p.pull.split("#")[1]}</span> <span className="tl-title">{p.title}</span>
                          {p.brief?.why && <div className="why">{p.brief.why}</div>}
                        </a>
                      ))}
                    </div>
                  ))}
                </div>
              </div>
            )}
            {data.map((r) => (
              <div className="tl-item" key={r.repo + r.name}>
                <div className="tl-when">
                  {day.format(new Date(r.at))}
                  <div style={{ fontSize: 11.5 }}>{hour.format(new Date(r.at))}</div>
                </div>
                <div className={"tl-node" + (latest.get(r.repo) === r ? " current" : "")} />
                <div className="tl-card">
                  <a className="tl-head linked" {...link(releasePath(r.repo, r.name))} {...contextMenu((close) => <ReleaseItems r={r} close={close} />)}>
                    <span className="name">{r.name}</span>
                    {many && <span className="faint">{r.repo}</span>}
                    <span className="faint tl-date">{day.format(new Date(r.at))}</span>
                    <span className="tl-count tl-open">
                      {tn("releases.pullsN", r.pulls.length)} · {t("release.open")} ›
                    </span>
                  </a>
                  {r.pulls.length === 0 && <div className="tl-pull faint">{t("releases.noPulls")}</div>}
                  {r.pulls.map((p) => (
                    <a className="tl-pull" key={p.number} {...link(`/pulls/${r.repo}/${p.number}`)}>
                      <span className="faint num">#{p.number}</span> <span className="tl-title">{p.title}</span> <span className="faint">· {p.author}</span>
                      {(p.why || p.summary) && <div className="why">{p.why || p.summary}</div>}
                    </a>
                  ))}
                </div>
              </div>
            ))}
            <More more={(data?.length || 0) >= limit} loading={false} onMore={() => setLimit(limit + 60)} />
          </div>
        )}
      </div>
    </>
  );
}

// OnMergeState says what runs of a repository that ships on each merge, which has no next release.
function OnMergeState({ repo }: { repo: string }) {
  const { data } = useData<NextRelease>("/next/" + repo);
  return <>{data ? onMergeLine(data) : "…"}</>;
}
