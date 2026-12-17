import { CalendarClock, ShieldCheck } from "lucide-react";
import { useState } from "react";
import { Button } from "~/components/ui/button";
import { toneDot } from "~/components/work/Chip";
import { Failure } from "~/components/work/Form";
import { useData } from "~/data/api";
import { usePaged } from "~/data/paged";
import type { AnyRun } from "~/data/work";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { at as clockAt } from "~/work/format";
import { guardRunSays } from "~/work/guards";
import { scoped, useProject } from "~/work/project";
import { afterRun, dayAt, runSays, type Said } from "~/work/schedules";

// RunText is what a run says, as a link to its task or to what set it off when there is one.
export function RunText({ said }: { said: Said }) {
  const look = "underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground";
  if (said.task)
    return (
      <a className={look} {...link("/tasks/" + said.task)}>
        {said.text}
      </a>
    );
  if (said.url)
    return (
      <a className={look} href={said.url} rel="noopener noreferrer" target="_blank">
        {said.text}
      </a>
    );
  return <>{said.text}</>;
}

// RunLine is one run in the history of its scheduled task or its guard.
export function RunLine({ said, at, zone, note }: { said: Said; at: string; zone?: string; note?: string }) {
  return (
    <li className="flex items-start gap-2 text-xs leading-5">
      <span aria-hidden="true" className={cn("mt-1.75 size-1.5 shrink-0 rounded-full", toneDot[said.tone])} />
      <span className="wrap-anywhere min-w-0 flex-1">
        <RunText said={said} />
        {note && <span className="text-muted-foreground"> · {note}</span>}
      </span>
      <time className="shrink-0 text-muted-foreground tabular-nums" dateTime={at} title={clockAt(at)}>
        {dayAt(at, zone)}
      </time>
    </li>
  );
}

const few = 5;

function Run({ r }: { r: AnyRun }) {
  const said = r.schedule ? runSays(r.schedule) : guardRunSays(r.kind!, r.guard!, r.cap);
  const Icon = r.schedule ? CalendarClock : ShieldCheck;
  return (
    <li className="flex items-start gap-2.5 px-5 py-1.5 text-sm max-md:px-4">
      <Icon aria-label={t(r.schedule ? "runs.schedule" : "runs.guard")} className="mt-0.75 size-3.5 shrink-0 text-muted-foreground" />
      <span className="flex min-w-0 flex-1 flex-wrap gap-x-2.5">
        <a className="max-w-full truncate font-medium hover:underline" {...link(`${r.schedule ? "/schedules" : "/guards"}?open=${r.id}`)}>
          {r.name}
        </a>
        <span className="wrap-anywhere inline-flex min-w-0 items-start gap-2 text-muted-foreground">
          <span aria-hidden="true" className={cn("mt-1.75 size-1.5 shrink-0 rounded-full", toneDot[said.tone])} />
          <span className="min-w-0">
            <RunText said={said} />
            {r.schedule?.by === "hand" && <> · {t("sched.byHand")}</>}
          </span>
        </span>
      </span>
      <time className="shrink-0 text-muted-foreground text-xs leading-5 tabular-nums" dateTime={r.at} title={clockAt(r.at)}>
        {dayAt(r.at, r.zone)}
      </time>
    </li>
  );
}

// AllRuns is every run, a page at a time.
function AllRuns({ project, onFewer }: { project: string; onFewer: () => void }) {
  const paged = usePaged<AnyRun>(scoped("/runs?", project), afterRun);
  return (
    <>
      <ul>
        {paged.items?.map((r) => (
          <Run key={r.cursor} r={r} />
        ))}
      </ul>
      {paged.error && <Failure>{t("common.error", { why: paged.error })}</Failure>}
      <div className="flex gap-1 px-3.5 pt-1 max-md:px-2.5">
        {paged.more && (
          <Button disabled={paged.loading} onClick={paged.loadMore} size="sm" variant="ghost-muted">
            {paged.loading ? t("common.loading") : t("common.more")}
          </Button>
        )}
        <Button onClick={onFewer} size="sm" variant="ghost-muted">
          {t("runs.fewer")}
        </Button>
      </div>
    </>
  );
}

// LatestRuns is what the scheduled tasks and the guards did lately, together: the latest few, and all of them once the
// user asks, of the project the user has chosen. The pages of both have it.
export function LatestRuns() {
  const project = useProject();
  const [all, setAll] = useState(false);
  const { data, error } = useData<AnyRun[]>(scoped(`/runs?limit=${few + 1}`, project));
  if (error && !data)
    return (
      <div className="px-5 pt-3 max-md:px-4">
        <Failure>{t("common.error", { why: error })}</Failure>
      </div>
    );
  if (!data?.length) return null;
  return (
    <section aria-label={t("runs.latest")} className="border-b pt-3 pb-2.5">
      <h2 className="px-5 pb-1 font-medium text-sm max-md:px-4">
        {t("runs.latest")} <span className="font-normal text-muted-foreground text-xs">· {t("runs.hint")}</span>
      </h2>
      {all ? (
        <AllRuns project={project} onFewer={() => setAll(false)} />
      ) : (
        <>
          <ul>
            {data.slice(0, few).map((r) => (
              <Run key={r.cursor} r={r} />
            ))}
          </ul>
          {data.length > few && (
            <div className="px-3.5 pt-1 max-md:px-2.5">
              <Button onClick={() => setAll(true)} size="sm" variant="ghost-muted">
                {t("runs.all")}
              </Button>
            </div>
          )}
        </>
      )}
    </section>
  );
}
