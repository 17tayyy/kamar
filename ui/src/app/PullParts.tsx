import { CircleCheck, CircleDot, CircleMinus, CircleX, Sparkles, TriangleAlert } from "lucide-react";
import { useState, type KeyboardEvent } from "react";
import { Markdown } from "~/components/work/Markdown";
import { Avatar } from "~/components/work/People";
import { checkState, type Activity } from "~/components/work/PullActivity";
import { act } from "~/data/act";
import { again, api, useData } from "~/data/api";
import { draftOf, giveBack, setDraft, useDraft } from "~/data/drafts";
import type { Change } from "~/data/live";
import { pullWork, workPath, type Work } from "~/data/whole";
import { t, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { plain as unmarked } from "~/work/fold";
import { ago } from "~/work/format";
import { focus, mainButton, plainButton } from "./look";
import { actPath } from "./land";
import { box, field, H3, item, Point, prose } from "./WorkParts";

// What GitHub has of the pull request of a work: its checks, whether it has conflicts, and what people say of it.

type Pull = NonNullable<Work["pull"]>;

export const activityPath = (pull: string) => `/pulls/${pullWork(pull)}/activity`;

const checks = {
  ok: [CircleCheck, "text-app-green"],
  fail: [CircleX, "text-app-red"],
  running: [CircleDot, "text-app-on"],
  skip: [CircleMinus, "text-app-mut"],
} as const;

// OnGitHub are the checks of GitHub by their name, and its conflicts.
export function OnGitHub({ pull }: { pull: Pull }) {
  const { data } = useData<Activity>(activityPath(pull.pull));
  if (!data) return null;
  const conflicts = data.state?.mergeable_state === "dirty" || data.state?.mergeable === false;
  if (!data.checks?.length && !conflicts && !data.checks_forbidden) return null;
  return (
    <section data-github="">
      <H3>{t("prs.onGitHub")}</H3>
      {conflicts && (
        <Point color="text-app-amber" icon={TriangleAlert}>
          {t("prs.conflicts")}
        </Point>
      )}
      {data.checks_forbidden && <p className="text-app-mut">{t("inbox.ci.forbidden")}</p>}
      {!!data.checks?.length && (
        <div className={box}>
          {data.checks.map((c) => {
            const state = checkState(c);
            const [Icon, color] = checks[state];
            const inside = (
              <>
                <Icon className={cn("size-4 shrink-0", color)} />
                <span className="min-w-0 flex-1 truncate font-medium">{c.name}</span>
                <span className="shrink-0 text-app-mut text-app-xs">{t(`prs.check.${state}`)}</span>
              </>
            );
            return c.url ? (
              <a className={cn(item, "hover:bg-app-hov", focus)} href={c.url} key={c.name} rel="noreferrer" target="_blank">
                {inside}
              </a>
            ) : (
              <div className={item} key={c.name}>
                {inside}
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}

// AskBrief asks kamar to brief a pull request where it does not on its own.
export function AskBrief({ id, pull }: { id: string; pull: Pull }) {
  if (pull.brief_asked)
    return (
      <p className="text-app-mut" role="status">
        {t("prs.briefing")}
      </p>
    );
  if (pull.brief_status !== "ask" && pull.brief_status !== "failed") return null;
  const change: Change = (path, data) => {
    const work = data as Work;
    return path === workPath(id) && work.pull ? { ...work, pull: { ...work.pull, brief_asked: true } } : data;
  };
  return (
    <div className="my-3 flex flex-wrap items-center gap-x-3 gap-y-2">
      <button className={cn(plainButton, focus)} data-brief="" onClick={() => void act(() => api(`/pulls/${pullWork(pull.pull)}/brief`, {}), { change })} type="button">
        <Sparkles />
        {t("prs.brief")}
      </button>
      {pull.brief_status === "ask" && <span className="text-app-mut text-app-sm">{t("prs.briefWhy")}</span>}
    </div>
  );
}

interface Said {
  author: string;
  at: string;
  body?: string;
  did?: Key;
  where?: string;
}

const did = (state: string): Key | undefined => (["APPROVED", "CHANGES_REQUESTED", "DISMISSED"].includes(state) ? (`prs.talk.said.${state}` as Key) : undefined);

// saidOf is all that was said of a pull request, in order.
export function saidOf(a: Activity): Said[] {
  const all: Said[] = [
    ...(a.comments || []),
    ...(a.reviews || []).map((r) => ({ author: r.author, at: r.at, body: r.body, did: did(r.state) })).filter((r) => r.body || r.did),
    ...(a.line_comments || []).map((c) => ({ ...c, where: c.path + (c.line ? ":" + c.line : "") })),
  ];
  return all.sort((x, y) => Date.parse(x.at) - Date.parse(y.at));
}

// Talk is the conversation of a pull request, and what the user adds to it: a comment, their approval, or what they want
// changed. What they write waits in its draft until GitHub has it.
export function Talk({ pull, own }: { pull: Pull; own: boolean }) {
  const path = activityPath(pull.pull);
  const { data, error } = useData<Activity>(path);
  const key = "talk:" + pull.pull;
  const text = useDraft(key);
  const [busy, setBusy] = useState(false);
  const open = pull.state === "open" || pull.state === "draft";
  const send = async (action: "comment" | "approve" | "request_changes", says: Key) => {
    const body = draftOf(key).trim();
    if (busy || (!body && action !== "approve")) return;
    setBusy(true);
    setDraft(key, "");
    const now = new Date().toISOString();
    const change: Change = (at, was) => {
      if (at !== path) return was;
      const a = was as Activity;
      if (action === "comment") return { ...a, comments: [...(a.comments || []), { author: "", body, at: now }] };
      return { ...a, reviews: [...(a.reviews || []), { author: "", body, at: now, state: action === "approve" ? "APPROVED" : "CHANGES_REQUESTED" }] };
    };
    const took = await act(() => api(actPath(pull.pull), { action, body }), { change, says: t(says), sub: unmarked(pull.title) });
    if (!took && body) giveBack(key, body);
    setBusy(false);
  };
  const comment = () => void send("comment", "prs.talk.sent");
  const said = data ? saidOf(data) : [];
  return (
    <div data-talk="">
      {!data && error && (
        <p className="flex flex-wrap items-center gap-2 text-app-mut" role="alert">
          <span className="wrap-anywhere">{error}</span>
          <button className={cn(plainButton, focus)} onClick={() => again(path)} type="button">
            {t("gate.retry")}
          </button>
        </p>
      )}
      {data && !said.length && <p className="py-2 text-app-mut">{t("prs.talk.none")}</p>}
      {said.map((s, i) => (
        <article className="border-app-line border-t py-3 first:border-t-0 first:pt-0" key={i}>
          <p className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-app-mut text-app-sm">
            {s.author && <Avatar name={s.author} size={18} />}
            <b className="font-medium text-app-fg">{s.author || t("act.you")}</b>
            {s.did && <span>{t(s.did)}</span>}
            <span>{ago(s.at)}</span>
            {s.where && <span className="min-w-0 truncate font-mono text-app-xs">{s.where}</span>}
          </p>
          {s.body && <Markdown className={cn(prose, "mt-1.5")} text={s.body} />}
        </article>
      ))}
      <textarea
        aria-label={t("prs.talk.hint")}
        className={cn(field, "mt-3")}
        onChange={(e) => setDraft(key, e.target.value)}
        onKeyDown={(e: KeyboardEvent) => {
          if (e.key !== "Enter" || e.nativeEvent.isComposing || !(e.metaKey || e.ctrlKey)) return;
          e.preventDefault();
          comment();
        }}
        placeholder={t("prs.talk.hint")}
        rows={3}
        value={text}
      />
      <div className="mt-2 mb-5 flex flex-wrap gap-2">
        <button className={cn(mainButton, focus)} data-talk-does="comment" disabled={busy || !text.trim()} onClick={comment} type="button">
          {t("prs.talk.send")}
        </button>
        {open && !own && (
          <>
            <button className={cn(plainButton, focus)} data-talk-does="approve" disabled={busy} onClick={() => void send("approve", "prs.talk.approved")} type="button">
              {t("prs.talk.approve")}
            </button>
            <button
              className={cn(plainButton, focus)}
              data-talk-does="changes"
              disabled={busy || !text.trim()}
              onClick={() => void send("request_changes", "detail.changesOnGitHub")}
              type="button"
            >
              {t("prs.talk.changes")}
            </button>
          </>
        )}
      </div>
    </div>
  );
}
