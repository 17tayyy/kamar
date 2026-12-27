import { CircleCheck, ExternalLink, PenLine, Sparkle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { field, focus, keycap, mainButton, plainButton, prose, smallButton } from "~/app/look";
import { api, changed } from "~/data/api";
import { draftOf, setDraft, useDraft } from "~/data/drafts";
import { drafted, type PullQuestion, type PullQuestions } from "~/data/work";
import { t, type Key } from "~/i18n";
import { link } from "~/router";
import { toast } from "~/components/Toast";
import { undoable } from "~/data/act";
import { covered } from "~/lib/shortcuts";
import { cn } from "~/lib/utils";
import { plain as unmarked } from "~/work/fold";

const second = cn(prose, "text-app-mut");
const chip = "shrink-0 rounded-app-badge px-1.5 py-0.5 font-medium text-app-xs";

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

  const kind = q.decision.kind && <p className="mt-px text-app-mut text-app-xs">{t(("pd.kind." + q.decision.kind) as Key)}</p>;
  const cites = q.cites && <div className={second}>{t(q.against ? "pd.against" : "pd.follows", { name: q.cites.name, description: q.cites.description })}</div>;

  if (!open && a) {
    return (
      <div className="flex min-w-0 flex-col gap-1.75 text-app text-app-fg phone:text-[length:inherit]" data-decided={q.id}>
        <div>
          <p className="font-medium wrap-anywhere">{unmarked(q.decision.what)}</p>
          {kind}
        </div>
        {/* A review comment the user drafted to ask for changes has no decision behind it: only its draft shows. */}
        {(q.decision.instead || a.choice !== "change") && (
          <div className="flex flex-wrap items-start gap-x-2.5 gap-y-1 text-app-fg2 [&_svg]:size-3.5 [&_svg]:shrink-0">
            <CircleCheck className="mt-0.75 text-app-green" />
            <span className="min-w-0 flex-1 wrap-anywhere">{a.choice === "keep" ? t("pd.kept") : t("pd.changed", { instead: q.decision.instead || "" })}</span>
            {a.proposal && (
              <span className="inline-flex items-center gap-1 text-app-mut">
                <Sparkle /> {t("pd.proposal")}
              </span>
            )}
            {a.task && (
              <a className={cn("underline decoration-app-line2 underline-offset-3", focus)} {...link(`/tasks/${a.task}`)}>
                {t(a.choice === "keep" ? "pd.taskBack" : "pd.task", { id: a.task })}
              </a>
            )}
          </div>
        )}
        {a.note && <p className={second}>{a.note}</p>}
        {a.by_kamar && <ByKamar pq={pq} q={q} base={base} settled={settled} />}
        {a.draft && <Draft pq={pq} q={q} base={base} settled={settled} />}
      </div>
    );
  }

  return (
    <div className="flex min-w-0 flex-col gap-2 text-app text-app-fg phone:text-[length:inherit]">
      <div>
        <div className="flex items-start gap-2">
          <p className="min-w-0 flex-1 font-medium wrap-anywhere">{unmarked(q.decision.what)}</p>
          {a?.choice === "talk" && <span className={cn(chip, "bg-app-amber-soft text-app-amber")}>{t("pd.talking")}</span>}
        </div>
        {kind}
      </div>
      {cites}
      {q.stuck && <p className={second}>{t(`pd.stuck.${q.stuck}`)}</p>}
      <div aria-label={unmarked(q.decision.what)} className="flex flex-col gap-1.75" role="group">
        {q.ask.options.map((o, i) => {
          const n = i + 1;
          const rec = n === q.ask.recommended;
          if (o.do === "talk" && a?.choice === "talk") return null;
          return (
            <button
              key={n}
              className={cn(
                "flex w-full cursor-pointer gap-2.5 rounded-app-card border border-app-line bg-app-card px-3 py-2.5 text-start shadow-app hover:border-app-mut disabled:cursor-default phone:min-h-app-touch",
                rec && "phone:order-first",
                chosen === n ? "border-app-fg bg-app-sel" : "disabled:opacity-60",
                focus,
              )}
              disabled={!!chosen}
              onClick={() => choose(n)}
              type="button"
            >
              {keys && <kbd className={cn(keycap, "mt-px")}>{n}</kbd>}
              <span className="min-w-0 flex-1">
                <span className="flex gap-2">
                  <span className="min-w-0 flex-1 font-medium wrap-anywhere">{labelOf(o.do, q)}</span>
                  {rec && <span className="shrink-0 text-app-mut text-app-xs">{t("board.recommended")}</span>}
                </span>
                <span className="mt-px block wrap-anywhere text-app-mut text-app-sm">{effectOf(o.do, !!pq.task)}</span>
              </span>
            </button>
          );
        })}
      </div>
      {writing ? (
        <textarea
          aria-label={t("pd.addWhy")}
          autoFocus
          className={cn(field, "disabled:opacity-60")}
          disabled={!!chosen}
          onChange={(e) => setDraft(whyKey, e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              e.preventDefault();
              e.stopPropagation();
              e.currentTarget.blur();
            }
          }}
          placeholder={t("pd.whyPlaceholder")}
          rows={2}
          value={why}
        />
      ) : (
        <div className="flex flex-wrap items-center gap-1">
          <button className={cn(smallButton, focus)} disabled={!!chosen} onClick={() => setWriting(true)} type="button">
            <PenLine />
            {t("pd.addWhy")}
          </button>
          {keys && (
            <span className="ms-auto flex items-center gap-1.5 text-app-mut text-app-sm phone:hidden">
              <kbd className={keycap}>{a?.choice === "talk" ? "1–2" : "1–3"}</kbd>
              {t("decision.keys.pick")}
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
    <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5 text-app-mut">
      <span>{t("pd.byKamar")}</span>
      {o && (
        <button
          className={cn(smallButton, "h-auto min-h-7 py-1 text-start text-app-fg wrap-anywhere phone:h-auto phone:min-h-app-touch", focus)}
          disabled={busy}
          onClick={() => {
            setBusy(true);
            undoable(t("pd.chose", { label: unmarked(labelOf(o.do, q)) }), () => api(base, { option: n }), { sub: unmarked(pq.title), undone: () => setBusy(false) });
            settled?.(o.do);
          }}
          type="button"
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
  // What the user makes of it stays when they close it without publishing.
  const key = `draft:${pq.pull}:${q.id}`;
  const [body, setBody] = useState(() => draftOf(key) || a.draft || "");
  const [busy, setBusy] = useState(false);
  if (a.posted) {
    return (
      <div className="flex flex-col gap-1.5 rounded-app-card bg-app-soft px-3.5 py-3">
        <p className="flex items-center gap-1.5 font-medium">
          <ExternalLink className="size-3.5 shrink-0" /> {t("pd.published")}
        </p>
        <p className={cn(prose, "whitespace-pre-wrap")}>{a.draft}</p>
      </div>
    );
  }
  if (a.dropped) return <p className={second}>{t("pd.dropped")}</p>;
  if (!drafted(a)) return null;
  async function act(action: "publish" | "drop") {
    setBusy(true);
    try {
      await api(base + "/draft", action === "publish" ? { action, body } : { action });
      setDraft(key, "");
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
    <div className="flex flex-col gap-2 rounded-app-card bg-app-soft px-3.5 py-3" data-draft={q.id}>
      <p className="font-medium">{t("pd.draft")}</p>
      <textarea
        aria-label={t("pd.draft")}
        className={cn(field, "disabled:opacity-60")}
        rows={5}
        value={body}
        disabled={busy}
        onChange={(e) => {
          setBody(e.target.value);
          setDraft(key, e.target.value);
        }}
      />
      <div className="text-app-mut text-app-sm">
        {t("pd.draftHint")}
        {pq.public && <> {t("pd.publicHint")}</>}
      </div>
      <div className="flex flex-wrap gap-2">
        <button className={cn(mainButton, focus)} disabled={busy || !body.trim()} onClick={() => act("publish")} type="button">
          {t("pd.publish")}
        </button>
        <button className={cn(plainButton, focus)} disabled={busy} onClick={() => act("drop")} type="button">
          {t("pd.drop")}
        </button>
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
