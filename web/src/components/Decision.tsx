import { MessageSquareText, PenLine } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, changed, type Decision, type TaskLine } from "../api";
import { t } from "../i18n";
import { Reply } from "./GoOn";
import { Kbd } from "./Kbd";
import { dismiss, toast } from "./Toast";

type Option = Decision["options"][number];

// How long a pick waits before it is sent, while its toast lets the user take it back.
const undoFor = 5000;

// takesNote says whether an option reaches the agent, and so whether a note can go with it.
const takesNote = (o: Option) => !o.does || o.does === "go_on";

// Decide is the decision a task waits on, answered with a click or the keys 1 to 4: an optional note goes with the
// option picked, and «Another answer» opens the box to answer in words. onLeave runs as the pick goes, and gives back
// what puts things back when the user takes it back.
export function Decide({ task, decision: d, keys = true, onLeave }: { task: TaskLine; decision: Decision; keys?: boolean; onLeave?: () => () => void }) {
  const asks = task.state === "waiting";
  const [chosen, setChosen] = useState<number>();
  const [noting, setNoting] = useState(false);
  const [note, setNote] = useState("");
  const [free, setFree] = useState(false);
  const noted = noting && !!note.trim();

  function choose(n: number) {
    const o = d.options.find((x) => x.option === n);
    if (!o || chosen || (noted && !takesNote(o))) return;
    const say = takesNote(o) ? note.trim() : "";
    setChosen(n);
    const back = onLeave?.();
    let undone = false;
    const id = toast(t("decision.chose", { label: o.label }), {
      sub: task.task,
      kind: "info",
      ms: undoFor,
      undo: () => {
        undone = true;
        dismiss(id);
        setChosen(undefined);
        back?.();
      },
    });
    window.setTimeout(async () => {
      if (undone) return;
      try {
        await api(`/tasks/${task.id}/answer`, say ? { option: n, note: say } : { option: n });
        changed();
        // Looking at it oneself leaves the task waiting as it is, with its decision.
        if (o.does === "look") setChosen(undefined);
      } catch (e) {
        toast((e as Error).message, { kind: "error" });
        setChosen(undefined);
        back?.();
      }
    }, undoFor);
  }

  const pick = useRef(choose);
  pick.current = choose;
  useEffect(() => {
    if (!keys) return;
    function onKey(e: KeyboardEvent) {
      const el = e.target as HTMLElement;
      if (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName) || e.metaKey || e.ctrlKey || e.altKey) return;
      if (document.querySelector(".dialog, .overlay, .ctx-menu, .more-sheet")) return;
      if (/^[1-4]$/.test(e.key)) {
        e.preventDefault();
        pick.current(Number(e.key));
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [keys]);

  const closeNote = () => {
    setNoting(false);
    setNote("");
  };

  return (
    <div className="dc">
      <div className="dc-q">{d.question}</div>
      {d.context && <div className="dc-ctx">{d.context}</div>}
      <div className="dc-opts" role="group" aria-label={d.question}>
        {d.options.map((o) => {
          const rec = o.option === d.recommended;
          const off = noted && !takesNote(o);
          return (
            <button
              key={o.option}
              className={"btn dc-opt" + (rec ? " primary" : "") + (chosen === o.option ? " on" : "")}
              disabled={!!chosen || off}
              title={off ? t("decision.noNote") : undefined}
              onClick={() => choose(o.option)}
            >
              <span className="dc-opt-head">
                {keys && <Kbd k={String(o.option)} />}
                <span className="dc-label">{o.label}</span>
                {rec && <span className="dc-rec">{t("decision.recommended")}</span>}
              </span>
              {o.effect && <span className="dc-effect">{o.effect}</span>}
            </button>
          );
        })}
      </div>
      {noting && (
        <div className="dc-note">
          <textarea
            className="textarea"
            rows={2}
            value={note}
            autoFocus
            disabled={!!chosen}
            placeholder={t("decision.notePlaceholder")}
            onChange={(e) => setNote(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                closeNote();
              }
            }}
          />
          <span className="dc-note-keys">
            <Kbd k="Esc" label={t("decision.keys.close")} />
          </span>
        </div>
      )}
      {free && (
        <Reply
          task={task}
          focus
          placeholder={asks ? t("ask.placeholder") : t("goOn.placeholder")}
          label={asks ? t("ask.send") : t("goOn.send")}
          onCancel={() => setFree(false)}
        />
      )}
      <div className="dc-more">
        {!noting && !free && (
          <button className="btn quiet" disabled={!!chosen} onClick={() => setNoting(true)}>
            <PenLine size={13} /> {t("decision.addNote")}
          </button>
        )}
        {!free && (
          <button
            className="btn quiet"
            disabled={!!chosen}
            onClick={() => {
              closeNote();
              setFree(true);
            }}
          >
            <MessageSquareText size={13} /> {t("decision.other")}
          </button>
        )}
        {keys && !noting && !free && (
          <span className="dc-keys">
            <Kbd k={"1–" + d.options.length} label={t("decision.keys.pick")} />
          </span>
        )}
      </div>
    </div>
  );
}
