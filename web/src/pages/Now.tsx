import { CircleCheck, CornerDownLeft, Plus, Rocket, Sparkles } from "lucide-react";
import { useState } from "react";
import { api, useData, type Status } from "../api";
import { ProposalCard } from "../components/Proposal";
import { BriefLabel, Label, PullIcon } from "../components/Status";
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
      <Sparkles size={15} />
      <input placeholder={t("now.ask")} value={text} onChange={(e) => setText(e.target.value)} />
      {text.trim() && (
        <button className="send" disabled={busy} aria-label={t("strange.send")}>
          <CornerDownLeft size={14} />
        </button>
      )}
    </form>
  );
}

export function Now({ onNewTask }: { onNewTask: () => void }) {
  const { data: s, error } = useData<Status>("/status");
  const proposals = s?.proposals_waiting || [];
  const needs = s?.ended_last_day.filter((x) => x.state === "needs_human") || [];
  const waiting = s?.pending_merge;
  const pulls = waiting?.newest.slice(0, 5) || [];
  const attention = proposals.length + needs.length + pulls.length > 0;
  const summary = s
    ? [
        s.running.length > 0 && tn("home.running", s.running.length),
        proposals.length > 0 && tn("home.proposals", proposals.length),
        (waiting?.open || 0) > 0 && tn("home.waiting", waiting!.open),
      ].filter(Boolean)
    : [];

  return (
    <>
      <Topbar crumbs={[t("nav.now")]}>
        <button className="btn" onClick={onNewTask}>
          <Plus size={14} /> <span className="desktop-only">{t("task.new")}</span> <kbd className="desktop-only">C</kbd>
        </button>
      </Topbar>
      <div className="scroll">
        <div className="home">
          <h1 className="greeting">{greeting()}</h1>
          <p className="summary">{s ? (summary.length ? summary.join(" · ") : t("home.quiet")) : " "}</p>
          <Ask />
          {error && <div className="error">{t("common.error", { why: error })}</div>}
          {s && (
            <>
              <div className="section">
                <div className="section-head">
                  {t("now.attention")} <span className="n">{proposals.length + needs.length + pulls.length || ""}</span>
                </div>
                {!attention ? (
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
                          <TaskRow key={x.id} task={x} />
                        ))}
                        {pulls.map((p) => (
                          <a className="row tall" key={p.pull} {...link("/pulls/" + p.pull.replace("#", "/"))}>
                            <span style={{ marginTop: 1 }}>
                              <PullIcon state={p.state} size={14} />
                            </span>
                            <span className="id">#{p.pull.split("#")[1]}</span>
                            <div className="lines">
                              <div className="title">{p.title}</div>
                              <div className="sub">{p.brief?.summary || t("now.waitingMerge")}</div>
                            </div>
                            <div className="end">
                              {p.brief?.high_risks?.length ? <Label color="red">{tn("pulls.highRisks", p.brief.high_risks.length)}</Label> : null}
                              {p.overlaps_with?.length ? <Label color="orange">{t("pulls.overlaps", { list: p.overlaps_with.join(", #") })}</Label> : null}
                              <BriefLabel status={p.brief_status} />
                              <span className="date">{ago(p.created)}</span>
                            </div>
                          </a>
                        ))}
                      </div>
                    )}
                  </div>
                )}
              </div>
              <div>
                <div>
                  <div className="section">
                    <div className="section-head">
                      {t("now.running")} <span className="n">{s.running.length || ""}</span>
                    </div>
                    <div className="boxed">
                      {s.running.length === 0 ? (
                        <div className="calm faint">{t("now.noneRunning")}</div>
                      ) : (
                        s.running.map((x) => <TaskRow key={x.id} task={x} live />)
                      )}
                    </div>
                  </div>
                  {s.queued.length > 0 && (
                    <div className="section">
                      <div className="section-head">
                        {t("now.queued")} <span className="n">{s.queued.length}</span>
                      </div>
                      <div className="boxed">
                        {s.queued.map((x) => (
                          <TaskRow key={x.id} task={x} />
                        ))}
                      </div>
                    </div>
                  )}
                </div>
                <div>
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
                              <span className="mono">{r.name}</span>
                              <span className="faint">{r.repo}</span>
                            </span>
                            <span className="date">{ago(r.at)}</span>
                          </a>
                        ))
                      )}
                    </div>
                  </div>
                  {s.ended_last_day.length > 0 && (
                    <div className="section">
                      <div className="section-head">
                        {t("now.ended")} <span className="n">{s.ended_last_day.length}</span>
                      </div>
                      <div className="boxed">
                        {s.ended_last_day.map((x) => (
                          <TaskRow key={x.id} task={x} />
                        ))}
                      </div>
                    </div>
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
