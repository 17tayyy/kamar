import { Check, CircleDot, CircleX, ExternalLink, GitMerge, ListStart, Loader, MessageSquare, ThumbsUp, Timer, TriangleAlert, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Select } from "~/components/work/Select";
import { act as tell } from "~/data/act";
import { api } from "~/data/api";
import type { Change } from "~/data/live";
import type { PullLine, WaitsTurn } from "~/data/work";
import { ago } from "~/work/format";
import { firstText } from "~/work/pull";
import { pullPath } from "~/work/review";
import { t } from "~/i18n";
import { Markdown } from "~/components/work/Markdown";
import { Avatar } from "~/components/work/People";
import { Button } from "~/components/ui/button";
import { cn } from "~/lib/utils";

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

// shown is the pull request, its line in the lists and its activity once kamar has done the action.
function shown(path: string, action: string, method = "squash"): Change | undefined {
  const activity: Record<string, (a: Activity) => Activity> = {
    merge: (a) => ({ ...a, state: { ...a.state, state: "merged" } }),
    ready: (a) => ({ ...a, state: { ...a.state, draft: false } }),
    close: (a) => ({ ...a, state: { ...a.state, state: "closed" } }),
    reopen: (a) => ({ ...a, state: { ...a.state, state: "open" } }),
    automerge: (a) => ({ ...a, automerge: method }),
    automerge_off: (a) => ({ ...a, automerge: undefined }),
  };
  const states: Record<string, PullLine["state"]> = { merge: "merged", ready: "open", close: "closed", reopen: "open" };
  if (!activity[action]) return undefined;
  const state = states[action];
  const moved = (p: PullLine): PullLine => ({ ...p, state, merged: state === "merged" ? new Date().toISOString() : p.merged });
  return (at, data) => {
    if (!data) return data;
    if (at === path + "/activity") return activity[action](data as Activity);
    if (!state) return data;
    if (at === path) return moved(data as PullLine);
    if (at.split("?")[0] !== "/pulls" || !Array.isArray(data)) return data;
    const is = (p: PullLine) => pullPath(p.pull) === path;
    return (data as PullLine[]).some(is) ? (data as PullLine[]).map((p) => (is(p) ? moved(p) : p)) : data;
  };
}

function act(path: string, action: string, extra: { method?: string; sha?: string; body?: string } = {}, done?: string) {
  return tell(() => api(path + "/act", { action, ...extra }), { change: shown(path, action, extra.method), says: done });
}

export function checkState(c: CheckRun): "ok" | "fail" | "running" | "skip" {
  if (c.status !== "completed") return "running";
  if (c.conclusion === "success") return "ok";
  if (c.conclusion === "skipped" || c.conclusion === "neutral") return "skip";
  return "fail";
}

function CheckIcon({ c }: { c: CheckRun }) {
  const s = checkState(c);
  if (s === "ok") return <Check size={13} className="text-success-foreground" />;
  if (s === "fail") return <CircleX size={13} className="text-destructive-foreground" />;
  if (s === "running") return <Loader size={13} className="animate-spin text-warning-foreground" />;
  return <CircleDot size={13} className="text-muted-foreground" />;
}

