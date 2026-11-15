import { Rocket } from "lucide-react";
import { useData, type PullLine, type Release } from "../api";
import { Empty } from "../components/Empty";
import { Skeleton } from "../components/Skeleton";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { locale, t, tn } from "../i18n";
import { scoped, useProject } from "../project";
import { link } from "../router";

const day = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" });
const hour = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" });

// Releases is what reached production as a timeline, newest first, after what merged and still waits for a
// release: a gap only kamar sees.
export function Releases() {
  const project = useProject();
  const { data, error } = useData<Release[]>(scoped("/releases?limit=60", project));
  const { data: merged } = useData<PullLine[]>(scoped("/pulls?state=merged&limit=200", project));
  const released = new Set((data || []).flatMap((r) => r.pulls.map((n) => `${r.repo}#${n}`)));
  const latest = new Map<string, Release>();
  for (const r of data || []) if (!latest.has(r.repo)) latest.set(r.repo, r);
  const oldest = new Map<string, number>();
  for (const r of data || []) oldest.set(r.repo, Math.min(oldest.get(r.repo) ?? Infinity, new Date(r.at).getTime()));
  const pending = (merged || []).filter((p) => {
    const repo = p.pull.split("#")[0];
    return latest.has(repo) && !released.has(p.pull) && new Date(p.merged || 0).getTime() > (oldest.get(repo) || 0);
  });
  return (
    <>
      <Topbar crumbs={[t("nav.releases")]} back="/pulls" />
      <div className="scroll">
        {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
        {!data && !error && <Skeleton />}
        {data?.length === 0 && <Empty kind="shipped" title={t("releases.empty")} desc={t("releases.none")} />}
        {data && data.length > 0 && (
          <div className="timeline">
            <div className="now-strip">
              {[...latest.values()].map((r) => (
                <span className="chip" key={r.repo}>
                  <Rocket size={14} color="var(--purple)" />
                  {t("releases.inProduction")} <b className="mono" style={{ fontSize: 12.5 }}>{r.name}</b> · {r.repo} · {ago(r.at)}
                </span>
              ))}
            </div>
            {pending.length > 0 && (
              <div className="tl-item">
                <div className="tl-when">{t("releases.next")}</div>
                <div className="tl-node pending" />
                <div className="tl-card pending">
                  <div className="tl-head">
                    <span style={{ fontWeight: 590 }}>{t("releases.pending")}</span>
                    <span className="faint">{tn("releases.pullsN", pending.length)}</span>
                  </div>
                  {pending.map((p) => (
                    <a className="tl-pull" key={p.pull} {...link("/pulls/" + p.pull.replace("#", "/"))}>
                      <span className="faint num">#{p.pull.split("#")[1]}</span> <span style={{ fontWeight: 510 }}>{p.title}</span>
                      {p.brief?.why && <div className="why">{p.brief.why}</div>}
                    </a>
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
                  <div className="tl-head">
                    <span className="name">{r.name}</span>
                    <span className="faint">{r.repo}</span>
                    <span className="faint" style={{ marginLeft: "auto", fontSize: 12 }}>
                      {tn("releases.pullsN", r.pulls.length)}
                    </span>
                  </div>
                  {r.pulls.length === 0 && <div className="tl-pull faint">{t("releases.noPulls")}</div>}
                  {r.pulls.map((p) => (
                    <a className="tl-pull" key={p.number} {...link(`/pulls/${r.repo}/${p.number}`)}>
                      <span className="faint num">#{p.number}</span> <span style={{ fontWeight: 510 }}>{p.title}</span> <span className="faint">· {p.author}</span>
                      {(p.why || p.summary) && <div className="why">{p.why || p.summary}</div>}
                    </a>
                  ))}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </>
  );
}
