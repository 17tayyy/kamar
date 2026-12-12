import { MessageSquareText, PenLine } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api, changed, type Decision, type TaskLine } from "../api";
import { t } from "../i18n";
import { Reply } from "./GoOn";
import { Kbd } from "./Kbd";
import { later } from "./Toast";

type Option = Decision["options"][number];

// needsAgent says whether an option reaches the agent.
const needsAgent = (o: Option) => !o.does || o.does === "go_on";

const closingDoes: string[] = ["fix", "comment", "resolve", "resolve_next", "silence", "nothing"];

// closesError says whether a decision is the one that closes an error's investigation: kamar does what each of its
// options says, and there is no other answer to give its agent.
export const closesError = (d: Decision) => d.options.some((o) => !!o.does && closingDoes.includes(o.does));

// takesNote says whether a note can go with an option: to the agent, or into the task that fixes an error.
const takesNote = (o: Option) => needsAgent(o) || o.does === "fix";

// Decide is the decision a task waits on, answered with a click or the keys 1 to 4: an optional note goes with the
// option picked, and «Another answer» opens the box to answer in words. onLeave runs as the pick goes, and gives back
// what puts things back when the user takes it back, or when the task still waits after it. Without canGoOn the task's
// agent cannot go on, so only the options that do not reach it are left.
export function Decide({
  task,
  decision: d,
  keys = true,
  canGoOn: can = true,
  onLeave,
}: {
  task: TaskLine;
  decision: Decision;
  keys?: boolean;
  canGoOn?: boolean;
  onLeave?: () => () => void;
}) {
  const asks = task.state === "waiting";
  const canGoOn = can && !d.no_agent;
  const closing = closesError(d);
  const [chosen, setChosen] = useState<number>();
  const [writing, setWriting] = useState(false);
  const [note, setNote] = useState("");
  const [free, setFree] = useState(false);
  const noted = writing && !!note.trim();

  function choose(n: number) {
    const o = d.options.find((x) => x.option === n);
    if (!o || chosen || offOf(o)) return;
    const say = takesNote(o) ? note.trim() : "";
    setChosen(n);
    const back = onLeave?.();
    const undo = () => {
      setChosen(undefined);
      back?.();
    };
    later(
      t("decision.chose", { label: o.label }),
      async () => {
        try {
          await api(`/tasks/${task.id}/answer`, say ? { option: n, note: say } : { option: n });
        } catch (e) {
          undo();
          throw e;
        }
        changed();
        // Looking at it oneself leaves the task waiting as it is, with its decision.
        if (o.does === "look") undo();
      },
      { sub: task.task, onUndo: undo },
    );
  }

  // offOf says why an option cannot be picked now, if it cannot.
  function offOf(o: Option): string | undefined {
    if (!canGoOn && needsAgent(o)) return t("decision.cannotGoOn");
    if (noted && !takesNote(o)) return t("decision.noNote");
  }

  const pick = useRef(choose);
  pick.current = choose;
  const noting = useRef(false);
  noting.current = writing;
  useEffect(() => {
    if (!keys) return;
    function onKey(e: KeyboardEvent) {
      const el = e.target as HTMLElement;
      if (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName) || e.metaKey || e.ctrlKey || e.altKey) return;
      if (document.querySelector(".dialog, .overlay, .ctx-menu, .more-sheet")) return;
      if (e.key === "Escape" && noting.current) {
        closeNote();
      } else if (/^[1-4]$/.test(e.key)) {
        e.preventDefault();
        pick.current(Number(e.key));
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [keys]);

  const closeNote = () => {
    setWriting(false);
    setNote("");
  };

  return (
    <div className="dc">
      <div className="dc-q">{d.question}</div>
      {d.context && <div className="dc-ctx">{d.context}</div>}
      <div className="dc-opts" role="group" aria-label={d.question}>
        {d.options.map((o) => {
          const rec = o.option === d.recommended;
          const off = offOf(o);
          return (
            <button
              key={o.option}
              className={"btn dc-opt" + (rec ? " primary" : "") + (chosen === o.option ? " on" : "")}
              disabled={!!chosen || !!off}
              title={off}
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
      {writing && (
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
              // Esc keeps a note with text, out of the box, for the keys 1 to 4 to send it with their option.
              if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                if (note.trim()) e.currentTarget.blur();
                else closeNote();
              }
            }}
          />
          <span className="dc-note-keys">
            <Kbd k="Esc" label={note.trim() ? t("decision.keys.keep", { n: d.options.length }) : t("decision.keys.close")} />
          </span>
        </div>
      )}
      {free && (
        <Reply task={task} focus placeholder={asks ? t("ask.placeholder") : t("goOn.placeholder")} label={asks ? t("ask.send") : t("goOn.send")} onCancel={() => setFree(false)} />
      )}
      <div className="dc-more">
        {!writing && !free && (canGoOn || closing) && (
          <button className="btn quiet" disabled={!!chosen} onClick={() => setWriting(true)}>
            <PenLine size={13} /> {t("decision.addNote")}
          </button>
        )}
        {!free && canGoOn && !closing && (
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
        {keys && !writing && !free && (
          <span className="dc-keys">
            <Kbd k={"1–" + d.options.length} label={t("decision.keys.pick")} />
          </span>
        )}
      </div>
    </div>
  );
}
