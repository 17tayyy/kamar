import { BookOpen, Copy, ExternalLink, Eye, FileCode2, GitMerge, GitPullRequest, Rocket, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { api, changed, useData, type Actor, type NextRelease as NextData, type ReleaseCheck, type Risk } from "../api";
import { Chip } from "../components/Chip";
import { Empty } from "../components/Empty";
import { Markdown } from "../components/Markdown";
import { Skeleton } from "../components/Skeleton";
import { RiskGlyph } from "../components/Status";
import { toast } from "../components/Toast";
import { Topbar } from "../components/Topbar";
import { ago, shortRepo } from "../format";
import { locale, t, tn, type Key } from "../i18n";
import { link } from "../router";
import { notePath } from "./wong/shared";

// nextPath is where the page of a repository's next release is.
export function nextPath(repo: string) {
  return "/releases/next/" + repo;
}

// actorName is who did something to a release, as the page names them.
export function actorName(a: Actor, you?: boolean) {
  if (you) return t("next.you");
  if (a.user) return a.machine ? t("next.userOn", { machine: a.machine }) : t("next.user");
  const session = (a.session || "").slice(0, 8);
  return a.machine ? t("next.sessionOn", { session, machine: a.machine }) : t("next.session", { session });
}

export const shortDay = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short" });
const hourOnly = new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit" });
const dayHour = new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });

// sinceWhen is a moment as its hour when it was today, and with its day when it was not.
export function sinceWhen(iso: string) {
  const d = new Date(iso);
  return (d.toDateString() === new Date().toDateString() ? hourOnly : dayHour).format(d);
}

// shortSha shortens a commit's sha, leaving a version that is not one as it is.
export const shortSha = (sha: string) => (/^[0-9a-f]{8,}$/.test(sha) ? sha.slice(0, 7) : sha);

// onMergeLine says in a line what runs of a repository that ships on each merge.
export function onMergeLine(data: NextData) {
  const r = data.running;
  return r?.commit && r.since ? t("relnav.onMerge", { sha: shortSha(r.commit), when: sinceWhen(r.since) }) : t("relnav.onMergeNone");
}
const list = new Intl.ListFormat(locale, { type: "conjunction" });

type Pull = NextData["pulls"][number];

// Kind is what a pull request is, read from the conventional prefix of its title: a fix, a feature, a minor change
// (docs, tests, refactors, CI…) or none of them.
export type Kind = "fix" | "feat" | "other" | "minor";
const kinds: Kind[] = ["fix", "feat", "other", "minor"];
const kindTone = { fix: "green", feat: "blue", other: "purple", minor: "gray" } as const;
const prefixRE = /^(\w+)(\([^)]*\))?(!)?:\s*/;

// kindOf is what a title says a pull request is, the title without its prefix, and whether it says it breaks something.
export function kindOf(title: string): { kind: Kind; title: string; breaking: boolean } {
  const m = title.match(prefixRE);
  if (!m) return { kind: "other", title, breaking: false };
  const type = m[1].toLowerCase();
  const rest = title.slice(m[0].length);
  const kind: Kind = type === "fix" ? "fix" : type === "feat" ? "feat" : "minor";
  return { kind, title: rest.charAt(0).toUpperCase() + rest.slice(1), breaking: !!m[3] };
}

// proposed is the version a release after `after` would take, as semantic versioning has it, and why; empty when
// the latest release is not named as a version.
export function proposed(after: string | undefined, pulls: { title: string }[]): { version: string; why: Key } | undefined {
  const m = after?.match(/^(v?)(\d+)\.(\d+)\.(\d+)$/);
  if (!m || pulls.length === 0) return undefined;
  const [major, minor, patch] = [Number(m[2]), Number(m[3]), Number(m[4])];
  const read = pulls.map((p) => kindOf(p.title));
  if (read.some((k) => k.breaking)) return { version: major === 0 ? `${m[1]}0.${minor + 1}.0` : `${m[1]}${major + 1}.0.0`, why: "next.because.breaking" };
  if (read.some((k) => k.kind === "feat")) return { version: `${m[1]}${major}.${minor + 1}.0`, why: "next.because.feat" };
  return { version: `${m[1]}${major}.${minor}.${patch + 1}`, why: "next.because.fix" };
}

