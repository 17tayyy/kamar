import { Box, FolderGit2, GitBranch, GitCompareArrows, GitPullRequest, GitPullRequestDraft, LayoutGrid, MessagesSquare, ShieldAlert, SquareTerminal, Trash2, X } from "lucide-react";
import { useState } from "react";
import { api, changed, useData, type Attached, type Conversation, type ConversationLine, type PullLine, type Status } from "../api";
import { ChangesView } from "../components/Changes";
import { Composer } from "../components/Composer";
import { MachinePicker } from "../components/MachinePicker";
import { Skeleton } from "../components/Skeleton";
import { later, toast } from "../components/Toast";
import { Topbar } from "../components/Topbar";
import { t } from "../i18n";
import { scoped, useProject } from "../project";
import { link, navigate, query } from "../router";
import { Chat, List } from "./Strange";

interface SessionChanges {
  files: { path: string; status: string; additions: number; deletions: number; patch?: string }[];
  commits: { sha: string; subject: string; author: string; date: string }[];
  pr?: string;
  branch?: string;
}

// Sessions are Claude Code in kamar: an agent with every permission in a worktree of its own, on the server or one of
// the user's computers, for one-off work such as a review or an investigation.
export function Sessions({ id }: { id?: string }) {
  return (
    <div className={"strange" + (id ? " chatting" : "")}>
      <List id={id} kind="session" />
      {id && id !== "new" ? <Session id={id} key={id} /> : <NewSession />}
    </div>
  );
}

function prOf(url?: string) {
  const m = url ? /github\.com\/([^/]+)\/([^/]+)\/pull\/(\d+)/.exec(url) : null;
  return m ? { page: `/pulls/${m[1]}/${m[2]}/${m[3]}`, label: "#" + m[3] } : undefined;
}

