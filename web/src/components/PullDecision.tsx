import { CircleCheck, ExternalLink, PenLine, Sparkle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, changed, drafted, type PullQuestion, type PullQuestions } from "../api";
import { t, type Key } from "../i18n";
import { link } from "../router";
import { Chip } from "./Chip";
import { Kbd } from "./Kbd";
import { later, toast } from "./Toast";

type Do = PullQuestion["ask"]["options"][number]["do"];

function labelOf(d: Do, q: PullQuestion): string {
  if (d === "change") return t("pd.change", { instead: q.decision.instead || "" });
  return t(d === "keep" ? "pd.keep" : "pd.talk");
}

function effectOf(d: Do, ours: boolean): string {
  if (d === "change") return t(ours ? "pd.changeTask" : "pd.changeOther");
  return t(d === "keep" ? "pd.keepDoes" : "pd.talkDoes");
}

// PullDecide is a decision of a pull request put to the user, or what they answered to it: leave it, change it or
// talk it over, with why if they want, by a click or the keys 1 to 3. The recommended option follows the decisions of
// their brain, which the context cites.
export function PullDecide({ pq, q, keys = false }: { pq: PullQuestions; q: PullQuestion; keys?: boolean }) {
  const [chosen, setChosen] = useState<number>();
  const [writing, setWriting] = useState(false);
  const [why, setWhy] = useState("");
  const base = `/pulls/${pq.repo}/${pq.number}/decisions/${q.id}`;
  const a = q.answer;
  const open = !a || a.choice === "talk";

  function choose(n: number) {
    const o = q.ask.options[n - 1];
    if (!o || chosen || !open || (o.do === "talk" && a?.choice === "talk")) return;
    setChosen(n);
    const note = why.trim();
    later(
      t("pd.chose", { label: labelOf(o.do, q) }),
      async () => {
        try {
          await api(base, note ? { option: n, note } : { option: n });
        } catch (e) {
          setChosen(undefined);
          throw e;
        }
        // Talking it over leaves the question open, to answer later.
        if (o.do === "talk") setChosen(undefined);
        changed();
      },
      { sub: pq.title, onUndo: () => setChosen(undefined) },
    );
  }

  const pick = useRef(choose);
  pick.current = choose;
  useEffect(() => {
    if (!keys || !open) return;
    function onKey(e: KeyboardEvent) {
      const el = e.target as HTMLElement;
      if (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName) || e.metaKey || e.ctrlKey || e.altKey) return;
      if (document.querySelector(".dialog, .overlay, .ctx-menu, .more-sheet")) return;
      if (/^[1-3]$/.test(e.key)) {
        e.preventDefault();
        pick.current(Number(e.key));
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [keys, open]);

  const kind = q.decision.kind && <Chip tone={q.decision.kind === "product" ? "purple" : "blue"}>{t(("pd.kind." + q.decision.kind) as Key)}</Chip>;
  const cites = q.cites && <div className="dc-ctx">{t(q.against ? "pd.against" : "pd.follows", { name: q.cites.name, description: q.cites.description })}</div>;

  if (!open && a) {
    return (
      <div className="dc pd">
        <div className="pd-head">
          {kind}
          <span className="dc-q">{q.decision.what}</span>
        </div>
        {/* A review comment the user drafted to ask for changes has no decision behind it: only its draft shows. */}
        {(q.decision.instead || a.choice !== "change") && (
          <div className="pd-done">
            <CircleCheck size={13} />
            <span>{a.choice === "keep" ? t("pd.kept") : t("pd.changed", { instead: q.decision.instead || "" })}</span>
            {a.proposal && (
              <span className="faint">
                <Sparkle size={12} /> {t("pd.proposal")}
              </span>
            )}
            {a.task && <a {...link(`/tasks/${a.task}`)}>{t(a.choice === "keep" ? "pd.taskBack" : "pd.task", { id: a.task })}</a>}
          </div>
        )}
        {a.note && <div className="dc-ctx">{a.note}</div>}
        {a.by_kamar && <ByKamar pq={pq} q={q} base={base} />}
        {a.draft && <Draft pq={pq} q={q} base={base} />}
      </div>
    );
  }

  return (
    <div className="dc pd">
      <div className="pd-head">
        {kind}
        <span className="dc-q">{q.decision.what}</span>
        {a?.choice === "talk" && <Chip tone="orange">{t("pd.talking")}</Chip>}
      </div>
      {cites}
      {q.stuck && <div className="dc-ctx">{t("pd.stuck", { why: q.stuck })}</div>}
      <div className="dc-opts" role="group" aria-label={q.decision.what}>
        {q.ask.options.map((o, i) => {
          const n = i + 1;
          const rec = n === q.ask.recommended;
          if (o.do === "talk" && a?.choice === "talk") return null;
          return (
            <button key={n} className={"btn dc-opt" + (rec ? " primary" : "") + (chosen === n ? " on" : "")} disabled={!!chosen} onClick={() => choose(n)}>
              <span className="dc-opt-head">
                {keys && <Kbd k={String(n)} />}
                <span className="dc-label">{labelOf(o.do, q)}</span>
                {rec && <span className="dc-rec">{t("decision.recommended")}</span>}
              </span>
              <span className="dc-effect">{effectOf(o.do, !!pq.task)}</span>
            </button>
          );
        })}
      </div>
      {writing ? (
        <div className="dc-note">
          <textarea
            className="textarea"
            rows={2}
            value={why}
            autoFocus
            disabled={!!chosen}
            placeholder={t("pd.whyPlaceholder")}
            onChange={(e) => setWhy(e.target.value)}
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
        <div className="dc-more">
          <button className="btn quiet" disabled={!!chosen} onClick={() => setWriting(true)}>
            <PenLine size={13} /> {t("pd.addWhy")}
          </button>
          {keys && (
            <span className="dc-keys">
              <Kbd k={a?.choice === "talk" ? "1–2" : "1–3"} label={t("decision.keys.pick")} />
            </span>
          )}
        </div>
      )}
    </div>
  );
}

// ByKamar says kamar answered a decision alone with the recommended option, and lets the user take the other one.
function ByKamar({ pq, q, base }: { pq: PullQuestions; q: PullQuestion; base: string }) {
  const [busy, setBusy] = useState(false);
  const n = q.ask.options.findIndex((o) => o.do !== "talk" && o.do !== q.answer?.choice) + 1;
  const o = q.ask.options[n - 1];
  return (
    <div className="dc-ctx">
      {t("pd.byKamar")}{" "}
      {o && (
        <button
          className="btn quiet"
          disabled={busy}
          onClick={() => {
            setBusy(true);
            later(
              t("pd.chose", { label: labelOf(o.do, q) }),
              async () => {
                try {
                  await api(base, { option: n });
                } catch (e) {
                  setBusy(false);
                  throw e;
                }
                changed();
              },
              { sub: pq.title, onUndo: () => setBusy(false) },
            );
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
function Draft({ pq, q, base }: { pq: PullQuestions; q: PullQuestion; base: string }) {
  const a = q.answer!;
  const [body, setBody] = useState(a.draft || "");
  const [busy, setBusy] = useState(false);
  if (a.posted) {
    return (
      <div className="pd-draft">
        <div className="pd-draft-head">
          <ExternalLink size={13} /> {t("pd.published")}
        </div>
        <div className="pd-draft-text">{a.draft}</div>
      </div>
    );
  }
  if (a.dropped) return <div className="dc-ctx">{t("pd.dropped")}</div>;
  if (!drafted(a)) return null;
  async function act(action: "publish" | "drop") {
    setBusy(true);
    try {
      await api(base + "/draft", action === "publish" ? { action, body } : { action });
      toast(t(action === "publish" ? "pd.published" : "pd.dropped"));
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="pd-draft">
      <div className="pd-draft-head">{t("pd.draft")}</div>
      <textarea className="textarea" rows={5} value={body} disabled={busy} onChange={(e) => setBody(e.target.value)} />
      <div className="faint pd-hint">
        {t("pd.draftHint")}
        {pq.public && <> {t("pd.publicHint")}</>}
      </div>
      <div className="pd-draft-acts">
        <button className="btn primary" disabled={busy || !body.trim()} onClick={() => act("publish")}>
          {t("pd.publish")}
        </button>
        <button className="btn quiet" disabled={busy} onClick={() => act("drop")}>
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
    <div className="pd-list">
      {pq.questions.map((q, i) => (
        <PullDecide key={q.id} pq={pq} q={q} keys={keys && i === first} />
      ))}
    </div>
  );
}
