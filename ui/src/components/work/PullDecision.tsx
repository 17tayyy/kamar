import { CircleCheck, ExternalLink, PenLine, Sparkle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, changed } from "~/data/api";
import { drafted, type PullQuestion, type PullQuestions } from "~/data/work";
import { t, type Key } from "~/i18n";
import { link } from "~/router";
import { Chip } from "~/components/work/Chip";
import { Kbd } from "~/components/work/Kbd";
import { toast } from "~/components/Toast";
import { undoable } from "~/data/act";
import { setDraft, useDraft } from "~/data/drafts";
import { Button, buttonVariants } from "~/components/ui/button";
import { covered } from "~/lib/shortcuts";
import { cn } from "~/lib/utils";
import { plain as unmarked } from "~/work/fold";

type Do = PullQuestion["ask"]["options"][number]["do"];

export function labelOf(d: Do, q: PullQuestion): string {
  if (d === "change") return t("pd.change", { instead: q.decision.instead || "" });
  return t(d === "keep" ? "pd.keep" : "pd.talk");
}

export function effectOf(d: Do, ours: boolean): string {
  if (d === "change") return t(ours ? "pd.changeTask" : "pd.changeOther");
  return t(d === "keep" ? "pd.keepDoes" : "pd.talkDoes");
}

