import { Check, CircleDot, CircleX, ExternalLink, GitMerge, Loader, MessageSquare, ThumbsUp, Timer, TriangleAlert, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Select } from "./Select";
import { api, changed } from "../api";
import { ago } from "../format";
import { t } from "../i18n";
import { Markdown } from "./Markdown";
import { Avatar } from "./People";
import { toast } from "./Toast";

// What GitHub says of a pull request beyond its brief: whether it can be merged and why not, its checks, reviews
// and comments; and the actions on it, from merging to commenting.

export interface PullState {
  body: string;
  draft: boolean;
  state: string;
  merged: boolean;
  mergeable: boolean | null;
  mergeable_state: string;
  head_sha: string;
}

export interface CheckRun {
  name: string;
  status: string;
  conclusion?: string;
  url?: string;
}

export interface ReviewItem {
  author: string;
  state: string;
  body?: string;
  at: string;
}

export interface Activity {
  state: PullState;
  checks: CheckRun[];
  reviews: ReviewItem[];
  comments: { author: string; body: string; at: string }[];
  line_comments: { author: string; body: string; path: string; line?: number; at: string; url: string }[];
  // automerge is how kamar merges it once it is ready, when the user asked it to.
  automerge?: string;
  // checks_forbidden says GitHub would not let kamar read its CI.
  checks_forbidden?: boolean;
}

async function act(path: string, action: string, extra: object = {}, done?: string) {
  try {
    await api(path + "/act", { action, ...extra });
    changed();
    if (done) toast(done);
    return true;
  } catch (e) {
    toast((e as Error).message, { kind: "error" });
    return false;
  }
}

export function checkState(c: CheckRun): "ok" | "fail" | "running" | "skip" {
  if (c.status !== "completed") return "running";
  if (c.conclusion === "success") return "ok";
  if (c.conclusion === "skipped" || c.conclusion === "neutral") return "skip";
  return "fail";
}

function CheckIcon({ c }: { c: CheckRun }) {
  const s = checkState(c);
  if (s === "ok") return <Check size={13} color="var(--green)" />;
  if (s === "fail") return <CircleX size={13} color="var(--red)" />;
  if (s === "running") return <Loader size={13} color="var(--yellow)" className="spin" />;
  return <CircleDot size={13} className="faint" />;
}

