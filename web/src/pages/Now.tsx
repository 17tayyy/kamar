import { Bot, CircleCheck, FolderGit2, GitPullRequest, MessageCircleQuestionMark, Pause, Plus, Rocket, Settings, Sparkle } from "lucide-react";
import { useState } from "react";
import { useData, type Attached, type Proposal, type Status } from "../api";
import { Composer } from "../components/Composer";
import { AskCard } from "../components/GoOn";
import { Keys } from "../components/Keys";
import { ProposalCard } from "../components/Proposal";
import { SetupSuggestion, type SuggestionLine } from "../components/SetupSuggestion";
import { releasePath } from "./Release";
import { setPaused } from "../components/Queue";
import { startConversation } from "../components/QuickAsk";
import { needsLook, PullRow } from "../components/PullRow";
import { RepoChooser } from "../components/RepoChooser";
import { Skeleton } from "../components/Skeleton";
import { TaskRow } from "../components/TaskRow";
import { toast } from "../components/Toast";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { t, tn } from "../i18n";
import { scoped, useProject } from "../project";
import { link } from "../router";

function greeting(): string {
  const h = new Date().getHours();
  return h < 6 ? t("home.night") : h < 13 ? t("home.morning") : h < 21 ? t("home.afternoon") : t("home.night");
}

type Me = { strange?: { model: string; effort: string } };

// Ask starts a conversation with Strange from the home page, with whatever the user attaches and the model they pick.
function Ask() {
  const { data: me } = useData<Me>("/me");
  const [busy, setBusy] = useState(false);
  const [model, setModel] = useState({ model: "", effort: "" });
  async function send(text: string, attached: Attached[]) {
    setBusy(true);
    try {
      await startConversation(text, attached, model);
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
      setBusy(false);
    }
  }
  return (
    <Composer
      busy={busy}
      onSend={send}
      autoFocus={false}
      below
      className="home-ask"
      placeholder={t("now.ask")}
      model={model.model}
      effort={model.effort}
      fallback={me?.strange?.model}
      onModel={(m, e) => setModel({ model: m, effort: e })}
    />
  );
}

export function Now({ onNewTask }: { onNewTask: () => void }) {
  const project = useProject();
  const { data: s, error } = useData<Status>(scoped("/status", project));
  // The status says which proposals wait, in short; the cards show them whole.
  const { data: whole } = useData<Proposal[]>("/proposals");
  const proposals = (s?.proposals_waiting || []).map((p) => whole?.find((w) => w.id === p.id) || p);
  const asks = s?.waiting_for_user || [];
  const needs = s?.ended_last_day.filter((x) => x.state === "needs_human") || [];
  const waiting = s?.pending_merge;
  const pulls = (waiting?.newest || []).slice(0, 5);
  const { data: suggestions } = useData<SuggestionLine[]>("/suggestions");
  const setups = (suggestions || []).filter((x) => x.state === "ready" || x.state === "detecting");
  const attention = asks.length + proposals.length + needs.length + pulls.length + setups.filter((x) => x.state === "ready").length;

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
            ) : s.running.length + asks.length + proposals.length + (waiting?.open || 0) === 0 && !s.queue_paused_since ? (
              <span>{t("home.quiet")}</span>
            ) : (
              <>
                {s.queue_paused_since && (
                  <span className="paused-note">
                    <Pause size={13} /> {t("queue.paused")}
                    <button className="link" onClick={() => setPaused(false)}>
                      {t("queue.resume")}
                    </button>
                  </span>
                )}
                {s.running.length > 0 && (
                  <span>
                    <Bot size={14} className="faint" /> {tn("home.running", s.running.length)}
                  </span>
                )}
                {asks.length > 0 && (
                  <span>
                    <MessageCircleQuestionMark size={14} color="var(--accent)" /> {tn("home.asks", asks.length)}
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
                    {asks.map((x) => (
                      <AskCard key={x.id} task={x} />
                    ))}
                    {proposals.map((p) => (
                      <ProposalCard key={p.id} proposal={p} />
                    ))}
                    {setups.map((x) => (
                      <SetupSuggestion key={x.source} s={x} />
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
                      <a className="row" key={r.repo} {...link(releasePath(r.repo, r.name))}>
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