function Session({ id }: { id: string }) {
  const tab = query("tab") === "changes" ? "changes" : "chat";
  const here = "/sessions/" + id;
  const [publishing, setPublishing] = useState<Conversation>();
  const { data: state, reload } = useData<SessionChanges>(`/sessions/${id}/changes`);
  const files = state?.files.length || 0;

  async function toTask(c: Conversation) {
    try {
      const out = await api<{ id: string }>(`/sessions/${c.id}/task`, {});
      changed();
      toast(t("sessions.madeTask"), { open: () => navigate("/tasks/" + out.id) });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }

  function discard(c: Conversation) {
    later(t("sessions.discarding"), async () => {
      await api(`/sessions/${c.id}/discard`, {});
      changed();
      navigate("/sessions", true);
    });
  }

  return (
    <>
      <Chat
        id={id}
        hint={t("sessions.placeholder")}
        header={(c) => {
          const pr = prOf(c.pr);
          return (
            <>
              <div className="seg" role="tablist">
                <button className={tab === "chat" ? "on" : ""} onClick={() => navigate(here, true)}>
                  <MessagesSquare size={13} /> <span className="ss-tab-label">{t("sessions.tabChat")}</span>
                </button>
                <button
                  className={tab === "changes" ? "on" : ""}
                  onClick={() => {
                    reload();
                    navigate(here + "?tab=changes", true);
                  }}
                >
                  <GitCompareArrows size={13} /> <span className="ss-tab-label">{t("pull.tabChanges")}</span> {files > 0 && <span className="n">{files}</span>}
                </button>
              </div>
              {pr ? (
                <a className="btn small" {...link(pr.page)}>
                  <GitPullRequestDraft size={13} /> {pr.label}
                </a>
              ) : (
                <button className="btn small primary ss-publish-btn" disabled={c.busy} onClick={() => setPublishing(c)} title={t("sessions.publishHint")}>
                  <GitPullRequest size={13} /> <span className="ss-publish-label">{t("sessions.publish")}</span>
                </button>
              )}
            </>
          );
        }}
        menu={(c, close) => (
          <>
            <button role="menuitem" onClick={() => { close(); toTask(c); }}>
              <LayoutGrid size={13} /> {t("sessions.toTask")}
            </button>
            {!c.archived && (
              <button role="menuitem" className="danger" disabled={c.busy} onClick={() => { close(); discard(c); }}>
                <Trash2 size={13} /> {t("sessions.discard")}
              </button>
            )}
          </>
        )}
        pane={tab === "changes" ? (c) => <Changes c={c} state={state} /> : undefined}
        strip={(c) => <Where c={c} />}
      />
      {publishing && (
        <Publish
          c={publishing}
          onClose={() => setPublishing(undefined)}
          onDone={() => {
            setPublishing(undefined);
            reload();
          }}
        />
      )}
    </>
  );
}

// Where says where a session runs and on what branch, under its title.
function Where({ c }: { c: ConversationLine }) {
  const base = (c.base || "").replace(/^origin\//, "");
  return (
    <div className="ss-where">
      <span>
        <FolderGit2 size={13} /> {c.repo}
      </span>
      <span>
        <GitBranch size={13} /> <span className="mono">{c.branch || "kamar/session-" + c.id}</span>
        {base && <span className="faint"> ← {base}</span>}
      </span>
      <span className="faint">{c.machine || t("where.server")}</span>
      {c.untrusted && (
        <span className="ss-untrusted" title={t("sessions.untrustedHint")}>
          <ShieldAlert size={13} /> {t("sessions.untrusted")}
        </span>
      )}
    </div>
  );
}

function Changes({ c, state }: { c: Conversation; state?: SessionChanges }) {
  if (!state)
    return (
      <div className="cd-loading">
        <Skeleton rows={10} />
      </div>
    );
  if (state.files.length === 0 && state.commits.length === 0)
    return (
      <div className="empty">
        <GitCompareArrows size={22} className="faint" />
        <div className="desc">{c.busy ? t("sessions.noChangesYet") : t("sessions.noChanges")}</div>
      </div>
    );
  const gh = c.repo?.includes("/") ? c.repo : undefined;
  const commits = state.commits.map((m) => ({ sha: m.sha, message: m.subject, author: m.author, date: m.date }));
  const head = state.commits[state.commits.length - 1]?.sha || c.updated;
  return (
    <ChangesView
      files={state.files as never}
      commits={commits}
      viewedKey={`kamar:viewed:session:${c.id}@${head}`}
      commitURL={gh && c.pr ? (sha) => `https://github.com/${gh}/commit/${sha}` : undefined}
    />
  );
}

// Publish opens the session's branch as a draft pull request.
function Publish({ c, onClose, onDone }: { c: Conversation; onClose: () => void; onDone: () => void }) {
  const asked = c.messages.filter((m) => m.role === "user").map((m) => m.text);
  const [title, setTitle] = useState(c.title || "");
  const [body, setBody] = useState(asked.join("\n\n"));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  async function publish() {
    setBusy(true);
    setError(undefined);
    try {
      const out = await api<{ pr?: string; state?: string }>(`/sessions/${c.id}/publish`, { title, body });
      changed();
      toast(out.pr ? t("sessions.published") : t("sessions.publishing"), out.pr ? { sub: out.pr } : {});
      onDone();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()} onKeyDown={(e) => e.key === "Escape" && onClose()}>
      <div className="dialog" role="dialog" aria-label={t("sessions.publish")}>
        <div className="dialog-head">
          <span>{c.title}</span>
          <span className="faint">›</span>
          <span style={{ color: "var(--text)" }}>{t("sessions.publish")}</span>
          <button className="icon-btn close" onClick={onClose} aria-label={t("common.close")}>
            <X size={15} />
          </button>
        </div>
        <div className="dialog-body ss-publish">
          <input className="input" autoFocus value={title} onChange={(e) => setTitle(e.target.value)} placeholder={t("sessions.prTitle")} />
          <textarea className="input" rows={8} value={body} onChange={(e) => setBody(e.target.value)} placeholder={t("sessions.prBody")} />
          <div className="faint ss-note">{t("sessions.publishNote")}</div>
          {error && <div className="error">{error}</div>}
        </div>
        <div className="dialog-foot">
          <div className="right">
            <button className="btn quiet" onClick={onClose}>
              {t("common.cancel")}
            </button>
            <button className="btn primary" disabled={busy || !title.trim()} onClick={publish}>
              <GitPullRequestDraft size={13} /> {t("sessions.openDraft")}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

// NewSession starts a session: on which repository, from which branch or pull request, where, and the first message.
function NewSession() {
  const project = useProject();
  const { data: status } = useData<Status>(scoped("/status", project));
  const { data: me } = useData<{ machine?: string }>("/me");
  const repos = status?.repos || [];
  const [repo, setRepo] = useState<string>();
  const chosen = repo ?? repos[0]?.repo ?? "";
  const [from, setFrom] = useState<"branch" | "pull">(query("pull") ? "pull" : "branch");
  const [base, setBase] = useState("");
  const [pull, setPull] = useState(query("pull") || "");
  const [where, setWhere] = useState<string>();
  const machine = where ?? me?.machine ?? "";
  const [model, setModel] = useState({ model: "", effort: "" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const { data: pulls } = useData<PullLine[]>(from === "pull" && chosen ? `/pulls?state=open&limit=100&repo=${encodeURIComponent(chosen)}` : null);

  async function start(text: string, _attached: Attached[]) {
    if (!chosen) return;
    setBusy(true);
    setError(undefined);
    try {
      const c = await api<ConversationLine>("/sessions", {
        repo: chosen,
        text,
        machine: machine || "server",
        model: model.model,
        effort: model.effort,
        ...(from === "pull" ? { pull } : base.trim() ? { base: base.trim() } : {}),
      });
      changed();
      navigate("/sessions/" + c.id, true);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }

  const untrusted = from === "pull" && !!pull && !pulls?.find((p) => p.pull === pull)?.task;
  return (
    <div className="chat">
      <Topbar crumbs={[{ to: "/sessions", label: t("nav.sessions") }, t("sessions.new")]} back="/sessions" />
      <div className="chat-scroll">
        <div className="chat-blank ss-blank">
          <div className="ss-mark">
            <SquareTerminal size={22} />
          </div>
          <h2>{t("sessions.new")}</h2>
          <p>{t("sessions.about")}</p>
          {status && repos.length === 0 ? (
            <div className="muted">{t("task.noRepos")}</div>
          ) : (
            <div className="ss-form">
              <div className="ss-row">
                <span className="ss-label">{t("sessions.repo")}</span>
                <label className="pill">
                  <Box size={13} />
                  <select value={chosen} onChange={(e) => { setRepo(e.target.value); setPull(""); }}>
                    {repos.map((r) => (
                      <option key={r.repo}>{r.repo}</option>
                    ))}
                  </select>
                </label>
              </div>
              <div className="ss-row">
                <span className="ss-label">{t("sessions.from")}</span>
                <div className="ss-from">
                  <div className="seg">
                    <button className={from === "branch" ? "on" : ""} onClick={() => setFrom("branch")}>
                      <GitBranch size={13} /> {t("sessions.fromBranch")}
                    </button>
                    <button className={from === "pull" ? "on" : ""} onClick={() => setFrom("pull")}>
                      <GitPullRequest size={13} /> {t("sessions.fromPull")}
                    </button>
                  </div>
                  {from === "branch" ? (
                    <label className="pill">
                      <input placeholder={t("task.baseHint")} value={base} onChange={(e) => setBase(e.target.value)} />
                    </label>
                  ) : (
                    <label className="pill ss-pull">
                      <select value={pull} onChange={(e) => setPull(e.target.value)}>
                        <option value="">{pulls ? (pulls.length ? t("sessions.choosePull") : t("sessions.noPulls")) : "…"}</option>
                        {pulls?.map((p) => (
                          <option key={p.pull} value={p.pull}>
                            #{p.pull.split("#")[1]} {p.title}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                </div>
              </div>
              <div className="ss-row">
                <span className="ss-label">{t("sessions.where")}</span>
                <MachinePicker value={machine} onChange={setWhere} />
              </div>
              {untrusted && (
                <div className="ss-untrusted-note">
                  <ShieldAlert size={13} /> {t("sessions.untrustedHint")}
                </div>
              )}
            </div>
          )}
          {error && <div className="error" style={{ marginTop: 14 }}>{error}</div>}
        </div>
      </div>
      <Composer
        busy={busy}
        storeKey="session:new"
        onSend={(text, attached) => (from === "pull" && !pull ? setError(t("sessions.choosePull")) : start(text, attached))}
        model={model.model}
        effort={model.effort}
        onModel={(m, e) => setModel({ model: m, effort: e })}
        placeholder={t("sessions.firstHint")}
      />
    </div>
  );
}
