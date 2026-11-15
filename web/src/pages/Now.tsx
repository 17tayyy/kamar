import { ArrowUp, Bot, CircleCheck, FolderGit2, GitPullRequest, Plus, Rocket, Settings, Sparkle } from "lucide-react";
import { useState } from "react";
import { api, useData, type Status } from "../api";
import { Keys } from "../components/Keys";
import { StrangeMark } from "../components/Orbit";
import { ProposalCard } from "../components/Proposal";
import { needsLook, PullRow } from "../components/PullRow";
import { RepoChooser } from "../components/RepoChooser";
import { Skeleton } from "../components/Skeleton";
import { TaskRow } from "../components/TaskRow";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { t, tn } from "../i18n";
import { link, navigate } from "../router";

function greeting(): string {
  const h = new Date().getHours();
  return h < 6 ? t("home.night") : h < 13 ? t("home.morning") : h < 21 ? t("home.afternoon") : t("home.night");
}

function Ask() {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  async function ask() {
    if (!text.trim() || busy) return;
    setBusy(true);
    try {
      const c = await api<{ id: string }>("/conversations", { text });
      navigate("/strange/" + c.id);
    } catch {
      setBusy(false);
    }
  }
  return (
    <form
      className="ask"
      onSubmit={(e) => {
        e.preventDefault();
        ask();
      }}
    >
      <StrangeMark size={26} state={busy ? "thinking" : "idle"} />
      <input placeholder={t("now.ask")} value={text} onChange={(e) => setText(e.target.value)} />
      <button className="send" disabled={busy || !text.trim()} aria-label={t("strange.send")}>
        <ArrowUp size={15} />
      </button>
    </form>
  );
}

export function Now({ onNewTask }: { onNewTask: () => void }) {
  const { data: s, error } = useData<Status>("/status");
  const proposals = s?.proposals_waiting || [];
  const needs = s?.ended_last_day.filter((x) => x.state === "needs_human") || [];
  const waiting = s?.pending_merge;
  const pulls = (waiting?.newest || []).slice(0, 5);
  const attention = proposals.length + needs.length + pulls.length;

  return (
    <>
      <Topbar crumbs={[t("nav.now")]}>
        <a className="icon-btn mobile-only" {...link("/settings")} aria-label={t("nav.settings")}>
          <Settings size={17} />
        </a>
        <button className="btn" onClick={onNewTask}>
          <Plus size={14} /> <span className="desktop-only">{t("task.new")}</span> <span className="desktop-only"><Keys k={["C"]} /></span>
        </button>
      </Topbar>
      <div className="scroll">
        <div className="home">
          <h1 className="greeting">{greeting()}</h1>
          <div className="summary">
            {!s ? (
              <span>&nbsp;</span>
            ) : s.running.length + proposals.length + (waiting?.open || 0) === 0 ? (
              <span>{t("home.quiet")}</span>
            ) : (
              <>
                {s.running.length > 0 && (
                  <span>
                    <Bot size={14} className="faint" /> {tn("home.running", s.running.length)}
                  </span>
                )}
                {proposals.length > 0 && (
                  <span>
                    <Sparkle size={14} color="var(--accent)" /> {tn("home.proposals", proposals.length)}
                  </span>
                )}
                {(waiting?.open || 0) > 0 && (
                  <span>
                    <GitPullRequest size={14} className="faint" /> {tn("home.waiting", waiting!.open)}
                  </span>
                )}
              </>
            )}
          </div>
          <Ask />
          {s && s.repos.length === 0 && (
            <div className="welcome">
              <div className="welcome-head">
                <FolderGit2 size={20} color="var(--accent)" style={{ flex: "none", marginTop: 1 }} />
                <div>
                  <h2>{t("welcome.title")}</h2>
                  <p>{t("welcome.lead")}</p>
                </div>
              </div>
              <RepoChooser compact />
            </div>
          )}
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {!s && !error && <Skeleton rows={5} />}
          {s && (
            <>
              <div className="section">
                <div className="section-head">
                  {t("now.attention")} <span className="n">{attention || ""}</span>
                </div>
                {attention === 0 ? (
                  <div className="boxed calm">
                    <CircleCheck size={16} color="var(--green)" /> {t("now.calm")}
                  </div>
                ) : (
                  <div className="stack">
                    {proposals.map((p) => (
                      <ProposalCard key={p.id} proposal={p} />
                    ))}
                    {(needs.length > 0 || pulls.length > 0) && (
                      <div className="boxed">
                        {needs.map((x) => (
                          <TaskRow key={x.id} task={x} verb={t("verb.check")} />
                        ))}
                        {pulls.map((p) => (
                          <PullRow key={p.pull} p={p} verb={needsLook(p) ? t("verb.look") : p.state === "draft" ? t("verb.wait") : t("verb.merge")} />
                        ))}
                        {(waiting?.open || 0) > pulls.length && (
                          <a className="row" {...link("/pulls")}>
                            <span className="faint">{t("common.seeAllN", { n: waiting!.open })}</span>
                          </a>
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>

              <div className="section">
                <div className="section-head">
                  {t("now.running")} <span className="n">{s.running.length || ""}</span>
                  {s.queued.length > 0 && <span className="right faint" style={{ fontWeight: 500 }}>{tn("now.queuedN", s.queued.length)}</span>}
                </div>
                <div className="boxed">
                  {s.running.length === 0 ? <div className="calm faint">{t("now.noneRunning")}</div> : s.running.map((x) => <TaskRow key={x.id} task={x} live />)}
                  {s.queued.map((x) => (
                    <TaskRow key={x.id} task={x} />
                  ))}
                </div>
              </div>

              {s.ended_last_day.filter((x) => x.state !== "needs_human").length > 0 && (
                <div className="section">
                  <div className="section-head">
                    {t("now.ended")} <span className="n">{s.ended_last_day.filter((x) => x.state !== "needs_human").length}</span>
                  </div>
                  <div className="boxed">
                    {s.ended_last_day
                      .filter((x) => x.state !== "needs_human")
                      .map((x) => (
                        <TaskRow key={x.id} task={x} />
                      ))}
                  </div>
                </div>
              )}

              <div className="section">
                <div className="section-head">
                  {t("now.releases")}
                  <a className="right link" {...link("/releases")}>
                    {t("common.seeAll")}
                  </a>
                </div>
                <div className="boxed">
                  {s.latest_releases.length === 0 ? (
                    <div className="calm faint">{t("now.noReleases")}</div>
                  ) : (
                    s.latest_releases.map((r) => (
                      <a className="row" key={r.repo} {...link("/releases")}>
                        <Rocket size={14} color="var(--purple)" />
                        <span className="title">
                          <span className="mono" style={{ fontSize: 12.5, color: "var(--text)" }}>
                            {r.name}
                          </span>
                          <span className="faint">{r.repo}</span>
                        </span>
                        <span className="faint" style={{ fontSize: 12 }}>
                          {tn("releases.pullsN", r.pulls.length)}
                        </span>
                        <span className="date">{ago(r.at)}</span>
                      </a>
                    ))
                  )}
                </div>
              </div>
            </>
          )}
        </div>
      </div>
    </>
  );
}
