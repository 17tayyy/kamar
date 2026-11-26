import { Tag } from "lucide-react";
import { useData, type NextRelease, type Release, type Status } from "../api";
import { shortRepo } from "../format";
import { t, tn } from "../i18n";
import { scoped, useProject } from "../project";
import { link, match } from "../router";
import { releasePath } from "./Release";
import { nextPath, onMergeLine, shortDay } from "./NextRelease";

const tones = ["blue", "purple", "green", "orange", "accent"];

// releaseRepos are the repositories of the releases section: those kamar follows on GitHub, in order.
export function releaseRepos(status?: Status) {
  return (status?.repos || []).map((r) => r.repo).filter((r) => r.includes("/"));
}

// chosenRepo is the repository a page of the releases section is about, if any.
function chosenRepo(path: string) {
  const m = match("/releases/next/:owner/:name", path) || match("/releases/:owner/:name/:tag", path);
  return m ? m.owner + "/" + m.name : "";
}

// RepoRow is a repository with the version it has in production and how much waits for the next.
function RepoRow({ repo, index, on }: { repo: string; index: number; on: boolean }) {
  const { data } = useData<NextRelease>("/next/" + repo);
  const waiting = data?.pulls.length || 0;
  const oldest = waiting > 0 ? Math.min(...data!.pulls.map((p) => new Date(p.merged).getTime())) : 0;
  const days = oldest ? Math.max(1, Math.round((Date.now() - oldest) / 86400000)) : 0;
  let state;
  if (!data) state = <span className="faint">…</span>;
  else if (data.on_merge)
    state = (
      <>
        <span className="nr-dot green" /> {onMergeLine(data)}
      </>
    );
  else if (data.deploys === "merge")
    state = (
      <>
        <span className="nr-dot green" /> {t("relnav.merges")}
      </>
    );
  else if (waiting > 0)
    state = (
      <span className="rn-waiting">
        <span className="nr-dot orange" /> {tn("relnav.waiting", waiting)} · {t("relnav.days", { n: days })}
      </span>
    );
  else
    state = (
      <>
        <span className="nr-dot green" /> {t("relnav.upToDate")}
      </>
    );
  return (
    <a className={"rn-repo" + (on ? " on" : "")} {...link(nextPath(repo))}>
      <span className="rn-line">
        <span className={"rn-mark " + tones[index % tones.length]}>{shortRepo(repo).charAt(0)}</span>
        <span className="rn-name">{shortRepo(repo)}</span>
        <span className="rn-version">{data?.after || ""}</span>
      </span>
      <span className="rn-state">{state}</span>
    </a>
  );
}

// ReleaseRepos lists the repositories with their next release, for the section's sidebar and the phone's page.
export function ReleaseRepos({ repos, chosen }: { repos: string[]; chosen?: string }) {
  return (
    <>
      {repos.map((r, i) => (
        <RepoRow repo={r} index={i} on={r === chosen} key={r} />
      ))}
    </>
  );
}

// ReleasesNav is the releases section's sidebar: each repository with what is in production and what waits, then the
// earlier releases of the one chosen.
export function ReleasesNav({ status, path }: { status?: Status; path: string }) {
  const project = useProject();
  const repos = releaseRepos(status);
  const chosen = chosenRepo(path) || repos[0] || "";
  const { data: earlier } = useData<Release[]>(chosen ? scoped(`/releases?limit=8&repo=${encodeURIComponent(chosen)}`, project) : null);
  return (
    <div className="rn">
      <div className="side-label">{t("relnav.byRepo")}</div>
      <ReleaseRepos repos={repos} chosen={chosenRepo(path)} />
      {chosen && (earlier?.length || 0) > 0 && (
        <>
          <div className="side-label">{t("relnav.earlier", { repo: shortRepo(chosen) })}</div>
          {earlier!.map((r) => {
            const to = releasePath(r.repo, r.name);
            return (
              <a className={"rn-release" + (path === to ? " on" : "")} key={r.name} {...link(to)}>
                <Tag size={13} />
                <span className="rn-name">{r.name}</span>
                <span className="faint rn-when">
                  {shortDay.format(new Date(r.at))} · {tn("releases.pullsN", r.pulls.length)}
                </span>
              </a>
            );
          })}
        </>
      )}
      <a className={"rn-all" + (path === "/releases" ? " on" : "")} {...link("/releases")}>
        {t("relnav.all")}
      </a>
    </div>
  );
}
