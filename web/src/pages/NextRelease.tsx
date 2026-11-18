import { FileCode2, Hand, NotebookText, Rocket } from "lucide-react";
import { useState } from "react";
import { api, changed, useData, type Actor, type NextRelease as NextData, type ReleaseCheck, type ReleaseHolder } from "../api";
import { Empty } from "../components/Empty";
import { Markdown } from "../components/Markdown";
import { Skeleton } from "../components/Skeleton";
import { RiskGlyph } from "../components/Status";
import { toast } from "../components/Toast";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { t, tn } from "../i18n";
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

function doneBy(c: ReleaseCheck) {
  return t("next.doneBy", { who: actorName(c.by, c.by.user), when: ago(c.at) });
}

// Holder says who prepares the release, and lets the user take it or let it go.
function Holder({ repo, holder }: { repo: string; holder?: ReleaseHolder }) {
  const [busy, setBusy] = useState(false);
  async function act(what: "take" | "drop") {
    setBusy(true);
    try {
      await api(`/next/${repo}/${what}`, {});
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="boxed">
      <div className="row tall">
        <Hand size={14} className="lead" color={holder ? "var(--accent)" : "var(--text-3)"} />
        <span className="lines">
          <span className="title">{holder ? t("next.heldBy", { who: actorName(holder.by, holder.you) }) : t("next.free")}</span>
          <span className="sub wrap">{holder ? t("next.since", { when: ago(holder.since) }) : t("next.freeHint")}</span>
        </span>
        <span className="end">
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
        </span>
      </div>
    </div>
  );
}

// Item is one thing to do on deploying, with a box to check it as done.
function Item({ repo, item, done, children }: { repo: string; item: string; done?: ReleaseCheck; children: React.ReactNode }) {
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
    <label className="row tall hoverable">
      <input type="checkbox" className="check lead" checked={!!done} disabled={busy} onChange={(e) => toggle(e.target.checked)} />
      <span className="lines">{children}</span>
      {done && <span className="end faint">{doneBy(done)}</span>}
    </label>
  );
}

// NextRelease is what the next release of a repository carries: the pull requests merged since its latest release,
// what each leaves to do on deploying, the notes of the brain left for it, who prepares it and what is done.
export function NextRelease({ owner, name }: { owner: string; name: string }) {
  const repo = owner + "/" + name;
  const { data, error } = useData<NextData>("/next/" + repo);
  const total = data?.checklist.length || 0;
  return (
    <>
      <Topbar crumbs={[{ to: "/releases", label: t("nav.releases") }, repo, t("releases.next")]} back="/releases" />
      <div className="scroll">
        {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
        {!data && !error && <Skeleton />}
        {data && (
          <div className="release-page">
            <div className="release-head">
              <span className="release-name">
                <Rocket size={16} color="var(--text-3)" />
                <b>{t("next.title")}</b>
              </span>
              <span className="faint">
                {data.repo}
                {data.branch && " · " + data.branch}
                {data.after && " · " + t("release.after", { previous: data.after })} · {tn("releases.pullsN", data.pulls.length)}
                {total > 0 && " · " + t("next.left", { left: data.left_to_do, total })}
              </span>
            </div>

            <section className="release-pulls release-group">
              <Holder repo={data.repo} holder={data.holder} />
            </section>

            {data.pulls.length === 0 && data.notes.length === 0 && <Empty kind="shipped" title={t("next.nothing")} desc={t("next.nothingDesc")} />}

            {data.pulls.length > 0 && (
              <section className="release-pulls release-group">
                <h2>{t("release.pulls")}</h2>
                {data.pulls.map((p) => (
                  <div className="boxed release-group" key={p.number}>
                    <a className="row tall" {...link(`/pulls/${data.repo}/${p.number}`)}>
                      <span className="id">#{p.number}</span>
                      <span className="lines">
                        <span className="title">{p.title || "#" + p.number}</span>
                        {(p.summary || p.why) && <span className="sub wrap">{p.summary || p.why}</span>}
                      </span>
                      <span className="end faint">
                        {p.author} · {ago(p.merged)}
                      </span>
                    </a>
                    {(p.risks || []).map((r, i) => (
                      <div className="row tall" key={"risk" + i}>
                        <span className="id">
                          <RiskGlyph level={r.level} /> {t(("risk." + r.level) as "risk.high")}
                        </span>
                        <span className="lines sub wrap">
                          <Markdown text={r.what} />
                        </span>
                      </div>
                    ))}
                    {(p.sections || []).map((s) => (
                      <Item repo={data.repo} item={s.item} done={s.done} key={s.item}>
                        <span className="title">{s.heading}</span>
                        <span className="sub wrap">
                          <Markdown text={s.text} />
                        </span>
                      </Item>
                    ))}
                    {(p.files || []).map((f) => (
                      <Item repo={data.repo} item={f.item} done={f.done} key={f.item}>
                        <span className="title mono">
                          <FileCode2 size={13} /> {f.path}
                        </span>
                        <span className="sub">{t(f.status === "added" ? "next.fileAdded" : "next.fileChanged")}</span>
                      </Item>
                    ))}
                  </div>
                ))}
              </section>
            )}

            {data.notes.length > 0 && (
              <section className="release-pulls release-group">
                <h2>{t("next.notes")}</h2>
                <div className="boxed">
                  {data.notes.map((n) => (
                    <Item repo={data.repo} item={n.item} done={n.done} key={n.item}>
                      <a className="title" {...link(notePath(n.path))}>
                        <NotebookText size={13} /> {n.name}
                      </a>
                      <span className="sub wrap">{n.description}</span>
                    </Item>
                  ))}
                </div>
              </section>
            )}

            {!(data.sections?.length || data.files?.length) && data.pulls.length > 0 && <p className="faint release-written">{t("next.unset")}</p>}
          </div>
        )}
      </div>
    </>
  );
}
