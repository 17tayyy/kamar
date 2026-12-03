import { Circle, CircleAlert, CircleCheck, CircleMinus, FileCode2 } from "lucide-react";
import type { Round } from "../api";
import { t } from "../i18n";

// WorkDone is each point of what the task says to do with where the agent says its change does it, as file:line, or
// why it did not, and what the agent says its change removes.
export function WorkDone({ round }: { round: Round }) {
  const work = round.work || [];
  const done = work.filter((w) => !w.not_done && w.where?.length).length;
  const removes = round.removes || [];
  return (
    <>
      <section className="tk-section">
        <div className="block-title">
          {t("work.title")}
          <span className={"tk-count" + (done === work.length ? " ok" : "")}>{t("work.done", { n: done, of: work.length })}</span>
        </div>
        <div className="tk-box tk-done">
          {work.map((w, i) => (
            <div className="tk-point" key={i}>
              <div className="tk-point-head">
                {w.not_done ? (
                  <CircleAlert size={15} className="tk-warn" />
                ) : w.where?.length ? (
                  <CircleCheck size={15} className="tk-ok" />
                ) : (
                  <Circle size={15} className="faint" />
                )}
                <div className="tk-point-text">{w.point}</div>
                <div className="tk-point-files">
                  {(w.where || []).map((at) => (
                    <span key={at} className="tk-file mono">
                      <FileCode2 size={12} /> {at}
                    </span>
                  ))}
                </div>
              </div>
              {w.not_done && <div className="tk-point-why">{t("work.notDone", { why: w.not_done })}</div>}
              {!w.not_done && !w.where?.length && <div className="tk-point-why">{t("work.none")}</div>}
            </div>
          ))}
        </div>
        {!!round.undone?.length && (
          <div className="evidence-dropped faint">
            {t("work.undone")}
            <ul>
              {round.undone.map((u) => (
                <li key={u}>{u}</li>
              ))}
            </ul>
          </div>
        )}
      </section>
      <section className="tk-section">
        <div className="block-title">{t("work.removes")}</div>
        {removes.length ? (
          <div className="tk-box tk-done">
            {removes.map((r) => (
              <div className="tk-point" key={r}>
                <div className="tk-point-head">
                  <CircleMinus size={15} className="faint" />
                  <div className="tk-point-text">{r}</div>
                </div>
              </div>
            ))}
          </div>
        ) : (
          <p className="faint">{t(round.removes_nothing ? "work.removesNothing" : "work.removesUnsaid")}</p>
        )}
      </section>
    </>
  );
}