// Checks is the pull request's checks, with how many pass.
export function Checks({ checks }: { checks: CheckRun[] }) {
  const [open, setOpen] = useState(false);
  if (!checks.length) return <span className="faint">{t("pull.noChecks")}</span>;
  const fail = checks.filter((c) => checkState(c) === "fail").length;
  const running = checks.filter((c) => checkState(c) === "running").length;
  const ok = checks.filter((c) => checkState(c) === "ok").length;
  return (
    <div className="pa-checks">
      <button className="pa-checks-sum" onClick={() => setOpen(!open)}>
        {fail ? <CircleX size={13} color="var(--red)" /> : running ? <Loader size={13} color="var(--yellow)" className="spin" /> : <Check size={13} color="var(--green)" />}
        {fail ? t("pull.checksFail", { n: fail, of: checks.length }) : running ? t("pull.checksRunning", { n: running }) : t("pull.checksOk", { n: ok })}
      </button>
      {(open || fail > 0) && (
        <ul>
          {checks.map((c, i) => (
            <li key={i}>
              <CheckIcon c={c} />
              {c.url ? (
                <a href={c.url} target="_blank" rel="noreferrer">
                  {c.name}
                </a>
              ) : (
                <span>{c.name}</span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

const mergeHints: Record<string, string> = {
  dirty: "pull.state.dirty",
  blocked: "pull.state.blocked",
  behind: "pull.state.behind",
  unstable: "pull.state.unstable",
  clean: "pull.state.clean",
  has_hooks: "pull.state.clean",
  unknown: "pull.state.unknown",
  draft: "pull.state.draft",
};

// Actions are what the user can do on the pull request now, from the side panel.
export function PullActions({ path, a, base }: { path: string; a?: Activity; base: string }) {
  const [method, setMethod] = useState(() => {
    try {
      return localStorage.getItem("kamar:merge-method") || "squash";
    } catch {
      return "squash";
    }
  });
  const [sure, setSure] = useState<string>();
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!sure) return;
    const timer = window.setTimeout(() => setSure(undefined), 4000);
    return () => window.clearTimeout(timer);
  }, [sure]);
  if (!a) return null;
  const st = a.state;
  const run = async (action: string, extra: object, done: string) => {
    if (sure !== action) {
      setSure(action);
      return;
    }
    setSure(undefined);
    setBusy(true);
    await act(path, action, extra, done);
    setBusy(false);
  };
  const hint = st.state === "open" ? mergeHints[st.draft ? "draft" : st.mergeable_state] : "";
  return (
    <div className="pa-actions">
      {hint && (
        <div className={"pa-hint " + (st.mergeable_state === "clean" ? "ok" : st.mergeable_state === "dirty" ? "bad" : "")}>
          {st.mergeable_state === "dirty" ? <TriangleAlert size={13} /> : null}
          {t(hint as never, { base })}
        </div>
      )}
      {st.state === "open" && st.draft && (
        <button className="btn primary" disabled={busy} onClick={() => run("ready", {}, t("pull.done.ready"))}>
          <Check size={13} /> {sure === "ready" ? t("pull.sure") : t("pull.ready")}
        </button>
      )}
      {st.state === "open" && !st.draft && (
        <div className="pa-merge">
          <button className="btn primary" disabled={busy || st.mergeable_state === "dirty"} onClick={() => run("merge", { method, sha: st.head_sha }, t("pull.done.merge"))}>
            <GitMerge size={13} /> {sure === "merge" ? t("pull.sureMerge") : t(("pull.merge." + method) as never)}
          </button>
          <Select
            value={method}
            label={t("pull.mergeMethod")}
            align="right"
            onChange={(m) => {
              setMethod(m);
              try {
                localStorage.setItem("kamar:merge-method", m);
              } catch {
                /* kept for this visit */
              }
            }}
            options={[
              { value: "squash", label: t("pull.method.squash") },
              { value: "merge", label: t("pull.method.merge") },
              { value: "rebase", label: t("pull.method.rebase") },
            ]}
          />
        </div>
      )}
      {st.state === "open" &&
        (a.automerge ? (
          <button className="btn pa-auto on" disabled={busy} onClick={() => act(path, "automerge_off", {}, t("pull.autoOff"))} title={t("pull.autoOnHint")}>
            <Timer size={13} /> {t("pull.autoOn")}
          </button>
        ) : (
          <button
            className="btn pa-auto"
            disabled={busy || st.mergeable_state === "dirty"}
            onClick={() => act(path, "automerge", { method }, t("pull.autoSet"))}
            title={t("pull.autoHint")}
          >
            <Timer size={13} /> {t("pull.auto")}
          </button>
        ))}
      {st.state === "open" && (
        <button className="btn quiet danger" disabled={busy} onClick={() => run("close", {}, t("pull.done.close"))}>
          <X size={13} /> {sure === "close" ? t("pull.sure") : t("pull.close")}
        </button>
      )}
      {st.state === "closed" && !st.merged && (
        <button className="btn" disabled={busy} onClick={() => run("reopen", {}, t("pull.done.reopen"))}>
          {sure === "reopen" ? t("pull.sure") : t("pull.reopen")}
        </button>
      )}
    </div>
  );
}

// Reviews is who approved the pull request or asked for changes, each by their latest review.
export function Reviews({ reviews }: { reviews: ReviewItem[] }) {
  const latest = new Map<string, ReviewItem>();
  for (const r of reviews) if (r.state !== "COMMENTED" || !latest.has(r.author)) latest.set(r.author, r);
  if (!latest.size) return <span className="faint">{t("pull.noReviews")}</span>;
  return (
    <div className="pa-reviews">
      {[...latest.values()].map((r) => (
        <span key={r.author} className="inline">
          <Avatar name={r.author} />
          <span className="strong">{r.author}</span>
          <span className={"faint review-" + r.state.toLowerCase()}>{t(("pull.review." + r.state) as never)}</span>
        </span>
      ))}
    </div>
  );
}

// Conversation is everything said on the pull request, in order, and a way to comment, approve or ask for changes.
export function Conversation({ path, a, url }: { path: string; a?: Activity; url: string }) {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  if (!a) return null;
  type Item = { at: string; author: string; body: string; kind: string; where?: string; link?: string };
  const items: Item[] = [
    ...a.comments.map((c) => ({ ...c, kind: "comment" })),
    ...a.reviews.filter((r) => r.body || r.state !== "COMMENTED").map((r) => ({ at: r.at, author: r.author, body: r.body || "", kind: r.state })),
    ...a.line_comments.map((c) => ({ at: c.at, author: c.author, body: c.body, kind: "line", where: c.path + (c.line ? ":" + c.line : ""), link: c.url })),
  ].sort((x, y) => x.at.localeCompare(y.at));
  const send = async (action: string, done: string) => {
    setBusy(true);
    if (await act(path, action, { body: text }, done)) setText("");
    setBusy(false);
  };
  return (
    <div className="pa-conv">
      {a.state.body && (
        <div className="pa-item">
          <div className="pa-item-head">
            <span className="strong">{t("pull.description")}</span>
          </div>
          <div className="answer">
            <Markdown text={a.state.body} />
          </div>
        </div>
      )}
      {items.length === 0 && <p className="faint">{t("pull.noComments")}</p>}
      {items.map((it, i) => (
        <div className="pa-item" key={i}>
          <div className="pa-item-head">
            <Avatar name={it.author} />
            <span className="strong">{it.author}</span>
            {it.kind === "APPROVED" && <span className="tag tint green">{t("pull.review.APPROVED")}</span>}
            {it.kind === "CHANGES_REQUESTED" && <span className="tag tint red">{t("pull.review.CHANGES_REQUESTED")}</span>}
            {it.where && (
              <a className="mono faint pa-where" href={it.link} target="_blank" rel="noreferrer">
                {it.where}
              </a>
            )}
            <span className="faint">{ago(it.at)}</span>
          </div>
          {it.body && (
            <div className="answer">
              <Markdown text={it.body} />
            </div>
          )}
        </div>
      ))}
      <div className="pa-compose">
        <textarea className="input" rows={4} placeholder={t("pull.commentHint")} value={text} onChange={(e) => setText(e.target.value)} />
        <div className="pa-compose-foot">
          <a className="faint" href={url} target="_blank" rel="noreferrer">
            <ExternalLink size={12} /> GitHub
          </a>
          <span className="grow" />
          <button className="btn quiet" disabled={busy || !text.trim()} onClick={() => send("request_changes", t("pull.done.changes"))}>
            {t("pull.requestChanges")}
          </button>
          <button className="btn quiet" disabled={busy} onClick={() => send("approve", t("pull.done.approve"))}>
            <ThumbsUp size={13} /> {t("pull.approve")}
          </button>
          <button className="btn primary" disabled={busy || !text.trim()} onClick={() => send("comment", t("pull.done.comment"))}>
            <MessageSquare size={13} /> {t("pull.comment")}
          </button>
        </div>
      </div>
    </div>
  );
}