// Checks is the pull request's checks, with how many pass.
export function Checks({ checks }: { checks: CheckRun[] }) {
  const [open, setOpen] = useState(false);
  if (!checks.length) return <span className="text-muted-foreground">{t("pull.noChecks")}</span>;
  const fail = checks.filter((c) => checkState(c) === "fail").length;
  const running = checks.filter((c) => checkState(c) === "running").length;
  const ok = checks.filter((c) => checkState(c) === "ok").length;
  return (
    <div className="[&_ul]:mx-0 [&_ul]:mt-1.5 [&_ul]:mb-0 [&_ul]:p-0 [&_ul]:list-none [&_ul]:text-xs [&_li]:flex [&_li]:items-center [&_li]:gap-1.5 [&_li]:px-0 [&_li]:py-0.5 [&_li]:min-w-0">
      <button className="inline-flex items-center gap-1.5 p-0 border-0 bg-transparent text-foreground text-xs" onClick={() => setOpen(!open)}>
        {fail ? (
          <CircleX size={13} className="text-destructive-foreground" />
        ) : running ? (
          <Loader size={13} className="animate-spin text-warning-foreground" />
        ) : (
          <Check size={13} className="text-success-foreground" />
        )}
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

// Actions are what the user can do on the pull request now, in a row, or one under the other in a narrow panel.
// One that waits for its turn to catch up with its base can be asked to merge all the same, which puts it next, also when
// it already merges once it is ready.
export function PullActions({ path, a, base, stacked, turn }: { path: string; a?: Activity; base: string; stacked?: boolean; turn?: WaitsTurn }) {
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
  const hint = st.state === "open" && !turn ? mergeHints[st.draft ? "draft" : st.mergeable_state] : "";
  return (
    <div className={cn("flex", stacked ? "flex-col items-stretch gap-2" : "flex-row items-center gap-2.5 max-md:flex-wrap")}>
      {hint && (
        <div
          className={cn(
            "flex items-center gap-1.5 text-muted-foreground text-xs leading-[1.4] " +
              (st.mergeable_state === "clean" ? "text-success-foreground" : st.mergeable_state === "dirty" ? "text-destructive-foreground" : ""),
          )}
        >
          {st.mergeable_state === "dirty" ? <TriangleAlert size={13} /> : null}
          {t(hint as never, { base })}
        </div>
      )}
      {st.state === "open" && st.draft && (
        <Button disabled={busy} onClick={() => run("ready", {}, t("pull.done.ready"))}>
          <Check size={13} /> {sure === "ready" ? t("pull.sure") : t("pull.ready")}
        </Button>
      )}
      {st.state === "open" && !st.draft && (
        <div className={cn("flex gap-1.5", stacked && "flex-wrap [&>button]:max-w-none [&>button]:grow [&>button]:gap-1.5 [&>button]:px-2")}>
          <Button disabled={busy || st.mergeable_state === "dirty"} onClick={() => run("merge", { method, sha: st.head_sha }, t("pull.done.merge"))}>
            <GitMerge size={13} /> {sure === "merge" ? t("pull.sureMerge") : t(("pull.merge." + method) as never)}
          </Button>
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
      {st.state === "open" && turn && a.automerge && (
        <Button variant="outline" disabled={busy} onClick={() => act(path, "automerge", { method: a.automerge }, firstText(turn))} title={firstText(turn)}>
          <ListStart size={13} /> {t("pull.turn.next")}
        </Button>
      )}
      {st.state === "open" &&
        (a.automerge ? (
          <Button variant="outline" disabled={busy} onClick={() => act(path, "automerge_off", {}, t("pull.autoOff"))} title={t("pull.autoOnHint")}>
            <Timer size={13} /> {t("pull.autoOn")}
          </Button>
        ) : (
          <Button
            variant="outline"
            disabled={busy || (st.mergeable_state === "dirty" && !turn)}
            onClick={() => act(path, "automerge", { method }, turn ? firstText(turn) : t("pull.autoSet"))}
            title={turn ? firstText(turn) : t("pull.autoHint")}
          >
            <Timer size={13} /> {t("pull.auto")}
          </Button>
        ))}
      {st.state === "open" && (
        <Button variant="destructive-ghost" disabled={busy} onClick={() => run("close", {}, t("pull.done.close"))}>
          <X size={13} /> {sure === "close" ? t("pull.sure") : t("pull.close")}
        </Button>
      )}
      {st.state === "closed" && !st.merged && (
        <Button variant="outline" disabled={busy} onClick={() => run("reopen", {}, t("pull.done.reopen"))}>
          {sure === "reopen" ? t("pull.sure") : t("pull.reopen")}
        </Button>
      )}
    </div>
  );
}

const reviewTone: Record<string, string> = { APPROVED: "text-success-foreground", CHANGES_REQUESTED: "text-destructive-foreground" };

// Reviews is who approved the pull request or asked for changes, each by their latest review.
export function Reviews({ reviews }: { reviews: ReviewItem[] }) {
  const latest = new Map<string, ReviewItem>();
  for (const r of reviews) if (r.state !== "COMMENTED" || !latest.has(r.author)) latest.set(r.author, r);
  if (!latest.size) return <span className="text-muted-foreground">{t("pull.noReviews")}</span>;
  return (
    <div className="flex flex-col gap-1 text-xs">
      {[...latest.values()].map((r) => (
        <span key={r.author} className="flex flex-wrap items-center gap-x-1">
          <Avatar name={r.author} />
          <span className="font-medium text-foreground">{r.author}</span>
          <span className={reviewTone[r.state] || "text-muted-foreground"}>{t(("pull.review." + r.state) as never)}</span>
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
    <div className="flex flex-col gap-3">
      {a.state.body && (
        <div className="px-3.5 py-3 rounded-lg bg-popover border">
          <div className="flex items-center gap-2 mb-1.5 text-xs">
            <span className="font-medium text-foreground">{t("pull.description")}</span>
          </div>
          <div className="min-w-0 text-sm leading-[1.7]">
            <Markdown text={a.state.body} />
          </div>
        </div>
      )}
      {items.length === 0 && <p className="text-muted-foreground">{t("pull.noComments")}</p>}
      {items.map((it, i) => (
        <div className="px-3.5 py-3 rounded-lg bg-popover border" key={i}>
          <div className="flex items-center gap-2 mb-1.5 text-xs">
            <Avatar name={it.author} />
            <span className="font-medium text-foreground">{it.author}</span>
            {it.kind === "APPROVED" && (
              <span className="inline-flex h-5 max-w-full items-center gap-1 truncate rounded-md border px-1.5 font-medium text-2xs text-success-foreground">
                {t("pull.review.APPROVED")}
              </span>
            )}
            {it.kind === "CHANGES_REQUESTED" && (
              <span className="inline-flex h-5 max-w-full items-center gap-1 truncate rounded-md border px-1.5 font-medium text-2xs text-destructive-foreground">
                {t("pull.review.CHANGES_REQUESTED")}
              </span>
            )}
            {it.where && (
              <a className="font-mono text-muted-foreground text-xs" href={it.link} target="_blank" rel="noreferrer">
                {it.where}
              </a>
            )}
            <span className="text-muted-foreground">{ago(it.at)}</span>
          </div>
          {it.body && (
            <div className="min-w-0 text-sm leading-[1.7]">
              <Markdown text={it.body} />
            </div>
          )}
        </div>
      ))}
      <div className="[&_textarea]:resize-y [&_textarea]:text-sm">
        <textarea
          className="min-h-24 w-full min-w-0 rounded-lg border border-input bg-popover px-3 py-2 leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
          rows={4}
          placeholder={t("pull.commentHint")}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        <div className="flex items-center gap-1.5 mt-2 text-xs [&_a]:inline-flex [&_a]:items-center [&_a]:gap-1 max-md:flex-wrap">
          <a className="text-muted-foreground" href={url} target="_blank" rel="noreferrer">
            <ExternalLink size={12} /> GitHub
          </a>
          <span className="flex-1" />
          <Button variant="ghost-muted" disabled={busy || !text.trim()} onClick={() => send("request_changes", t("pull.done.changes"))}>
            {t("pull.requestChanges")}
          </Button>
          <Button variant="ghost-muted" disabled={busy} onClick={() => send("approve", t("pull.done.approve"))}>
            <ThumbsUp size={13} /> {t("pull.approve")}
          </Button>
          <Button disabled={busy || !text.trim()} onClick={() => send("comment", t("pull.done.comment"))}>
            <MessageSquare size={13} /> {t("pull.comment")}
          </Button>
        </div>
      </div>
    </div>
  );
}
