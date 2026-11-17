import { RefreshCw, Rocket } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, useData, type Release as ReleaseLine } from "../api";
import { Skeleton } from "../components/Skeleton";
import { Tag } from "../components/Status";
import { toast } from "../components/Toast";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { locale, t, tn } from "../i18n";
import { link } from "../router";

interface ReleaseNotes {
  headline: string;
  summary: string;
  groups: { title: string; items: string[] }[];
  risks: { level: "high" | "medium" | "low"; what: string }[];
  language?: string;
  written: string;
  error?: string;
}

interface ReleaseData {
  repo: string;
  name: string;
  sha: string;
  at: string;
  previous?: string;
  pulls: { number: number; title: string; author: string; summary?: string; task?: string }[];
  commits?: { sha: string; subject: string; author: string }[];
  notes?: ReleaseNotes;
  writing: boolean;
  language?: string;
}

const when = new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", year: "numeric", hour: "2-digit", minute: "2-digit" });

// releasePath is where a release's page is, with its name, which may hold slashes, kept in one piece.
export function releasePath(repo: string, name: string) {
  return "/releases/" + repo + "/" + encodeURIComponent(name);
}

// Release is a release on a page of its own: notes on what it changes as a whole, which kamar writes the first time
// the page opens, and the pull requests it carries.
export function Release({ owner, name, tag }: { owner: string; name: string; tag: string }) {
  const repo = owner + "/" + name;
  const { data, error } = useData<ReleaseData>("/releases/" + repo + "/" + encodeURIComponent(tag));
  const asked = useRef(false);

  async function write(again: boolean) {
    try {
      await api("/releases/notes", { repo, name: tag, again });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }

  const commits = data?.commits || [];
  const something = !!data && (data.pulls.length > 0 || commits.length > 0);
  useEffect(() => {
    if (data && !data.notes && !data.writing && !asked.current && something) {
      asked.current = true;
      write(false);
    }
  }, [data]);

  const notes = data?.notes;
  const stale = notes && !notes.error && data?.language && notes.language && notes.language !== data.language;
  return (
    <>
      <Topbar crumbs={[{ to: "/releases", label: t("nav.releases") }, tag]} back="/releases">
        {notes && !data?.writing && (
          <button className="btn quiet" onClick={() => write(true)} title={t("release.again")}>
            <RefreshCw size={13} /> <span className="desktop-only">{t("release.again")}</span>
          </button>
        )}
      </Topbar>
      <div className="scroll">
        {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
        {!data && !error && <Skeleton />}
        {data && (
          <div className="release-page">
            <div className="release-head">
              <span className="release-name">
                <Rocket size={16} color="var(--purple)" />
                <b className="mono">{data.name}</b>
              </span>
              <span className="faint">
                {data.repo} · {when.format(new Date(data.at))} ·{" "}
                {data.pulls.length > 0 || commits.length === 0 ? tn("releases.pullsN", data.pulls.length) : tn("release.commitsN", commits.length)}
                {data.previous && " · " + t("release.after", { previous: data.previous })}
              </span>
            </div>

            {!something && <p className="faint">{t("releases.noPulls")}</p>}
            {something && (data.writing || (!notes && asked.current)) && (
              <div className="release-notes">
                <p className="faint release-writing">{t("release.writing")}</p>
                <Skeleton rows={4} />
              </div>
            )}
            {notes?.error && !data.writing && (
              <div className="error">
                {t("release.failed", { why: notes.error })}{" "}
                <button className="btn quiet" onClick={() => write(true)}>
                  {t("common.retry")}
                </button>
              </div>
            )}
            {notes && !notes.error && !data.writing && (
              <div className="release-notes">
                {notes.headline && <h1 className="release-headline">{notes.headline}</h1>}
                <p className="release-summary">{notes.summary}</p>
                {(notes.groups || []).map((g) => (
                  <section key={g.title} className="release-group">
                    <h2>{g.title}</h2>
                    <ul>
                      {(g.items || []).map((item, i) => (
                        <li key={i}>{item}</li>
                      ))}
                    </ul>
                  </section>
                ))}
                {(notes.risks || []).length > 0 && (
                  <section className="release-group">
                    <h2>{t("release.watch")}</h2>
                    <ul className="release-risks">
                      {(notes.risks || []).map((r, i) => (
                        <li key={i}>
                          <Tag color={r.level === "high" ? "red" : r.level === "medium" ? "orange" : undefined}>{t(("release.risk." + r.level) as "release.risk.high")}</Tag>
                          <span>{r.what}</span>
                        </li>
                      ))}
                    </ul>
                  </section>
                )}
                <p className="faint release-written">
                  {t(data.pulls.length > 0 ? "release.written" : "release.writtenCommits", { when: ago(notes.written) })}
                  {stale && " · " + t("release.otherLanguage")}
                </p>
              </div>
            )}

            {data.pulls.length > 0 && (
              <section className="release-pulls">
                <h2>{t("release.pulls")}</h2>
                <div className="boxed">
                  {data.pulls.map((p) => (
                    <a className="row tall" key={p.number} {...link(`/pulls/${data.repo}/${p.number}`)}>
                      <span className="id">#{p.number}</span>
                      <span className="lines">
                        <span className="title">{p.title || "#" + p.number}</span>
                        {p.summary && <span className="sub wrap">{p.summary}</span>}
                      </span>
                      <span className="end faint">{p.author}</span>
                    </a>
                  ))}
                </div>
              </section>
            )}
            <Compare repo={data.repo} name={data.name} at={data.at} />
            {data.pulls.length === 0 && commits.length > 0 && (
              <section className="release-pulls">
                <h2>{t("release.commits")}</h2>
                <div className="boxed">
                  {commits.map((c) => (
                    <a className="row" key={c.sha} href={`https://github.com/${data.repo}/commit/${c.sha}`} target="_blank" rel="noreferrer">
                      <span className="id mono">{c.sha}</span>
                      <span className="lines">
                        <span className="title">{c.subject}</span>
                      </span>
                      <span className="end faint">{c.author}</span>
                    </a>
                  ))}
                </div>
              </section>
            )}
          </div>
        )}
      </div>
    </>
  );
}

// Compare is what reached production between an older release and this one: the pull requests of every release in
// between, and the whole diff on GitHub.
function Compare({ repo, name, at }: { repo: string; name: string; at: string }) {
  const { data: all } = useData<ReleaseLine[]>("/releases?limit=100&repo=" + encodeURIComponent(repo));
  const [from, setFrom] = useState("");
  const time = (s: string) => new Date(s).getTime();
  const older = (all || []).filter((r) => r.repo === repo && time(r.at) < time(at));
  if (older.length < 2) return null;
  const base = older.find((r) => r.name === from);
  const between = base ? (all || []).filter((r) => r.repo === repo && time(r.at) > time(base.at) && time(r.at) <= time(at)) : [];
  const pulls = between.flatMap((r) => r.pulls.map((p) => ({ ...p, release: r.name })));
  return (
    <section className="release-pulls release-compare">
      <h2>
        {t("release.compare")}
        <select className="select" value={from} onChange={(e) => setFrom(e.target.value)}>
          <option value="">{t("release.compareWith")}</option>
          {older.map((r) => (
            <option key={r.name} value={r.name}>
              {r.name}
            </option>
          ))}
        </select>
        {base && (
          <a className="link compare-link" href={`https://github.com/${repo}/compare/${encodeURIComponent(base.name)}...${encodeURIComponent(name)}`} target="_blank" rel="noreferrer">
            {t("release.compareOnGitHub")}
          </a>
        )}
      </h2>
      {base && (
        <div className="boxed">
          {pulls.length === 0 && <div className="row faint">{t("releases.noPulls")}</div>}
          {pulls.map((p) => (
            <a className="row" key={p.release + p.number} {...link(`/pulls/${repo}/${p.number}`)}>
              <span className="id">#{p.number}</span>
              <span className="lines">
                <span className="title">{p.title || "#" + p.number}</span>
              </span>
              <span className="end faint mono">{p.release}</span>
            </a>
          ))}
        </div>
      )}
    </section>
  );
}
