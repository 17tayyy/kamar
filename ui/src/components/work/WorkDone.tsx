import { Circle, CircleAlert, CircleCheck, CircleMinus, FileCode2 } from "lucide-react";
import type { Round } from "~/data/work";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";

// WorkDone is each point of what the task says to do with where the agent says its change does it, as file:line, or
// why it did not, and what the agent says its change removes.
export function WorkDone({ round }: { round: Round }) {
  const work = round.work || [];
  const done = work.filter((w) => !w.not_done && w.where?.length).length;
  const removes = round.removes || [];
  return (
    <>
      <section className="mt-5">
        <div className="flex items-center gap-2 mx-0 mb-3 text-sm font-medium first:mt-0 mt-0">
          {t("work.title")}
          <span className={cn("text-warning-foreground text-xs font-medium" + (done === work.length ? " text-success-foreground" : ""))}>
            {t("work.done", { n: done, of: work.length })}
          </span>
        </div>
        <div className="rounded-lg bg-popover border">
          {work.map((w, i) => (
            <div className="px-3.5 py-[11px]" key={i}>
              <div className="grid [grid-template-columns:16px_minmax(0,_1fr)_auto] items-start gap-2.5 [&>svg]:mt-0.5 max-md:[grid-template-columns:16px_minmax(0,_1fr)]">
                {w.not_done ? (
                  <CircleAlert size={15} className="text-warning-foreground fill-warning/18" />
                ) : w.where?.length ? (
                  <CircleCheck size={15} className="text-success-foreground fill-success/18" />
                ) : (
                  <Circle size={15} className="text-muted-foreground" />
                )}
                <div className="text-foreground">{w.point}</div>
                <div className="flex flex-wrap justify-end gap-y-1 gap-x-3 max-w-70 pt-0.5 max-md:[grid-column:2] max-md:justify-start max-md:max-w-none">
                  {(w.where || []).map((at) => (
                    <span key={at} className="inline-flex items-center gap-[5px] text-muted-foreground whitespace-nowrap font-mono text-[0.92em]">
                      <FileCode2 size={12} /> {at}
                    </span>
                  ))}
                </div>
              </div>
              {w.not_done && <div className="mr-0 ml-6.5 mt-1 mb-0 text-muted-foreground text-xs">{t("work.notDone", { why: w.not_done })}</div>}
              {!w.not_done && !w.where?.length && <div className="mr-0 ml-6.5 mt-1 mb-0 text-muted-foreground text-xs">{t("work.none")}</div>}
            </div>
          ))}
        </div>
        {!!round.undone?.length && (
          <div className="text-xs [&_ul]:mx-0 [&_ul]:mt-1 [&_ul]:mb-0 [&_ul]:pl-4.5 mt-2.5 text-muted-foreground">
            {t("work.undone")}
            <ul>
              {round.undone.map((u) => (
                <li key={u}>{u}</li>
              ))}
            </ul>
          </div>
        )}
      </section>
      <section className="mt-5">
        <div className="flex items-center gap-2 mx-0 mb-3 text-sm font-medium first:mt-0 mt-0">{t("work.removes")}</div>
        {removes.length ? (
          <div className="rounded-lg bg-popover border">
            {removes.map((r) => (
              <div className="px-3.5 py-[11px]" key={r}>
                <div className="grid [grid-template-columns:16px_minmax(0,_1fr)_auto] items-start gap-2.5 [&>svg]:mt-0.5 max-md:[grid-template-columns:16px_minmax(0,_1fr)]">
                  <CircleMinus size={15} className="text-muted-foreground" />
                  <div className="text-foreground">{r}</div>
                </div>
              </div>
            ))}
          </div>
        ) : (
          <p className="text-muted-foreground">{t(round.removes_nothing ? "work.removesNothing" : "work.removesUnsaid")}</p>
        )}
      </section>
    </>
  );
}
