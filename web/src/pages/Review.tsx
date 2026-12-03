import { ChevronRight, Circle, CircleCheck, CircleDot, ListChecks, RotateCcw, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { api, changed, useLive } from "../api";
import { Chip, type Tone } from "../components/Chip";
import { Kbd } from "../components/Kbd";
import { Skeleton } from "../components/Skeleton";
import { later, toast } from "../components/Toast";
import { ago, shortRepo } from "../format";
import { t, tn, type Key } from "../i18n";
import {
  draftOnly,
  itemOf,
  needsText,
  noticeOf,
  pathOf,
  pending,
  pullPath,
  questionOf,
  questionsOf,
  run,
  splitOf,
  StepFailed,
  stillWaiting,
  titleOf,
  stepsOf,
  tally,
  waitsOf,
  type InboxReview,
  type Outcome,
  type ReviewDecision,
  type ReviewItem,
  type ReviewNotice,
  type ReviewOption,
} from "../review";
import { link, navigate } from "../router";
import type { InboxData, Wait } from "./Inbox";

// The review of the inbox goes on its own page, which the inbox's «Review» opens, and anything else that wants the
// user to go over what waits for them, such as the chat.
export const reviewPath = "/review";

interface Answer {
  state: "ready" | "preparing";
  key: string;
  review?: InboxReview;
  at?: string;
  // left is how many things of the inbox the review left out, past inbox_review.max.
  left?: number;
}

// Kept is what the user did in a review, kept on this device by the review's key, so that leaving and coming back
// finds it where it was.
interface Kept {
  outcomes: Record<string, Outcome>;
  split: string[];
}

const idOf = (d: ReviewDecision) => d.items.join("|") + (d.part ? "|" + d.part : "");

function keptOf(key: string): Kept {
  try {
    const k = JSON.parse(localStorage.getItem("kamar:review:" + key) || "");
    return { outcomes: k.outcomes || {}, split: k.split || [] };
  } catch {
    return { outcomes: {}, split: [] };
  }
}

function keep(key: string, k: Kept) {
  try {
    localStorage.setItem("kamar:review:" + key, JSON.stringify(k));
  } catch {
    // A device that keeps nothing forgets the review when the page closes.
  }
}

function mergeMethod(): string {
  try {
    return localStorage.getItem("kamar:merge-method") || "squash";
  } catch {
    return "squash";
  }
}

function label(o: ReviewOption): string {
  if (o.pd) return o.pd === "change" ? t("pd.change", { instead: o.instead || "" }) : t(o.pd === "keep" ? "pd.keep" : "pd.talk");
  if (o.does === "publish" || o.does === "drop") return t(o.does === "publish" ? "pd.publish" : "pd.drop");
  return o.label || t(("inboxReview.does." + o.does) as Key);
}

function effect(o: ReviewOption): string {
  if (o.pd) return o.pd === "change" ? t(o.ours ? "pd.changeTask" : "pd.changeOther") : t(o.pd === "keep" ? "pd.keepDoes" : "pd.talkDoes");
  return o.effect || t(("inboxReview.effect." + o.does) as Key);
}

// draftOf is the review comment that waits on someone else's pull request of a decision, to ask for changes, as the
// inbox has it now: what «Ask for changes» starts from.
function draftOf(d: ReviewDecision, waits: Map<string, Wait>, now: Wait[]): string | undefined {
  const pull = waitsOf(d, waits).flatMap((w) => (w.kind === "pull" ? [w.pull.pull] : []))[0];
  if (!pull) return undefined;
  for (const w of now) {
    if (w.kind !== "decisions" || w.decisions.pull !== pull) continue;
    const q = w.decisions.questions.find((x) => x.id.startsWith("changes-") && pending(x));
    if (q?.answer?.draft) return q.answer.draft;
  }
  return undefined;
}

function outcomeText(o: Outcome): string {
  if (o.does === "changes" && o.draft) return t("inboxReview.done.draft");
  return t(("inboxReview.done." + o.does) as Key);
}

// Review is the review of the inbox: the decisions an agent prepared from what waits, one at a time, with the keys 1
// to 4 to pick and J and K to move, and what does not need the user beside them. What the inbox held when the page
// opened is what the review is of, until «Redo».
export function Review({ inbox }: { inbox: InboxData }) {
  const [input, setInput] = useState<{ items: ReviewItem[]; notices: ReviewNotice[]; waits: Map<string, Wait> }>();
  const [answer, setAnswer] = useState<Answer>();
  const [error, setError] = useState<string>();
  const [kept, setKept] = useState<Kept>({ outcomes: {}, split: [] });
  const [at, setAt] = useState(0);
  const [writing, setWriting] = useState<{ option: ReviewOption; text: string }>();
  const [sending, setSending] = useState(false);
  const [asideOpen, setAsideOpen] = useState(false);
  // looking says the user went back to a decision once all were taken, in place of the summary.
  const [looking, setLooking] = useState(false);
  const loaded = inbox.ready;

  const snapshot = () => {
    const now = Date.now();
    return {
      items: inbox.waits.map((w) => itemOf(w, now)),
      // What the user already read is not news: marking it read is theirs to do, unlike time passing.
      notices: unreadNotices(inbox).map((n) => noticeOf(n, now)),
      waits: new Map(inbox.waits.map((w) => [w.key, w])),
    };
  };

  useEffect(() => {
    if (loaded && !input) setInput(snapshot());
  }, [loaded]);

  const ask = async (again = false, over = input) => {
    if (!over) return;
    setError(undefined);
    try {
      const a = await api<Answer>("/inbox/review", { items: over.items, notices: over.notices, again });
      setAnswer((was) => (a.state === "preparing" && was?.key === a.key && was.review && !again ? was : a));
      if (a.state === "ready") setKept(keptOf(a.key));
    } catch (e) {
      setError((e as Error).message);
    }
  };

  // again says the next review asked for is to be made anew, as «Redo» asks.
  const again = useRef(false);
  useEffect(() => {
    const anew = again.current;
    again.current = false;
    ask(anew);
  }, [input]);
  const firstKey = answer?.state === "ready" ? answer.key : "";
  useEffect(() => {
    if (!firstKey) return;
    const k = keptOf(firstKey);
    const first = (answer?.review?.decisions || []).findIndex((d) => !k.outcomes[idOf(d)]);
    setAt(Math.max(first, 0));
  }, [firstKey]);

  // While an agent prepares it, the page hears when it is kept, and asks now and then in case it missed that.
  useLive((e) => {
    if (e.type === "inbox-review" && answer?.state === "preparing" && e.data === answer.key) ask();
  });
  useEffect(() => {
    if (answer?.state !== "preparing") return;
    const timer = window.setInterval(() => ask(), 5000);
    return () => window.clearInterval(timer);
  }, [answer?.state, answer?.key]);

  const redo = () => {
    const next = snapshot();
    setAnswer(undefined);
    setAt(0);
    again.current = true;
    setInput(next);
  };

  const review = answer?.state === "ready" ? answer.review : undefined;
  const waits = input?.waits || new Map<string, Wait>();
  // The row of a pull request's decisions goes as a decision for each of its questions, with their own options.
  const queue = useMemo(
    () =>
      (review?.decisions || []).flatMap((d) => {
        const w = d.items.length === 1 ? waits.get(d.items[0]) : undefined;
        if (w?.kind === "decisions") return questionsOf(w.key, w.decisions);
        return kept.split.includes(idOf(d)) ? splitOf(d, waits) : [d];
      }),
    [review, kept.split, waits],
  );
  const now = new Set(inbox.waits.map((w) => w.key));
  const goneElsewhere = (d: ReviewDecision) => loaded && !kept.outcomes[idOf(d)] && (d.part ? !pending(questionOf(d, inbox.waits)) : d.items.every((id) => !now.has(id)));
  const decided = (d: ReviewDecision) => !!kept.outcomes[idOf(d)] || goneElsewhere(d);
  const done = queue.filter(decided).length;
  const current = queue[Math.min(at, Math.max(queue.length - 1, 0))];
  const finished = queue.length > 0 && done === queue.length;
  const fresh = inbox.waits.filter((w) => !waits.has(w.key)).length;
  // Taking the last decision shows the summary, wherever the user went before.
  useEffect(() => {
    if (finished) setLooking(false);
  }, [finished]);

  const save = (next: Kept) => {
    setKept(next);
    if (answer) keep(answer.key, next);
  };
  const decide = (d: ReviewDecision, o: Outcome | undefined) => {
    setKept((k) => {
      const outcomes = { ...k.outcomes };
      if (o) outcomes[idOf(d)] = o;
      else delete outcomes[idOf(d)];
      const next = { ...k, outcomes };
      if (answer) keep(answer.key, next);
      return next;
    });
  };
  const nextPending = (from: number) => {
    for (let i = 1; i <= queue.length; i++) {
      const j = (from + i) % queue.length;
      if (!decided(queue[j]) && j !== from) return j;
    }
    return from;
  };

  const choose = (o: ReviewOption) => {
    if (!current || decided(current)) return;
    if (needsText(o)) {
      setWriting({ option: o, text: (o.does === "changes" && draftOf(current, waits, inbox.waits)) || o.draft || "" });
      return;
    }
    act(current, o, "");
  };

  const act = (d: ReviewDecision, o: ReviewOption, text: string) => {
    // What was done since the page opened, as a pull request of a batch that merged before another failed, is not
    // done again.
    const all = waitsOf(d, waits);
    const targets = loaded && o.does !== "look" ? stillWaiting(all, inbox.waits) : all;
    if (!targets.length) {
      decide(d, { does: o.does, label: label(o) });
      setAt(nextPending(at));
      return;
    }
    let steps;
    try {
      steps = stepsOf(o, targets, text, mergeMethod());
    } catch {
      toast(t("inboxReview.cannot"), { kind: "error", sub: label(o) });
      return;
    }
    if (o.does === "split") {
      save({ ...kept, split: [...kept.split, idOf(d)] });
      return;
    }
    if (o.does === "look") {
      navigate(pathOf(targets[0]));
      return;
    }
    const draft = o.does === "changes" && targets.some(draftOnly);
    const here = at;
    decide(d, { does: o.does, label: label(o), draft });
    setWriting(undefined);
    setAt(nextPending(here));
    if (o.does === "later") return;
    later(
      label(o),
      async () => {
        try {
          await run(steps, api);
          changed();
        } catch (e) {
          decide(d, undefined);
          if (e instanceof StepFailed) {
            const failed = targets.find((w) => w.key === e.item);
            const name = failed ? titleOf(failed) : e.item;
            changed();
            throw new Error(
              e.done.length
                ? t("inboxReview.partly", { n: e.done.length, of: targets.length, what: name, why: e.message })
                : t("inboxReview.failedOn", { what: name, why: e.message }),
            );
          }
          throw e;
        }
      },
      {
        sub: d.title,
        onUndo: () => {
          decide(d, undefined);
          setAt(here);
        },
      },
    );
  };

  const send = async () => {
    if (!writing || !current) return;
    setSending(true);
    try {
      act(current, writing.option, writing.text);
    } finally {
      setSending(false);
    }
  };

  const keys = useRef({ queue, current, choose, at, writing });
  keys.current = { queue, current, choose, at, writing };
  const lastG = useRef(0);
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const el = e.target as HTMLElement;
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      if (document.querySelector(".dialog, .overlay, .ctx-menu, .more-sheet")) return;
      const { queue, current, choose, at, writing } = keys.current;
      if (e.key === "Escape") {
        e.preventDefault();
        if (writing) setWriting(undefined);
        else navigate("/");
        return;
      }
      if (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName)) return;
      const k = e.key.toLowerCase();
      if (k === "g") {
        lastG.current = Date.now();
        return;
      }
      if (Date.now() - lastG.current < 900) return;
      if ((k === "j" || k === "k") && queue.length) {
        e.preventDefault();
        setWriting(undefined);
        setLooking(true);
        setAt(Math.min(queue.length - 1, Math.max(0, at + (k === "j" ? 1 : -1))));
      } else if (/^[1-4]$/.test(k) && current && !writing) {
        const o = current.options[Number(k) - 1];
        if (o) {
          e.preventDefault();
          choose(o);
        }
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const asides = review?.aside || [];
  const preparing = !review && !error && answer?.state !== "ready";
  const pendingItems = input?.items || [];

  return (
    <div className="rv">
      <header className="rv-top">
        <button className="icon-btn rv-close" onClick={() => navigate("/")} aria-label={t("inboxReview.exit")}>
          <X size={18} />
        </button>
        <ListChecks size={16} className="rv-top-icon" />
        <b className="rv-top-title">{t("inboxReview.title")}</b>
        {queue.length > 0 && (
          <>
            <span className="rv-bar" aria-hidden>
              <span style={{ width: (100 * done) / queue.length + "%" }} />
            </span>
            <span className="rv-count">
              <b>{t("inboxReview.progress", { n: done, of: queue.length })}</b> <span className="rv-count-word">{t("inboxReview.decided")}</span>
              {!!answer?.left && <span className="rv-count-word"> · {t("inboxReview.leftN", { n: answer.left })}</span>}
            </span>
          </>
        )}
        <span className="grow" />
        <span className="rv-made faint">
          {review && !review.error && review.written && <>{t("inboxReview.by", { when: ago(review.written) })} · </>}
          {fresh > 0 && <>{tn("inboxReview.newN", fresh)} · </>}
          <button className="rv-link" onClick={redo} disabled={preparing}>
            <RotateCcw size={12} /> {t("inboxReview.redo")}
          </button>
        </span>
        <button className="btn rv-exit" onClick={() => navigate("/")}>
          {t("inboxReview.exit")} <Kbd k="Esc" />
        </button>
      </header>
      {queue.length > 0 && (
        <div className="rv-steps" aria-hidden>
          {queue.map((d, i) => (
            <span key={idOf(d)} className={decided(d) ? "done" : i === at ? "on" : ""} />
          ))}
        </div>
      )}
      <div className="rv-body">
        <aside className="rv-side">
          <div className="rv-side-head">
            {t("inboxReview.needs")} <span>{queue.length || pendingItems.length}</span>
          </div>
          {queue.length > 0
            ? queue.map((d, i) => {
                const o = kept.outcomes[idOf(d)];
                const isDone = decided(d);
                return (
                  <button key={idOf(d)} className={"rv-q" + (i === at ? " on" : "") + (isDone ? " done" : "")} onClick={() => (setWriting(undefined), setLooking(true), setAt(i))}>
                    {isDone ? <CircleCheck size={15} className="rv-q-done" /> : i === at ? <CircleDot size={15} className="rv-q-on" /> : <Circle size={15} className="rv-q-off" />}
                    <span className="rv-q-text">
                      <span className="rv-q-title">{d.title}</span>
                      <span className="rv-q-sub">{o ? outcomeText(o) : goneElsewhere(d) ? t("inboxReview.done.gone") : subOf(d, waits)}</span>
                    </span>
                  </button>
                );
              })
            : pendingItems.map((it) => (
                <div key={it.id} className="rv-q">
                  <Circle size={15} className="rv-q-off" />
                  <span className="rv-q-text">
                    <span className="rv-q-title">{it.title}</span>
                  </span>
                </div>
              ))}
          {!!answer?.left && (
            <a className="rv-left faint" {...link("/")}>
              {t("inboxReview.leftN", { n: answer.left })}
            </a>
          )}
          {asides.length > 0 && (
            <>
              <div className="rv-side-head rv-side-aside">
                {t("inboxReview.aside")} <span>{asides.length}</span>
              </div>
              <ul className="rv-aside">
                {asides.map((a, i) => (
                  <li key={i}>
                    <span className={"rv-dot " + asideTone[a.kind]} />
                    {a.text}
                  </li>
                ))}
              </ul>
            </>
          )}
        </aside>
        <main className="rv-main">
          {inbox.missing.length > 0 && (
            <div className="rv-card">
              <p className="error">{t("inboxReview.missing", { what: inbox.missing.join(", ") })}</p>
            </div>
          )}
          {error && (
            <div className="rv-card">
              <div className="error">{t("inboxReview.failed", { why: error })}</div>
            </div>
          )}
          {review?.error && (
            <div className="rv-card">
              <div className="error">{t("inboxReview.failed", { why: review.error })}</div>
              <button className="btn primary rv-again" onClick={redo}>
                <RotateCcw size={14} /> {t("inboxReview.redo")}
              </button>
            </div>
          )}
          {preparing && (
            <div className="rv-card rv-wait">
              <div className="rv-spin" />
              <h2>{loaded ? t("inboxReview.preparing") : t("common.loading")}</h2>
              {loaded && <p className="faint">{t("inboxReview.preparingSub")}</p>}
              <Skeleton rows={4} />
            </div>
          )}
          {review && !review.error && queue.length === 0 && (
            <div className="rv-card rv-wait">
              <CircleCheck size={22} color="var(--green)" />
              <h2>{t("inboxReview.empty")}</h2>
              <a className="btn" {...link("/")}>
                {t("inboxReview.back")}
              </a>
            </div>
          )}
          {finished && !looking && <Finished queue={queue} kept={kept} waits={waits} now={inbox.waits} />}
          {finished && looking && (
            <div className="rv-card rv-back">
              <button className="rv-link" onClick={() => setLooking(false)}>
                {t("inboxReview.toSummary")}
              </button>
            </div>
          )}
          {current && (!finished || looking) && (
            <DecisionCard
              key={idOf(current)}
              d={current}
              waits={waits}
              position={queue.indexOf(current) + 1}
              of={queue.length}
              outcome={kept.outcomes[idOf(current)]}
              gone={goneElsewhere(current)}
              writing={writing}
              sending={sending}
              onChoose={choose}
              onWrite={(text) => setWriting((w) => w && { ...w, text })}
              onCancel={() => setWriting(undefined)}
              onSend={send}
            />
          )}
          {asides.length > 0 && (
            <div className={"rv-phone-aside" + (asideOpen ? " open" : "")}>
              <button className="rv-phone-aside-head" onClick={() => setAsideOpen((o) => !o)} aria-expanded={asideOpen}>
                <span>
                  <b>{tn("inboxReview.asideN", asides.length)}</b>
                  <span className="faint">{asides.map((a) => a.text).join(" · ")}</span>
                </span>
                <ChevronRight size={16} />
              </button>
              {asideOpen && (
                <ul className="rv-aside">
                  {asides.map((a, i) => (
                    <li key={i}>
                      <span className={"rv-dot " + asideTone[a.kind]} />
                      {a.text}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </main>
      </div>
    </div>
  );
}

// unreadNotices are the notices not read, the newest first; kamar's server keeps as many as kamar.yaml says.
function unreadNotices(inbox: InboxData) {
  return inbox.notices.filter((n) => !inbox.read.has(n.key)).sort((a, b) => b.at.localeCompare(a.at));
}

const asideTone: Record<string, Tone> = { alone: "green", running: "yellow", shipped: "blue", error: "red", other: "gray" };

// subOf is what the queue says under a decision not yet taken: of a pull request, its lines; of a batch, how many.
function subOf(d: ReviewDecision, waits: Map<string, Wait>): string {
  const ws = waitsOf(d, waits);
  if (ws.length > 1) return t("inboxReview.inBatchN", { n: ws.length });
  const w = ws[0];
  if (!w) return "";
  if (w.kind === "pull") return [w.pull.task ? "" : w.pull.author, tn("inboxReview.lines", w.pull.additions + w.pull.deletions)].filter(Boolean).join(" · ");
  if (w.kind === "release") return tn("inboxReview.releasePulls", w.pulls.length);
  return t(("inboxReview.kind." + w.kind) as Key);
}

// tagsOf are the chips over a decision: what it is, its task and how old.
function TagsOf({ d, waits, position, of }: { d: ReviewDecision; waits: Map<string, Wait>; position: number; of: number }) {
  const ws = waitsOf(d, waits);
  const w = ws[0];
  let kind = "";
  if (ws.length > 1 && ws.every((x) => x.kind === "pull")) {
    const authors = new Set(ws.map((x) => (x.kind === "pull" ? x.pull.author : "")));
    const repos = new Set(ws.map((x) => shortRepo(x.repo || "")));
    kind =
      (authors.size === 1 ? t("inboxReview.kind.batchBy", { n: ws.length, who: [...authors][0] }) : t("inboxReview.kind.batch", { n: ws.length })) +
      (repos.size === 1 ? " · " + [...repos][0] : "");
  } else if (ws.length > 1) kind = t("inboxReview.kind.many", { n: ws.length });
  else if (w?.kind === "pull")
    kind = w.pull.task ? t("inboxReview.kind.pullMine", { n: w.pull.pull.split("#")[1] }) : t("inboxReview.kind.pull", { who: w.pull.author, n: w.pull.pull.split("#")[1] });
  else if (w) kind = t(("inboxReview.kind." + w.kind) as Key) + (w.repo ? " · " + shortRepo(w.repo) : "");
  const task = w?.kind === "pull" ? w.pull.task : w?.kind === "ask" || w?.kind === "task" ? w.task.id : undefined;
  return (
    <div className="rv-tags">
      {kind && <span className="rv-kind">{kind}</span>}
      {ws.length > 1 && <span className="faint">{t("inboxReview.inBatch")}</span>}
      {task && ws.length === 1 && <span className="rv-tag mono">{t("inbox.ref.task", { id: task })}</span>}
      {w && ws.length === 1 && w.at && <span className="faint">{ago(w.at)}</span>}
      <span className="faint">· {t("inboxReview.progress", { n: position, of })}</span>
    </div>
  );
}

function DecisionCard({
  d,
  waits,
  position,
  of,
  outcome,
  gone,
  writing,
  sending,
  onChoose,
  onWrite,
  onCancel,
  onSend,
}: {
  d: ReviewDecision;
  waits: Map<string, Wait>;
  position: number;
  of: number;
  outcome?: Outcome;
  gone: boolean;
  writing?: { option: ReviewOption; text: string };
  sending: boolean;
  onChoose: (o: ReviewOption) => void;
  onWrite: (text: string) => void;
  onCancel: () => void;
  onSend: () => void;
}) {
  const ws = waitsOf(d, waits);
  const pulls = ws.flatMap((w) => (w.kind === "pull" ? [w.pull] : []));
  const off = !!outcome || gone;
  const draft = writing?.option.does === "changes" && ws.some(draftOnly);
  const toAgent = writing?.option.does === "changes" && !draft;
  return (
    <article className="rv-card">
      <TagsOf d={d} waits={waits} position={position} of={of} />
      <h1 className="rv-title">{d.title}</h1>
      {(d.summary || ws.length > 1) && (
        <section className="rv-part">
          <h3>{t("inboxReview.what")}</h3>
          {d.summary && <p>{d.summary}</p>}
          {ws.length > 1 && (
            <ul className="rv-batch">
              {pulls.slice(0, 3).map((p) => (
                <li key={p.pull}>
                  <span className="mono faint">#{p.pull.split("#")[1]}</span> {p.title}
                </li>
              ))}
              {ws.length > 3 && <li className="faint">{t("inboxReview.andMore", { n: ws.length - 3 })}</li>}
            </ul>
          )}
        </section>
      )}
      {(d.why || d.facts.length > 0) && (
        <section className="rv-part">
          <h3>{t("inboxReview.why")}</h3>
          {d.why && <p>{d.why}</p>}
          {d.facts.length > 0 && (
            <div className="rv-facts">
              {d.facts.map((f, i) => (
                <Chip key={i} tone={f.tone === "good" ? "green" : f.tone === "bad" ? "red" : "orange"}>
                  {f.text}
                </Chip>
              ))}
            </div>
          )}
        </section>
      )}
      {d.unasked && (
        <div className="rv-unasked">
          <b>{t("inboxReview.unasked")}</b> {d.unasked}
        </div>
      )}
      {d.question && <h2 className="rv-question">{d.question}</h2>}
      {(outcome || gone) && (
        <div className="rv-outcome">
          <CircleCheck size={15} /> {outcome ? outcomeText(outcome) : t("inboxReview.done.gone")}
        </div>
      )}
      {writing ? (
        <div className="rv-write">
          <div className="rv-write-head">
            <b>{label(writing.option)}</b>
            <span className="faint">{draft || writing.option.does === "publish" ? t("pd.draftHint") : toAgent ? t("inboxReview.toAgent") : effect(writing.option)}</span>
          </div>
          <textarea
            className="textarea"
            rows={4}
            autoFocus
            value={writing.text}
            disabled={sending}
            placeholder={writing.option.does === "reply" ? t("inboxReview.replyPlaceholder") : t("inboxReview.changesPlaceholder")}
            onChange={(e) => onWrite(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                e.preventDefault();
                onSend();
              }
            }}
          />
          <div className="rv-write-buttons">
            <button className="btn quiet" onClick={onCancel}>
              {t("common.cancel")}
            </button>
            <button className="btn primary" disabled={sending || !writing.text.trim()} onClick={onSend}>
              {draft ? t("inboxReview.saveDraft") : t("inboxReview.send")}
            </button>
          </div>
        </div>
      ) : (
        <div className="rv-opts" role="group" aria-label={d.question || d.title}>
          {d.options.map((o, i) => {
            const rec = i + 1 === d.recommended;
            const chosen = outcome?.does === o.does && outcome.label === label(o);
            return (
              <button key={i} className={"btn dc-opt rv-opt" + (rec ? " primary" : "") + (chosen ? " on" : "")} disabled={off} onClick={() => onChoose(o)}>
                <span className="dc-opt-head">
                  <Kbd k={String(i + 1)} />
                  <span className="dc-label">{label(o)}</span>
                  {rec && <span className="dc-rec">{t("decision.recommended")}</span>}
                </span>
                <span className="dc-effect">{effect(o)}</span>
              </button>
            );
          })}
        </div>
      )}
      <div className="rv-foot">
        {ws.length === 1 && (
          <a className="rv-link" {...link(pathOf(ws[0]))}>
            {ws[0].kind === "pull" ? t("inboxReview.seePull") : t("inboxReview.seeWhole")}
          </a>
        )}
        {ws.length > 1 && <span className="faint">{tn("inboxReview.inBatchN", ws.length)}</span>}
        <span className="grow" />
        <span className="rv-keys faint">
          <b>1–{d.options.length}</b> {t("inboxReview.keys.pick")} · <b>J K</b> {t("inboxReview.keys.move")} · <b>Esc</b> {t("inboxReview.keys.exit")}
        </span>
      </div>
    </article>
  );
}

// Finished is the end of a review: what it came to, and the drafts that wait to be published.
function Finished({ queue, kept, waits, now }: { queue: ReviewDecision[]; kept: Kept; waits: Map<string, Wait>; now: Wait[] }) {
  // The review comments that wait for the user's OK on the pull requests of the review, which their page publishes.
  const pulls = new Set(queue.flatMap((d) => waitsOf(d, waits).flatMap((w) => (w.kind === "pull" ? [w.pull.pull] : w.kind === "decisions" ? [w.decisions.pull] : []))));
  const drafts = now.flatMap((w) =>
    w.kind === "decisions" && pulls.has(w.decisions.pull) && w.decisions.questions.some((q) => q.answer?.draft && pending(q)) ? [w.decisions] : [],
  );
  const taken = queue.filter((d) => kept.outcomes[idOf(d)]);
  const sum = tally(
    taken.map((d) => kept.outcomes[idOf(d)]),
    taken.map((d) => Math.max(waitsOf(d, waits).length, 1)),
  );
  const lines = (["merged", "answered", "decided", "asked", "drafts", "prepared", "later"] as const).filter((k) => sum[k] > 0);
  const gone = queue.length - taken.length;
  return (
    <article className="rv-card rv-finished">
      <CircleCheck size={24} color="var(--green)" />
      <h1 className="rv-title">{t("inboxReview.finished")}</h1>
      <ul className="rv-sum">
        {lines.map((k) => (
          <li key={k}>{tn(("inboxReview.sum." + k) as Key, sum[k])}</li>
        ))}
        {gone > 0 && <li>{tn("inboxReview.sum.gone", gone)}</li>}
      </ul>
      {drafts.map((pq) => (
        <a key={pq.pull} className="rv-draft rv-draft-link" {...link(pullPath(pq.pull))}>
          <b>{t("pd.draft")}</b>
          <span>
            #{pq.number} {pq.title}
          </span>
          <span className="faint">{t("inboxReview.draftOnPull")}</span>
        </a>
      ))}
      <a className="btn primary" {...link("/")}>
        {t("inboxReview.back")}
      </a>
    </article>
  );
}
