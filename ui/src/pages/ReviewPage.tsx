import { ChevronRight, Circle, CircleCheck, CircleDot, ListChecks, LoaderCircle, RotateCcw, X } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { toast } from "~/components/Toast";
import { Button, buttonVariants } from "~/components/ui/button";
import { Chip, toneDot, type Tone } from "~/components/work/Chip";
import { Kbd } from "~/components/work/Kbd";
import { Skeleton } from "~/components/work/Skeleton";
import { undoable } from "~/data/act";
import { api, changed, useEvents } from "~/data/api";
import { draftOf, setDraft } from "~/data/drafts";
import { t, tn, type Key } from "~/i18n";
import { cn } from "~/lib/utils";
import { link, navigate } from "~/router";
import { useInbox, type InboxData, type Wait } from "~/pages/NowPage";
import { ago, shortRepo } from "~/work/format";
import {
  answersTo,
  draftOnly,
  itemOf,
  landed,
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
  stepsOf,
  stillWaiting,
  tally,
  titleOf,
  waitsOf,
  type InboxReview,
  type Outcome,
  type ReviewAside,
  type ReviewDecision,
  type ReviewItem,
  type ReviewNotice,
  type ReviewOption,
} from "~/work/review";

interface Answer {
  state: "ready" | "preparing";
  key: string;
  review?: InboxReview;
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

const draftKey = (d: ReviewDecision, o: ReviewOption) => `review:${o.does}:${idOf(d)}`;

const nothing: Kept = { outcomes: {}, split: [] };

// The reviews opened since the page loaded, for a device that keeps nothing.
const opened = new Map<string, Kept>();

function keptOf(key: string): Kept {
  const here = opened.get(key);
  if (here) return here;
  try {
    return { ...nothing, ...JSON.parse(localStorage.getItem("kamar:review:" + key) || "{}") };
  } catch {
    return nothing;
  }
}

function keep(key: string, k: Kept) {
  opened.set(key, k);
  try {
    localStorage.setItem("kamar:review:" + key, JSON.stringify(k));
  } catch {
    // A device that keeps nothing forgets the review when the page closes.
  }
}

// outcomeOf is what the user decided on d, but for what went to kamar as the page closed while the inbox still has it: the
// user decides that again, on what is left.
function outcomeOf(k: Kept, d: ReviewDecision, waits: Map<string, Wait>, now: Wait[]): Outcome | undefined {
  const o = k.outcomes[idOf(d)];
  return o?.sent && !landed(o, d, waitsOf(d, waits), now) ? undefined : o;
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

// commentOf is the review comment that waits on someone else's pull request of a decision, to ask for changes, as the
// inbox has it now: what «Ask for changes» starts from.
function commentOf(d: ReviewDecision, waits: Map<string, Wait>, now: Wait[]): string | undefined {
  const pull = waitsOf(d, waits).flatMap((w) => (w.kind === "pull" ? [w.pull.pull] : []))[0];
  if (!pull) return undefined;
  return now
    .flatMap((w) => (w.kind === "decisions" && w.decisions.pull === pull ? w.decisions.questions : []))
    .find((q) => q.id.startsWith("changes-") && pending(q) && q.answer?.draft)?.answer?.draft;
}

function outcomeText(o: Outcome): string {
  if (o.does === "changes" && o.draft) return t("inboxReview.done.draft");
  return t(`inboxReview.done.${o.does}`);
}

interface Input {
  items: ReviewItem[];
  notices: ReviewNotice[];
  waits: Map<string, Wait>;
  // again says the review is to be made anew, as «Redo» asks.
  again?: boolean;
}

function inputOf(inbox: InboxData, again?: boolean): Input {
  const now = Date.now();
  // What the user already read is not news: marking it read is theirs to do, unlike time passing.
  const unread = inbox.notices.filter((n) => !inbox.read.has(n.key)).sort((a, b) => b.at.localeCompare(a.at));
  return { items: inbox.waits.map((w) => itemOf(w, now)), notices: unread.map((n) => noticeOf(n, now)), waits: new Map(inbox.waits.map((w) => [w.key, w])), again };
}

const noWaits = new Map<string, Wait>();
const textLink = "inline-flex cursor-pointer items-center gap-1 text-info-foreground hover:underline disabled:cursor-default disabled:text-muted-foreground disabled:no-underline";
const card = "mx-auto flex w-full max-w-175 flex-col gap-3.5";

// ReviewPage is the review of the inbox: the decisions an agent prepared from what waits, one at a time, with the keys
// 1 to 4 to pick and J and K to move, and what does not need the user beside them. What the inbox held when the page
// opened is what the review is of, until «Redo».
export function ReviewPage() {
  const inbox = useInbox();
  const latest = useRef(inbox.waits);
  latest.current = inbox.waits;
  const [input, setInput] = useState<Input>();
  const [answer, setAnswer] = useState<Answer>();
  const [error, setError] = useState<string>();
  const [kept, setKept] = useState<Kept>(nothing);
  const [at, setAt] = useState(0);
  const [writing, setWriting] = useState<{ option: ReviewOption; text: string }>();
  // looking says the user went back to a decision once all were taken, in place of the summary.
  const [looking, setLooking] = useState(false);
  const loaded = inbox.ready;

  useEffect(() => {
    if (loaded && !input) setInput(inputOf(inbox));
  }, [loaded]);

  const asked = useRef<Input>(undefined);
  const ask = async (over?: Input, again = false) => {
    if (!over) return;
    asked.current = over;
    setError(undefined);
    try {
      const a = await api<Answer>("/inbox/review", { items: over.items, notices: over.notices, again });
      if (asked.current !== over) return;
      setAnswer((was) => (a.state === "preparing" && was?.key === a.key && was.review && !again ? was : a));
      if (a.state === "ready") setKept(keptOf(a.key));
    } catch (e) {
      if (asked.current === over) setError((e as Error).message);
    }
  };
  useEffect(() => void ask(input, input?.again), [input]);

  const key = answer?.key || "";
  const preparing = answer?.state === "preparing";
  const shownKey = useRef("");
  shownKey.current = key;
  useEffect(() => {
    if (answer?.state !== "ready") return;
    const k = keptOf(key);
    setAt(
      Math.max(
        0,
        (answer.review?.decisions || []).flatMap((d) => inParts(d, input?.waits || noWaits, k)).findIndex((d) => !outcomeOf(k, d, input?.waits || noWaits, inbox.waits)),
      ),
    );
  }, [answer?.state, key]);

  // While an agent prepares it, the page hears when it is kept, and asks now and then in case it missed that.
  useEvents((e) => {
    if (e.type === "inbox-review" && preparing && e.data === key) ask(input);
  });
  useEffect(() => {
    if (!preparing) return;
    const timer = window.setInterval(() => ask(input), 5_000);
    return () => window.clearInterval(timer);
  }, [preparing, key, input]);

  const redo = () => {
    setAnswer(undefined);
    setAt(0);
    setWriting(undefined);
    setInput(inputOf(inbox, true));
  };

  const review = answer?.state === "ready" ? answer.review : undefined;
  const waits = input?.waits || noWaits;
  const queue = useMemo(() => (review?.decisions || []).flatMap((d) => inParts(d, waits, kept)), [review, kept.split, waits]);
  const now = new Set(inbox.waits.map((w) => w.key));
  const outcome = (d: ReviewDecision) => outcomeOf(kept, d, waits, inbox.waits);
  const goneElsewhere = (d: ReviewDecision) => loaded && !outcome(d) && (d.part ? !pending(questionOf(d, inbox.waits)) : d.items.every((id) => !now.has(id)));
  const decided = (d: ReviewDecision) => !!outcome(d) || goneElsewhere(d);
  const done = queue.filter(decided).length;
  const current = queue[Math.min(at, Math.max(queue.length - 1, 0))];
  const finished = queue.length > 0 && done === queue.length;
  const fresh = inbox.waits.filter((w) => !waits.has(w.key)).length;
  // Taking the last decision shows the summary, wherever the user went before.
  useEffect(() => {
    if (finished) setLooking(false);
  }, [finished]);

  // change keeps what the user did, also when the page is gone by the time kamar does not take it.
  const change = (to: (k: Kept) => Kept) => {
    const next = to(keptOf(key));
    keep(key, next);
    if (shownKey.current === key) setKept(next);
  };
  const decide = (d: ReviewDecision, o?: Outcome) =>
    change((k) => {
      const outcomes = { ...k.outcomes };
      if (o) outcomes[idOf(d)] = o;
      else delete outcomes[idOf(d)];
      return { ...k, outcomes };
    });
  const nextPending = (from: number) => {
    for (let i = 1; i < queue.length; i++) {
      const j = (from + i) % queue.length;
      if (!decided(queue[j])) return j;
    }
    return from;
  };

  // What the user wrote and kamar did not take, or they undid, is in its box when they choose it again.
  const choose = (o: ReviewOption) => {
    if (!current || decided(current)) return;
    if (needsText(o)) setWriting({ option: o, text: draftOf(draftKey(current, o)) || (o.does === "changes" && commentOf(current, waits, inbox.waits)) || o.draft || "" });
    else take(current, o, "");
  };

  const take = (d: ReviewDecision, o: ReviewOption, text: string) => {
    // What was done since the page opened, as a pull request of a batch that merged before another failed, is not
    // done again.
    const all = waitsOf(d, waits);
    const targets = loaded && o.does !== "look" ? stillWaiting(all, inbox.waits) : all;
    if (!targets.length) {
      decide(d, { does: o.does, label: label(o) });
      setWriting(undefined);
      setAt(nextPending(at));
      return;
    }
    if (o.does === "split") return change((k) => ({ ...k, split: [...k.split, idOf(d)] }));
    if (o.does === "look") return navigate(pathOf(targets[0]));
    let steps: ReturnType<typeof stepsOf>;
    try {
      steps = stepsOf(o, targets, text, mergeMethod());
    } catch {
      toast(t("inboxReview.cannot"), { kind: "error", sub: label(o) });
      return;
    }
    const here = at;
    if (text) setDraft(draftKey(d, o), text);
    const done: Outcome = { does: o.does, label: label(o), draft: o.does === "changes" && targets.some(draftOnly) };
    decide(d, done);
    setWriting(undefined);
    setAt(nextPending(here));
    if (o.does === "later") return;
    let failed = false;
    undoable(
      label(o),
      async (leaving) => {
        try {
          // With the page gone no step would follow the first: they go together, each on a wait of its own, and nobody
          // hears of one kamar does not take.
          if (leaving) decide(d, { ...done, sent: answersTo(d, targets, latest.current) });
          await (leaving ? Promise.all(steps.map((s) => "call" in s && api(s.call, s.body))) : run(steps, api));
          if (leaving) decide(d, done);
          setDraft(draftKey(d, o), "");
        } catch (e) {
          failed = true;
          if (!(e instanceof StepFailed)) throw e;
          // Some of a batch may be done: the inbox says what is left.
          changed();
          const w = targets.find((x) => x.key === e.item);
          const what = w ? titleOf(w) : e.item;
          throw new Error(
            e.done.length ? t("inboxReview.partly", { n: e.done.length, of: targets.length, what, why: e.message }) : t("inboxReview.failedOn", { what, why: e.message }),
          );
        }
      },
      {
        sub: d.title,
        undone: () => {
          decide(d);
          // What fails later leaves the user on the decision they are at.
          if (!failed) setAt(here);
        },
      },
    );
  };

  const keys = useRef((_: KeyboardEvent) => {});
  const lastG = useRef(0);
  keys.current = (e) => {
    const el = e.target as HTMLElement;
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (document.querySelector("[role=dialog], [role=menu], [role=listbox]")) return;
    if (e.key === "Escape") {
      e.preventDefault();
      if (writing) setWriting(undefined);
      else navigate("/");
      return;
    }
    if (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName)) return;
    const k = e.key.toLowerCase();
    // After G, the next key goes to another page.
    if (k === "g") lastG.current = Date.now();
    if (Date.now() - lastG.current < 900) return;
    if ((k === "j" || k === "k") && queue.length) {
      e.preventDefault();
      open(Math.min(queue.length - 1, Math.max(0, at + (k === "j" ? 1 : -1))));
    } else if (/^[1-4]$/.test(k) && current && !writing && (!finished || looking)) {
      const o = current.options[Number(k) - 1];
      if (!o) return;
      e.preventDefault();
      choose(o);
    }
  };
  useEffect(() => {
    // Before anything else hears the key: a dialog Escape closes is still there to leave it to.
    const onKey = (e: KeyboardEvent) => keys.current(e);
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);

  const open = (i: number) => {
    setWriting(undefined);
    setLooking(true);
    setAt(i);
  };

  const asides = review?.aside || [];
  const waitingFor = !review && !error && answer?.state !== "ready";
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex h-13 flex-none items-center gap-3 border-b ps-5 pe-3.5 max-md:h-12 max-md:gap-2 max-md:border-b-0 max-md:px-2">
        <Button aria-label={t("inboxReview.exit")} className="md:hidden" onClick={() => navigate("/")} size="icon" variant="ghost-muted">
          <X />
        </Button>
        <ListChecks className="size-4 shrink-0 text-muted-foreground max-md:hidden" />
        <h1 className="whitespace-nowrap font-medium max-md:text-base">{t("inboxReview.title")}</h1>
        {queue.length > 0 && (
          <>
            <span aria-hidden="true" className="relative h-1 w-40 overflow-hidden rounded-full bg-foreground/10 max-lg:hidden">
              <span className="absolute inset-y-0 start-0 rounded-full bg-foreground transition-[width]" style={{ width: (100 * done) / queue.length + "%" }} />
            </span>
            <span className="whitespace-nowrap text-muted-foreground text-xs max-md:order-last max-md:pe-2">
              <span className="font-medium text-foreground">{t("inboxReview.progress", { n: done, of: queue.length })}</span>
              <span className="max-md:hidden">
                {" "}
                {t("inboxReview.decided")}
                {!!answer?.left && <> · {t("inboxReview.leftN", { n: answer.left })}</>}
              </span>
            </span>
          </>
        )}
        <span className="flex-1" />
        <span className="inline-flex items-center gap-1 whitespace-nowrap text-muted-foreground text-xs">
          <span className="max-lg:hidden">
            {review && !review.error && review.written && <>{t("inboxReview.by", { when: ago(review.written) })} · </>}
            {fresh > 0 && <>{tn("inboxReview.newN", fresh)} · </>}
          </span>
          <button className={textLink} disabled={waitingFor} onClick={redo} type="button">
            <RotateCcw size={12} /> {t("inboxReview.redo")}
          </button>
        </span>
        <Button className="max-md:hidden" onClick={() => navigate("/")} variant="outline">
          {t("inboxReview.exit")} <Kbd k="Esc" />
        </Button>
      </header>
      {queue.length > 0 && (
        <div aria-hidden="true" className="flex flex-none gap-1 px-4 pb-2.5 md:hidden">
          {queue.map((d, i) => (
            <span className={cn("h-[3px] flex-1 rounded-full", decided(d) ? "bg-foreground" : i === at ? "bg-warning" : "bg-foreground/12")} key={idOf(d)} />
          ))}
        </div>
      )}
      <div className="flex min-h-0 flex-1">
        <aside className="flex w-82 flex-none flex-col gap-0.5 overflow-y-auto border-e px-2 pt-3 pb-5 max-lg:w-64 max-md:hidden">
          <SideHead n={queue.length || input?.items.length || 0} title={t("inboxReview.needs")} />
          {queue.map((d, i) => {
            const o = outcome(d);
            const on = i === at && (!finished || looking);
            const Icon = decided(d) ? CircleCheck : on ? CircleDot : Circle;
            return (
              <button
                aria-current={on || undefined}
                className={cn(
                  "flex w-full cursor-pointer items-start gap-2.5 rounded-lg px-2.5 py-2 text-left outline-none hover:bg-accent/60 focus-visible:ring-2 focus-visible:ring-ring",
                  on && "bg-accent",
                )}
                key={idOf(d)}
                onClick={() => open(i)}
                type="button"
              >
                <Icon className={cn("mt-0.5 size-3.5 shrink-0", decided(d) ? "text-success-foreground" : on ? "text-warning-foreground" : "text-muted-foreground/60")} />
                <span className="flex min-w-0 flex-col gap-0.5">
                  <span className={cn("truncate", on && "font-medium")}>{d.title}</span>
                  <span className="text-muted-foreground text-xs">{o ? outcomeText(o) : goneElsewhere(d) ? t("inboxReview.done.gone") : subOf(d, waits)}</span>
                </span>
              </button>
            );
          })}
          {queue.length === 0 &&
            input?.items.map((it) => (
              <div className="flex items-start gap-2.5 px-2.5 py-2" key={it.id}>
                <Circle className="mt-0.5 size-3.5 shrink-0 text-muted-foreground/60" />
                <span className="min-w-0 truncate">{it.title}</span>
              </div>
            ))}
          {!!answer?.left && (
            <a className="px-2.5 py-1.5 text-muted-foreground text-xs hover:text-foreground" {...link("/")}>
              {t("inboxReview.leftN", { n: answer.left })}
            </a>
          )}
          {asides.length > 0 && (
            <div className="mt-3.5 border-t pt-3.5">
              <SideHead n={asides.length} title={t("inboxReview.aside")} />
              <Asides className="px-2.5" list={asides} />
            </div>
          )}
        </aside>
        <div className="flex min-w-0 flex-1 flex-col overflow-y-auto">
          <div className="flex-1 px-8 pt-7 pb-10 max-md:px-4 max-md:pt-2 max-md:pb-6">
            {inbox.missing.length > 0 && <Failed>{t("inboxReview.missing", { what: inbox.missing.join(", ") })}</Failed>}
            {error && <Failed>{t("inboxReview.failed", { why: error })}</Failed>}
            {review?.error && (
              <Failed>
                {t("inboxReview.failed", { why: review.error })}
                <Button className="mt-3 flex" onClick={redo}>
                  <RotateCcw /> {t("inboxReview.redo")}
                </Button>
              </Failed>
            )}
            {waitingFor && (
              <div className={cn(card, "pt-6")} role="status">
                <LoaderCircle className="size-4.5 animate-spin text-muted-foreground" />
                <h2 className="font-medium text-lg">{loaded ? t("inboxReview.preparing") : t("common.loading")}</h2>
                {loaded && <p className="-mt-2 text-muted-foreground">{t("inboxReview.preparingSub")}</p>}
                <Skeleton rows={4} />
              </div>
            )}
            {review && !review.error && queue.length === 0 && (
              <div className={cn(card, "items-start pt-6")}>
                <CircleCheck className="size-5.5 text-success-foreground" />
                <h2 className="font-medium text-lg">{t("inboxReview.empty")}</h2>
                <a className={buttonVariants({ variant: "outline" })} {...link("/")}>
                  {t("inboxReview.back")}
                </a>
              </div>
            )}
            {finished && !looking && <Finished now={inbox.waits} outcome={outcome} queue={queue} waits={waits} />}
            {finished && looking && (
              <div className={cn(card, "mb-2.5 items-start")}>
                <button className={textLink} onClick={() => setLooking(false)} type="button">
                  {t("inboxReview.toSummary")}
                </button>
              </div>
            )}
            {current && (!finished || looking) && (
              <DecisionCard
                d={current}
                gone={goneElsewhere(current)}
                key={idOf(current)}
                of={queue.length}
                onCancel={() => setWriting(undefined)}
                onChoose={choose}
                onSend={() => writing?.text.trim() && take(current, writing.option, writing.text)}
                onWrite={(text) => setWriting((w) => w && { ...w, text })}
                outcome={outcome(current)}
                position={queue.indexOf(current) + 1}
                waits={waits}
                writing={writing}
              />
            )}
          </div>
          {asides.length > 0 && (
            <details className="group sticky bottom-0 flex-none border-t bg-background px-3 pt-2.5 pb-[calc(10px+env(safe-area-inset-bottom))] md:hidden">
              <summary className="flex cursor-pointer list-none items-center justify-between gap-2.5 rounded-lg border bg-card px-3 py-2.5 [&::-webkit-details-marker]:hidden">
                <span className="min-w-0">
                  <span className="block font-medium">{tn("inboxReview.asideN", asides.length)}</span>
                  <span className="line-clamp-2 text-muted-foreground text-xs group-open:hidden">{asides.map((a) => a.text).join(" · ")}</span>
                </span>
                <ChevronRight className="size-4 shrink-0 text-muted-foreground transition-transform group-open:rotate-90" />
              </summary>
              <Asides className="max-h-[40vh] overflow-y-auto px-1.5 pt-3 pb-1" list={asides} />
            </details>
          )}
        </div>
      </div>
    </div>
  );
}

// inParts is a decision as the page puts it: the row of a pull request's decisions goes as a decision for each of its
// questions, with their own options, and a batch the user took apart as one for each thing in it.
function inParts(d: ReviewDecision, waits: Map<string, Wait>, kept: Kept): ReviewDecision[] {
  const w = d.items.length === 1 ? waits.get(d.items[0]) : undefined;
  if (w?.kind === "decisions") return questionsOf(w.key, w.decisions);
  return kept.split.includes(idOf(d)) ? splitOf(d, waits) : [d];
}

function SideHead({ title, n }: { title: string; n: number }) {
  return (
    <h2 className="flex justify-between px-2.5 py-1.5 font-medium text-muted-foreground text-xs">
      {title} <span className="font-normal tabular-nums">{n}</span>
    </h2>
  );
}

const asideTone: Record<ReviewAside["kind"], Tone> = { alone: "green", running: "yellow", shipped: "blue", error: "red", other: "gray" };

function Asides({ list, className }: { list: ReviewAside[]; className?: string }) {
  return (
    <ul className={cn("flex flex-col gap-2 text-muted-foreground text-xs leading-normal", className)}>
      {list.map((a, i) => (
        <li className="flex items-baseline gap-2" key={i}>
          <span className={cn("size-1.5 shrink-0 -translate-y-px rounded-full", toneDot[asideTone[a.kind] || "gray"])} />
          {a.text}
        </li>
      ))}
    </ul>
  );
}

function Failed({ children }: { children: ReactNode }) {
  return (
    <div
      className="mx-auto mb-4 w-full max-w-175 rounded-lg border border-destructive/24 bg-destructive/6 px-3 py-2 text-destructive-foreground text-sm wrap-anywhere"
      role="alert"
    >
      {children}
    </div>
  );
}

// subOf is what the queue says under a decision not yet taken: of a pull request, its lines; of a batch, how many.
function subOf(d: ReviewDecision, waits: Map<string, Wait>): string {
  const ws = waitsOf(d, waits);
  if (ws.length > 1) return t("inboxReview.inBatchN", { n: ws.length });
  const w = ws[0];
  if (!w) return "";
  if (w.kind === "pull") return [w.pull.task ? "" : w.pull.author, tn("inboxReview.lines", w.pull.additions + w.pull.deletions)].filter(Boolean).join(" · ");
  return t(`inboxReview.kind.${w.kind}`);
}

// kindOf is what a decision is about, in a few words.
function kindOf(ws: Wait[]): string {
  const w = ws[0];
  if (ws.length > 1) {
    const pulls = ws.flatMap((x) => (x.kind === "pull" ? [x] : []));
    if (pulls.length < ws.length) return t("inboxReview.kind.many", { n: ws.length });
    const authors = [...new Set(pulls.map((x) => x.pull.author))];
    const repos = [...new Set(pulls.map((x) => shortRepo(x.repo || "")))];
    const batch = authors.length === 1 ? t("inboxReview.kind.batchBy", { n: ws.length, who: authors[0] }) : t("inboxReview.kind.batch", { n: ws.length });
    return repos.length === 1 ? batch + " · " + repos[0] : batch;
  }
  if (!w) return "";
  if (w.kind === "pull") {
    const n = w.pull.pull.split("#")[1];
    return w.pull.task ? t("inboxReview.kind.pullMine", { n }) : t("inboxReview.kind.pull", { who: w.pull.author, n });
  }
  return t(`inboxReview.kind.${w.kind}`) + (w.repo ? " · " + shortRepo(w.repo) : "");
}

// Tags are the chips over a decision: what it is, its task and how old.
function Tags({ ws, position, of }: { ws: Wait[]; position: number; of: number }) {
  const w = ws[0];
  const kind = kindOf(ws);
  const task = w?.kind === "pull" ? w.pull.task : w?.kind === "ask" || w?.kind === "task" ? w.task.id : undefined;
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 text-muted-foreground text-xs">
      {kind && <Chip tone="blue">{kind}</Chip>}
      {ws.length > 1 && <span>{t("inboxReview.inBatch")}</span>}
      {task && ws.length === 1 && <span className="rounded-md border px-1.5 py-0.5 font-mono">{t("inbox.ref.task", { id: task })}</span>}
      {w?.at && ws.length === 1 && <span>{ago(w.at)} ·</span>}
      <span>{t("inboxReview.progress", { n: position, of })}</span>
    </div>
  );
}