// groups are a release's pull requests by kind, in the order the page shows them, leaving out the empty ones.
export function groups(pulls: Pull[]) {
  return kinds.map((kind) => ({ kind, pulls: pulls.filter((p) => kindOf(p.title).kind === kind) })).filter((g) => g.pulls.length > 0);
}

// releaseNotes are the notes of the release in markdown, by kind, to paste where it is announced.
export function releaseNotes(version: string, pulls: Pull[]) {
  const out = ["## " + version];
  for (const g of groups(pulls)) {
    out.push("", "### " + t(("next.kind." + g.kind) as Key));
    for (const p of g.pulls) out.push(`- ${kindOf(p.title).title} (#${p.number}${p.issue ? ", " + p.issue : ""})`);
  }
  return out.join("\n") + "\n";
}

const levels = ["high", "medium", "low"] as const;

// Holder says who prepares the release, and lets the user take it or let it go, and copy its notes.
function Holder({ data, version, why }: { data: NextData; version?: string; why?: Key }) {
  const [busy, setBusy] = useState(false);
  const holder = data.holder;
  async function act(what: "take" | "drop") {
    setBusy(true);
    try {
      await api(`/next/${data.repo}/${what}`, {});
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  function copy() {
    navigator.clipboard
      .writeText(releaseNotes(version || t("next.title"), data.pulls))
      .then(() => toast(t("next.copied")))
      .catch((e) => toast((e as Error).message, { kind: "error" }));
  }
  return (
    <div className={"nr-hold" + (holder ? " held" : "")}>
      <div className="nr-hold-title">
        <Rocket size={15} />
        {holder ? t("next.heldBy", { who: actorName(holder.by, holder.you) }) : t("next.free")}
      </div>
      <p>
        {holder ? t("next.since", { when: ago(holder.since) }) : t("next.freeHint")}
        {!holder && version && why && " " + t("next.tagIsYours", { version, why: t(why) })}
      </p>
      <div className="nr-hold-actions">
        {!holder && (
          <button className="btn primary" disabled={busy} onClick={() => act("take")}>
            {t("next.take")}
          </button>
        )}
        {holder && (
          <button className="btn" disabled={busy} onClick={() => act("drop")}>
            {t("next.drop")}
          </button>
        )}
        {data.pulls.length > 0 && (
          <button className="btn" onClick={copy}>
            <Copy size={13} /> {t("next.copyNotes")}
          </button>
        )}
      </div>
    </div>
  );
}

// Step is one thing to do on deploying, with a box to check it as done and where it comes from.
function Step({ repo, item, done, from, children }: { repo: string; item: string; done?: ReleaseCheck; from: React.ReactNode; children: React.ReactNode }) {
  const [busy, setBusy] = useState(false);
  async function toggle(on: boolean) {
    setBusy(true);
    try {
      await api(`/next/${repo}/check`, { item, done: on });
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <label className={"nr-step" + (done ? " done" : "")}>
      <input type="checkbox" className="check" checked={!!done} disabled={busy} onChange={(e) => toggle(e.target.checked)} />
      <span className="nr-step-body">
        <span className="nr-step-what">{children}</span>
        <span className="nr-from">
          {from}
          {done && <span className="nr-by">· {t("next.doneBy", { who: actorName(done.by, done.by.user), when: ago(done.at) })}</span>}
        </span>
      </span>
    </label>
  );
}

function IssueOrAuthor({ p }: { p: Pull }) {
  return (
    <span className={"nr-who" + (p.issue ? " issue" : "")}>
      <span className="nr-sq" />
      {p.issue || p.author}
    </span>
  );
}

// Watch is what could go wrong with the release: each risk of its pull requests, the riskiest first, with what to
// look at on deploying.
function Watch({ data }: { data: NextData }) {
  const [lows, setLows] = useState(false);
  const risks: { pull: Pull; risk: Risk; first: boolean }[] = [];
  for (const level of levels)
    for (const pull of data.pulls)
      (pull.risks || []).forEach((risk) => {
        if (risk.level === level) risks.push({ pull, risk, first: !risks.some((r) => r.pull === pull) });
      });
  if (risks.length === 0) return null;
  const count = (level: string) => risks.filter((r) => r.risk.level === level).length;
  const shown = risks.filter((r) => lows || r.risk.level !== "low");
  const hidden = risks.length - shown.length;
  return (
    <section className="nr-section">
      <h2>
        {t("next.watch")}
        <span className="nr-count">
          {levels
            .filter((l) => count(l) > 0)
            .map((l) => tn(("next.level." + l) as Key, count(l)))
            .join(" · ")}
        </span>
      </h2>
      <div className="nr-risks">
        {shown.map(({ pull, risk, first }, i) => (
          <div className="nr-risk" key={i}>
            <div className="nr-risk-head">
              <RiskGlyph level={risk.level} />
              <b>{risk.area || kindOf(pull.title).title}</b>
              <a className="nr-num" {...link(`/pulls/${data.repo}/${pull.number}`)}>
                #{pull.number}
              </a>
              <span className="faint">{pull.issue || t("next.noIssue")}</span>
            </div>
            <div className="nr-risk-what">
              <Markdown text={risk.what} />
            </div>
            {first &&
              (pull.check || []).map((c, j) => (
                <div className="nr-look" key={j}>
                  <Eye size={13} />
                  <span>{c}</span>
                </div>
              ))}
          </div>
        ))}
      </div>
      {hidden > 0 && (
        <button className="btn quiet nr-more" onClick={() => setLows(true)}>
          {tn("next.showLow", hidden)}
        </button>
      )}
    </section>
  );
}

// Deploying is what to do on deploying: the sections and files of each pull request the repository picks, and the
// notes of the brain left for the release, each to check as done.
function Deploying({ data }: { data: NextData }) {
  const total = data.checklist.length;
  return (
    <section className="nr-section">
      <h2>
        {t("next.onDeploy")}
        {total > 0 && <span className="nr-count">{t("next.doneOf", { done: total - data.left_to_do, total })}</span>}
      </h2>
      {total === 0 ? (
        <p className="faint nr-unset">{data.sections?.length || data.files?.length ? t("next.noSteps") : t("next.unset")}</p>
      ) : (
        <div className="nr-steps">
          {data.pulls.flatMap((p) => [
            ...(p.sections || []).map((s) => (
              <Step
                repo={data.repo}
                item={s.item}
                done={s.done}
                key={s.item}
                from={
                  <>
                    <GitPullRequest size={12} /> #{p.number} · {s.heading}
                  </>
                }
              >
                <Markdown text={s.text} />
              </Step>
            )),
            ...(p.files || []).map((f) => (
              <Step
                repo={data.repo}
                item={f.item}
                done={f.done}
                key={f.item}
                from={
                  <>
                    <GitPullRequest size={12} /> #{p.number} · {t(f.status === "added" ? "next.fileAdded" : "next.fileChanged")}
                  </>
                }
              >
                <span className="mono">
                  <FileCode2 size={13} /> {f.path}
                </span>
              </Step>
            )),
          ])}
          {data.notes.map((n) => (
            <Step
              repo={data.repo}
              item={n.item}
              done={n.done}
              key={n.item}
              from={
                <a {...link(notePath(n.path))} onClick={(e) => e.stopPropagation()}>
                  <BookOpen size={12} /> {t("next.note", { name: n.name })}
                </a>
              }
            >
              {n.description}
            </Step>
          ))}
        </div>
      )}
    </section>
  );
}

// Carries is what goes out with the release, by kind, each with its issue or who made it.
function Carries({ data }: { data: NextData }) {
  if (data.pulls.length === 0) return null;
  return (
    <section className="nr-section">
      <h2>{t("next.carries")}</h2>
      {groups(data.pulls).map((g) => (
        <div className="nr-group" key={g.kind}>
          <div className="nr-group-head">
            <span className={"nr-dot " + kindTone[g.kind]} />
            {t(("next.kind." + g.kind) as Key)}
            <span className="nr-count">{g.pulls.length}</span>
          </div>
          {g.pulls.map((p) => (
            <a className="nr-pull" key={p.number} {...link(`/pulls/${data.repo}/${p.number}`)} title={p.summary || p.why || undefined}>
              <GitMerge size={14} />
              <span className="nr-num">#{p.number}</span>
              <span className="nr-pull-title">{kindOf(p.title).title}</span>
              <IssueOrAuthor p={p} />
            </a>
          ))}
        </div>
      ))}
    </section>
  );
}

function CIState({ data }: { data: NextData }) {
  const ci = data.ci;
  if (!ci) return <span className="faint">{t("next.ci.unknown")}</span>;
  const tone = ci.state === "failing" ? "red" : ci.state === "passing" ? "green" : "yellow";
  const what = t(("next.ci." + ci.state) as Key, { when: shortDay.format(new Date(ci.since)) });
  return (
    <span className={"nr-ci " + tone}>
      <span className={"nr-dot " + tone} />
      {ci.url ? (
        <a href={ci.url} target="_blank" rel="noreferrer">
          {what}
        </a>
      ) : (
        what
      )}
    </span>
  );
}

// Plan is how the release goes out, in four steps, the one it is at marked.
function Plan({ data, version }: { data: NextData; version?: string }) {
  const at = data.holder ? 2 : 1;
  const steps: [string, string][] = [
    [t("next.plan.take"), t("next.plan.takeHint")],
    [version ? t("next.plan.tag", { version }) : t("next.plan.tagAny"), t("next.plan.tagHint")],
    [t("next.plan.steps"), data.left_to_do > 0 ? tn("next.plan.stepsLeft", data.left_to_do) : t("next.plan.stepsNone")],
    [t("next.plan.watch"), t("next.plan.watchHint")],
  ];
  return (
    <div className="nr-plan">
      <h3>{t("next.plan")}</h3>
      <ol>
        {steps.map(([what, hint], i) => (
          <li key={i} className={i + 1 === at ? "on" : ""}>
            <span className="nr-plan-n">{i + 1}</span>
            <span>
              <b>{what}</b>
              <span className="faint">{hint}</span>
            </span>
          </li>
        ))}
      </ol>
    </div>
  );
}

// Facts are the release's properties: what is in production, how many pull requests and whose, what they touch and
// how the CI of the main branch goes.
function Facts({ data }: { data: NextData }) {
  const areas = [...new Set(data.pulls.flatMap((p) => p.areas || []))].slice(0, 10);
  const tasks = data.pulls.filter((p) => p.task).length;
  return (
    <dl className="nr-facts">
      <dt>{t("next.fact.production")}</dt>
      <dd>{data.after ? `${data.after}${data.after_at ? " · " + shortDay.format(new Date(data.after_at)) : ""}` : <span className="faint">{t("next.fact.none")}</span>}</dd>
      <dt>{t("next.fact.pulls")}</dt>
      <dd>
        {data.pulls.length}
        {tasks > 0 && " · " + tn("next.fact.tasks", tasks)}
      </dd>
      {areas.length > 0 && (
        <>
          <dt>{t("next.fact.areas")}</dt>
          <dd className="nr-areas">
            {areas.map((a) => (
              <span className="tag" key={a}>
                {a}
              </span>
            ))}
          </dd>
        </>
      )}
      <dt>{t("next.fact.errors")}</dt>
      <dd className="faint" title={t("next.fact.errorsWhy")}>
        {t("next.fact.errorsNone")}
      </dd>
      {data.deploys === "tag" && (
        <>
          <dt>CI</dt>
          <dd>
            <CIState data={data} />
          </dd>
        </>
      )}
    </dl>
  );
}

// Summary says in a sentence what the release carries, and what is left to look at and to do.
function summary(data: NextData) {
  const oldest = Math.min(...data.pulls.map((p) => new Date(p.merged).getTime()));
  const days = Math.max(1, Math.round((Date.now() - oldest) / 86400000));
  const counts = groups(data.pulls).map((g) => tn(("next.kindN." + g.kind) as Key, g.pulls.length));
  const first = t("next.workOn", { days: tn("next.days", days), branch: data.branch || "main", what: list.format(counts) });
  const risky = data.pulls.flatMap((p) => p.risks || []).filter((r) => r.level !== "low").length;
  const left = [risky > 0 && tn("next.risksN", risky), data.left_to_do > 0 && tn("next.stepsN", data.left_to_do)].filter(Boolean) as string[];
  return first + " " + (left.length > 0 ? t("next.there", { what: list.format(left) }) : t("next.nothingLeft"));
}

// OnMerge is the page of a repository that ships on each merge: it has no next release, only the version that runs.
function OnMerge({ data }: { data: NextData }) {
  const r = data.running;
  const branch = data.branch || "main";
  const sha = r?.commit ? shortSha(r.commit) : "";
  const when = r?.since ? sinceWhen(r.since) : "";
  return (
    <div className="nr-page">
      <header className="nr-head">
        {sha && (
          <div className="nr-chips">
            <Chip tone="green">
              <span className="mono">{sha}</span>
              {when && " · " + when}
            </Chip>
          </div>
        )}
        <h1>{onMergeLine(data)}</h1>
        <p className="nr-lead">{t("next.onMergeDesc", { branch })}</p>
        <p className="nr-lead">
          {!sha
            ? t("next.running.none", { branch })
            : r?.from === "update"
              ? t(r.installed ? "next.running.update" : "next.running.started", { sha, when })
              : t("next.running.ci", { sha, when, branch })}
        </p>
        {r?.workers?.map((w) => (
          <p className="nr-lead faint" key={w.machine}>
            {t("next.running.worker", { machine: w.machine, version: w.version })}
          </p>
        ))}
      </header>
    </div>
  );
}

// NextRelease is what the next release of a repository carries: the pull requests merged since its latest release,
// what to watch, what to do on deploying, who prepares it and how it goes out.
export function NextRelease({ owner, name }: { owner: string; name: string }) {
  const repo = owner + "/" + name;
  const { data, error } = useData<NextData>("/next/" + repo);
  const next = data && proposed(data.after, data.pulls);
  const compare = data?.after && repo.includes("/") ? `https://github.com/${repo}/compare/${encodeURIComponent(data.after)}...${encodeURIComponent(data.branch || "HEAD")}` : "";
  const stopped = data?.deploys === "tag" && data.ci?.state === "failing";
  return (
    <>
      <Topbar crumbs={[{ to: "/releases", label: t("nav.releases") }, shortRepo(repo), t("releases.next")]} back="/releases">
        {compare && (
          <a className="btn quiet" href={compare} target="_blank" rel="noreferrer">
            <ExternalLink size={13} /> {t("next.compare")}
          </a>
        )}
      </Topbar>
      <div className="scroll">
        {error && (
          <div className="error" style={{ margin: 14 }}>
            {t("common.error", { why: error })}
          </div>
        )}
        {!data && !error && <Skeleton />}
        {data?.on_merge && <OnMerge data={data} />}
        {data && !data.on_merge && (
          <div className="nr-page">
            <header className="nr-head">
              <div className="nr-chips">
                {data.after && (
                  <Chip>
                    {t("next.inProduction", { name: data.after })}
                    {data.after_at && " · " + shortDay.format(new Date(data.after_at))}
                  </Chip>
                )}
                {next && <Chip tone="accent">{t("next.proposed", { version: next.version })}</Chip>}
              </div>
              <h1>{data.pulls.length > 0 ? tn("next.waiting", data.pulls.length) : t("next.nothing")}</h1>
              {data.pulls.length > 0 && <p className="nr-lead">{summary(data)}</p>}
              {stopped && data.ci && (
                <div className="nr-alert">
                  <TriangleAlert size={15} />
                  <span>
                    <b>{t("next.stopped")}</b>{" "}
                    {t("next.stoppedWhy", { branch: data.ci.branch, workflow: data.ci.workflow || "CI", when: shortDay.format(new Date(data.ci.since)) })}
                  </span>
                </div>
              )}
            </header>

            <aside className="nr-side">
              <Holder data={data} version={next?.version} why={next?.why} />
              <Facts data={data} />
              {data.deploys === "tag" && <Plan data={data} version={next?.version} />}
            </aside>

            <div className="nr-body">
              {data.pulls.length === 0 && data.notes.length === 0 && <Empty kind="shipped" title={t("next.nothing")} desc={t("next.nothingDesc")} />}
              <Watch data={data} />
              {(data.pulls.length > 0 || data.notes.length > 0) && <Deploying data={data} />}
              <Carries data={data} />
            </div>
          </div>
        )}
      </div>
    </>
  );
}