// PullDecide is a decision of a pull request put to the user, or what they answered to it: leave it, change it or
// talk it over, with why if they want, by a click or the keys 1 to 3. The recommended option follows the decisions of
// their brain, which the context cites. settled follows what the user makes of what kamar decided, with what they choose
// instead, or drafted.
export function PullDecide({ pq, q, keys = false, settled }: { pq: PullQuestions; q: PullQuestion; keys?: boolean; settled?: (choice?: Do) => void }) {
  const [chosen, setChosen] = useState<number>();
  // Its reason waits in its draft until kamar has it.
  const whyKey = `why:${pq.pull}:${q.id}`;
  const why = useDraft(whyKey);
  const [writing, setWriting] = useState(!!why);
  const base = `/pulls/${pq.repo}/${pq.number}/decisions/${q.id}`;
  const a = q.answer;
  const open = !a || a.choice === "talk";

  function choose(n: number) {
    const o = q.ask.options[n - 1];
    if (!o || chosen || !open || (o.do === "talk" && a?.choice === "talk")) return;
    setChosen(n);
    const note = why.trim();
    undoable(
      t("pd.chose", { label: unmarked(labelOf(o.do, q)) }),
      async () => {
        await api(base, note ? { option: n, note } : { option: n });
        setDraft(whyKey, "");
        // Talking it over leaves the question open, to answer later.
        if (o.do === "talk") setChosen(undefined);
      },
      { sub: unmarked(pq.title), undone: () => setChosen(undefined) },
    );
  }

  const pick = useRef(choose);
  pick.current = choose;
  useEffect(() => {
    if (!keys || !open) return;
    function onKey(e: KeyboardEvent) {
      const el = e.target as HTMLElement;
      if (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName) || e.metaKey || e.ctrlKey || e.altKey) return;
      if (covered()) return;
      if (/^[1-3]$/.test(e.key)) {
        e.preventDefault();
        pick.current(Number(e.key));
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [keys, open]);

  const kind = q.decision.kind && <Chip tone={q.decision.kind === "product" ? "purple" : "blue"}>{t(("pd.kind." + q.decision.kind) as Key)}</Chip>;
  const cites = q.cites && (
    <div className="mt-[-4px] text-muted-foreground text-sm leading-normal wrap-anywhere">
      {t(q.against ? "pd.against" : "pd.follows", { name: q.cites.name, description: q.cites.description })}
    </div>
  );

  if (!open && a) {
    return (
      <div className="flex flex-col gap-2.5 min-w-0">
        <div className="flex flex-wrap items-baseline gap-y-1.5 gap-x-2">
          {kind}
          <span className="text-foreground text-sm font-medium leading-[1.4] wrap-anywhere flex-[1_1_16em] min-w-0">{q.decision.what}</span>
        </div>
        {/* A review comment the user drafted to ask for changes has no decision behind it: only its draft shows. */}
        {(q.decision.instead || a.choice !== "change") && (
          <div className="flex flex-wrap items-center gap-y-1 gap-x-2.5 text-muted-foreground text-sm [&_svg]:[vertical-align:-2px]">
            <CircleCheck size={13} />
            <span>{a.choice === "keep" ? t("pd.kept") : t("pd.changed", { instead: q.decision.instead || "" })}</span>
            {a.proposal && (
              <span className="inline-flex items-center gap-1 text-muted-foreground">
                <Sparkle size={12} /> {t("pd.proposal")}
              </span>
            )}
            {a.task && <a {...link(`/tasks/${a.task}`)}>{t(a.choice === "keep" ? "pd.taskBack" : "pd.task", { id: a.task })}</a>}
          </div>
        )}
        {a.note && <div className="mt-[-4px] text-muted-foreground text-sm leading-normal wrap-anywhere">{a.note}</div>}
        {a.by_kamar && <ByKamar pq={pq} q={q} base={base} settled={settled} />}
        {a.draft && <Draft pq={pq} q={q} base={base} settled={settled} />}
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-2.5 min-w-0">
      <div className="flex flex-wrap items-baseline gap-y-1.5 gap-x-2">
        {kind}
        <span className="text-foreground text-sm font-medium leading-[1.4] wrap-anywhere flex-[1_1_16em] min-w-0">{q.decision.what}</span>
        {a?.choice === "talk" && <Chip tone="orange">{t("pd.talking")}</Chip>}
      </div>
      {cites}
      {q.stuck && <div className="mt-[-4px] text-muted-foreground text-sm leading-normal wrap-anywhere">{t(`pd.stuck.${q.stuck}`)}</div>}
      <div className="flex flex-col gap-1.5" role="group" aria-label={q.decision.what}>
        {q.ask.options.map((o, i) => {
          const n = i + 1;
          const rec = n === q.ask.recommended;
          if (o.do === "talk" && a?.choice === "talk") return null;
          return (
            <button
              key={n}
              className={cn(
                buttonVariants({ variant: rec ? "default" : "outline" }) +
                  " h-auto min-h-9 w-full flex-col items-stretch gap-0.5 px-3 py-2 text-left whitespace-normal" +
                  (rec ? " [&_kbd]:border-primary-foreground/35 [&_kbd]:bg-primary-foreground/16 [&_kbd]:text-primary-foreground/80 max-md:[order:-1]" : "") +
                  (chosen === n ? " disabled:opacity-100 disabled:shadow-[0_0_0_1.5px_var(--foreground)] bg-accent text-foreground" : ""),
              )}
              disabled={!!chosen}
              onClick={() => choose(n)}
            >
              <span className="flex w-full items-center gap-2">
                {keys && <Kbd k={String(n)} />}
                <span className="font-medium">{labelOf(o.do, q)}</span>
                {rec && <span className="ms-auto rounded-full bg-current/12 px-2 py-0.5 text-2xs">{t("decision.recommended")}</span>}
              </span>
              <span className="font-normal text-xs opacity-72">{effectOf(o.do, !!pq.task)}</span>
            </button>
          );
        })}
      </div>
      {writing ? (
        <div className="flex flex-col gap-1.5">
          <textarea
            className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
            rows={2}
            value={why}
            autoFocus
            disabled={!!chosen}
            placeholder={t("pd.whyPlaceholder")}
            onChange={(e) => setDraft(whyKey, e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                e.currentTarget.blur();
              }
            }}
          />
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-1">
          <Button variant="ghost-muted" disabled={!!chosen} onClick={() => setWriting(true)}>
            <PenLine size={13} /> {t("pd.addWhy")}
          </Button>
          {keys && (
            <span className="ml-auto max-md:hidden">
              <Kbd k={a?.choice === "talk" ? "1–2" : "1–3"} label={t("decision.keys.pick")} />
            </span>
          )}
        </div>
      )}
    </div>
  );
}

// ByKamar says kamar answered a decision alone with the recommended option, and lets the user take the other one.
function ByKamar({ pq, q, base, settled }: { pq: PullQuestions; q: PullQuestion; base: string; settled?: (choice: Do) => void }) {
  const [busy, setBusy] = useState(false);
  const n = q.ask.options.findIndex((o) => o.do !== "talk" && o.do !== q.answer?.choice) + 1;
  const o = q.ask.options[n - 1];
  return (
    <div className="flex flex-wrap items-center gap-y-1 gap-x-2.5 mt-[-4px] text-muted-foreground text-sm">
      <span>{t("pd.byKamar")}</span>
      {o && (
        <button
          className={buttonVariants({ variant: "outline", size: "sm" })}
          disabled={busy}
          onClick={() => {
            setBusy(true);
            undoable(t("pd.chose", { label: unmarked(labelOf(o.do, q)) }), () => api(base, { option: n }), { sub: unmarked(pq.title), undone: () => setBusy(false) });
            settled?.(o.do);
          }}
        >
          {labelOf(o.do, q)}
        </button>
      )}
    </div>
  );
}

// Draft is the review comment kamar drafted for a decision of someone else's pull request: it goes to GitHub only
// when the user publishes it, as they leave it.
function Draft({ pq, q, base, settled }: { pq: PullQuestions; q: PullQuestion; base: string; settled?: () => void }) {
  const a = q.answer!;
  const [body, setBody] = useState(a.draft || "");
  const [busy, setBusy] = useState(false);
  if (a.posted) {
    return (
      <div className="flex flex-col gap-2 p-3 rounded-lg bg-muted">
        <div className="flex items-center gap-1.5 text-foreground text-sm font-medium">
          <ExternalLink size={13} /> {t("pd.published")}
        </div>
        <div className="text-muted-foreground text-sm leading-normal whitespace-pre-wrap wrap-anywhere">{a.draft}</div>
      </div>
    );
  }
  if (a.dropped) return <div className="mt-[-4px] text-muted-foreground text-sm leading-normal wrap-anywhere">{t("pd.dropped")}</div>;
  if (!drafted(a)) return null;
  async function act(action: "publish" | "drop") {
    setBusy(true);
    try {
      await api(base + "/draft", action === "publish" ? { action, body } : { action });
      toast(t(action === "publish" ? "pd.published" : "pd.dropped"));
      changed();
      settled?.();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="flex flex-col gap-2 p-3 rounded-lg bg-muted">
      <div className="text-foreground text-sm font-medium">{t("pd.draft")}</div>
      <textarea
        className="w-full min-h-18 resize-y rounded-lg border border-input bg-popover px-3 py-2 text-sm leading-normal outline-none placeholder:text-muted-foreground focus-visible:border-ring disabled:opacity-64 dark:bg-input/32"
        rows={5}
        value={body}
        disabled={busy}
        onChange={(e) => setBody(e.target.value)}
      />
      <div className="text-muted-foreground text-xs leading-[1.45]">
        {t("pd.draftHint")}
        {pq.public && <> {t("pd.publicHint")}</>}
      </div>
      <div className="flex flex-wrap gap-1.5">
        <Button disabled={busy || !body.trim()} onClick={() => act("publish")}>
          {t("pd.publish")}
        </Button>
        <Button variant="ghost-muted" disabled={busy} onClick={() => act("drop")}>
          {t("pd.drop")}
        </Button>
      </div>
    </div>
  );
}

// PullDecisions are the questions about the decisions of a pull request, one under the other.
export function PullDecisions({ pq, keys = false }: { pq: PullQuestions; keys?: boolean }) {
  const first = pq.questions.findIndex((q) => !q.answer || q.answer.choice === "talk");
  return (
    <div className="flex flex-col gap-4.5">
      {pq.questions.map((q, i) => (
        <PullDecide key={q.id} pq={pq} q={q} keys={keys && i === first} />
      ))}
    </div>
  );
}