const part = "mb-1 font-medium text-muted-foreground text-xs";

function DecisionCard({
  d,
  waits,
  position,
  of,
  outcome,
  gone,
  writing,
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
  onChoose: (o: ReviewOption) => void;
  onWrite: (text: string) => void;
  onCancel: () => void;
  onSend: () => void;
}) {
  const ws = waitsOf(d, waits);
  const pulls = ws.flatMap((w) => (w.kind === "pull" ? [w.pull] : []));
  const asks = writing?.option.does === "changes";
  const draft = asks && ws.some(draftOnly);
  return (
    <article className={card}>
      <Tags of={of} position={position} ws={ws} />
      <h2 className="font-semibold text-xl leading-tight tracking-tight wrap-anywhere">{d.title}</h2>
      {(d.summary || ws.length > 1) && (
        <section>
          <h3 className={part}>{t("inboxReview.what")}</h3>
          {d.summary && <p className="whitespace-pre-wrap leading-relaxed wrap-anywhere">{d.summary}</p>}
          {ws.length > 1 && (
            <ul className="mt-2 flex flex-col gap-1">
              {pulls.slice(0, 3).map((p) => (
                <li key={p.pull}>
                  <span className="font-mono text-muted-foreground text-xs">#{p.pull.split("#")[1]}</span> {p.title}
                </li>
              ))}
              {ws.length > 3 && <li className="text-muted-foreground">{t("inboxReview.andMore", { n: ws.length - 3 })}</li>}
            </ul>
          )}
        </section>
      )}
      {(d.why || d.facts.length > 0) && (
        <section>
          <h3 className={part}>{t("inboxReview.why")}</h3>
          {d.why && <p className="leading-relaxed wrap-anywhere">{d.why}</p>}
          {d.facts.length > 0 && (
            <div className="mt-2 flex flex-wrap gap-1.5">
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
        <p className="rounded-lg bg-accent/60 px-3.5 py-3 leading-normal wrap-anywhere">
          <span className="font-medium">{t("inboxReview.unasked")}</span> {d.unasked}
        </p>
      )}
      {d.question && d.question !== d.title && <p className="mt-2 font-medium text-base wrap-anywhere">{d.question}</p>}
      {(outcome || gone) && (
        <p className="inline-flex items-center gap-1.5 font-medium text-success-foreground" role="status">
          <CircleCheck className="size-3.5" /> {outcome ? outcomeText(outcome) : t("inboxReview.done.gone")}
        </p>
      )}
      {writing ? (
        <div className="flex flex-col gap-2 rounded-lg bg-accent/60 px-3.5 py-3">
          <div>
            <div className="font-medium">{label(writing.option)}</div>
            <div className="text-muted-foreground text-xs">
              {draft || writing.option.does === "publish" ? t("pd.draftHint") : asks ? t("inboxReview.toAgent") : effect(writing.option)}
            </div>
          </div>
          <textarea
            aria-label={label(writing.option)}
            autoFocus
            className="min-h-24 w-full resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring dark:bg-input/32"
            onChange={(e) => onWrite(e.target.value)}
            onKeyDown={(e) => {
              if (e.key !== "Enter" || !(e.metaKey || e.ctrlKey)) return;
              e.preventDefault();
              onSend();
            }}
            placeholder={writing.option.does === "reply" ? t("inboxReview.replyPlaceholder") : t("inboxReview.changesPlaceholder")}
            rows={4}
            value={writing.text}
          />
          <div className="flex justify-end gap-1.5">
            <Button onClick={onCancel} variant="ghost-muted">
              {t("common.cancel")}
            </Button>
            <Button disabled={!writing.text.trim()} onClick={onSend}>
              {draft ? t("inboxReview.saveDraft") : t("inboxReview.send")}
            </Button>
          </div>
        </div>
      ) : (
        <div aria-label={d.question || d.title} className="grid grid-cols-2 gap-2 max-md:grid-cols-1" role="group">
          {d.options.map((o, i) => {
            const rec = i + 1 === d.recommended;
            const chosen = outcome?.does === o.does && outcome.label === label(o);
            return (
              <button
                className={cn(
                  buttonVariants({ variant: rec ? "default" : "outline" }),
                  "h-auto min-h-18 flex-col items-stretch justify-start gap-1 px-3.5 py-3 text-left whitespace-normal max-md:min-h-12",
                  rec && "[&_kbd]:border-primary-foreground/35 [&_kbd]:bg-primary-foreground/16 [&_kbd]:text-primary-foreground/80",
                  chosen && "ring-2 ring-ring disabled:opacity-100",
                )}
                disabled={!!outcome || gone}
                key={i}
                onClick={() => onChoose(o)}
                type="button"
              >
                <span className="flex w-full flex-wrap items-center gap-x-2 gap-y-1">
                  <Kbd k={String(i + 1)} />
                  <span className="min-w-0 flex-1 wrap-anywhere">{label(o)}</span>
                  {rec && <span className="rounded-full bg-current/12 px-2 py-0.5 text-2xs">{t("decision.recommended")}</span>}
                </span>
                <span className="font-normal text-xs leading-normal opacity-72 wrap-anywhere">{effect(o)}</span>
              </button>
            );
          })}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-3.5 text-muted-foreground text-xs">
        {ws.length === 1 && (
          <a className={textLink} {...link(pathOf(ws[0]))}>
            {ws[0].kind === "pull" ? t("inboxReview.seePull") : t("inboxReview.seeWhole")}
          </a>
        )}
        {ws.length > 1 && <span>{tn("inboxReview.inBatchN", ws.length)}</span>}
        <span className="ms-auto max-md:hidden [&>b]:font-medium [&>b]:text-foreground">
          <b>1–{d.options.length}</b> {t("inboxReview.keys.pick")} · <b>J K</b> {t("inboxReview.keys.move")} · <b>Esc</b> {t("inboxReview.keys.exit")}
        </span>
      </div>
    </article>
  );
}

// Finished is the end of a review: what it came to, and the drafts that wait to be published.
function Finished({ queue, outcome, waits, now }: { queue: ReviewDecision[]; outcome: (d: ReviewDecision) => Outcome | undefined; waits: Map<string, Wait>; now: Wait[] }) {
  // The review comments that wait for the user's OK on the pull requests of the review, which their page publishes.
  const pulls = new Set(queue.flatMap((d) => waitsOf(d, waits).flatMap((w) => (w.kind === "pull" ? [w.pull.pull] : w.kind === "decisions" ? [w.decisions.pull] : []))));
  const drafts = now.flatMap((w) =>
    w.kind === "decisions" && pulls.has(w.decisions.pull) && w.decisions.questions.some((q) => q.answer?.draft && pending(q)) ? [w.decisions] : [],
  );
  const taken = queue.filter((d) => outcome(d));
  const sum = tally(
    taken.map((d) => outcome(d)!),
    taken.map((d) => Math.max(waitsOf(d, waits).length, 1)),
  );
  const lines = (["merged", "answered", "decided", "asked", "drafts", "prepared", "later"] as const).filter((k) => sum[k] > 0);
  const gone = queue.length - taken.length;
  return (
    <article className={cn(card, "items-start pt-6")}>
      <CircleCheck className="size-6 text-success-foreground" />
      <h2 className="font-semibold text-xl tracking-tight">{t("inboxReview.finished")}</h2>
      <ul className="flex list-disc flex-col gap-1.5 ps-4.5">
        {lines.map((k) => (
          <li key={k}>{tn(`inboxReview.sum.${k}`, sum[k])}</li>
        ))}
        {gone > 0 && <li>{tn("inboxReview.sum.gone", gone)}</li>}
      </ul>
      {drafts.map((pq) => (
        <a className="flex flex-col gap-1 self-stretch rounded-lg bg-accent/60 px-3.5 py-3 hover:bg-accent" key={pq.pull} {...link(pullPath(pq.pull))}>
          <span className="font-medium">{t("pd.draft")}</span>
          <span>
            #{pq.number} {pq.title}
          </span>
          <span className="text-muted-foreground text-xs">{t("inboxReview.draftOnPull")}</span>
        </a>
      ))}
      <a className={buttonVariants()} {...link("/")}>
        {t("inboxReview.back")}
      </a>
    </article>
  );
}
