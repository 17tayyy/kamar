import { CalendarCheck, Hand, Zap } from "lucide-react";
import { PlaceIcon, placeName } from "~/components/work/MachinePicker";
import { Markdown } from "~/components/work/Markdown";
import { afterKey, type After, type Board } from "~/data/board";
import { lasting, moveDraft, setDraft, useDraft } from "~/data/drafts";
import type { FrameData } from "~/data/frame";
import type { TaskView } from "~/data/work";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { plain as unmarked } from "~/work/fold";
import { Editable } from "./Editable";
import { Behind, beforeOf, Pick } from "./ItemPanel";
import { box, focus, prose, smallButton } from "./look";
import { placeChoices } from "./ownActions";
import { editWait } from "./waitActions";
import { beyond, Datum, H3 } from "./WorkParts";

// What a work that waits to start has in its panel, where it is changed as an issue of kamar's own is.

const textKey = (id: string) => lasting(`task:${id}:text`);

// afterOf is what a work goes behind, with the titles the board gives.
function afterOf(task: TaskView, board?: Board): After[] {
  const named = board?.issues.find((i) => i.task === task.id)?.after ?? [];
  return (task.after ?? []).map((id) => named.find((a) => afterKey(a) === id) ?? (/^[A-Z]{3}-\d+$/.test(id) ? { issue: id } : { task: id }));
}

export const titleOfAfter = (a: After) => (a.title && unmarked(a.title)) || afterKey(a);

// WaitText is what a work has to do, edited where it is read; writes says whether the user is in its field.
export function WaitText({ task, writes }: { task: TaskView; writes: (now: boolean) => void }) {
  const more = beyond(task);
  return (
    <div onBlur={() => writes(false)} onFocus={(e) => writes(e.target instanceof HTMLTextAreaElement)}>
      <H3>{t("detail.todo")}</H3>
      <Editable draft={textKey(task.id)} name={t("detail.todo")} needed onSave={(text) => editWait(task, { text })} value={task.asked}>
        {more ? <Markdown className={prose} text={more} /> : <p className="text-app-mut">{t("detail.wait.only")}</p>}
      </Editable>
    </div>
  );
}

// Demoted says that what a work went behind did not get in, so that it waits for the user again.
export function Demoted({ task, board }: { task: TaskView; board?: Board }) {
  if (!task.demoted) return null;
  const { after } = task.demoted;
  const of = afterOf(task, board).find((a) => afterKey(a) === after);
  return (
    <p className="mb-3.5 wrap-anywhere rounded-app-card bg-app-soft px-3.5 py-2.5 text-app-fg2" data-demoted={after}>
      {t("detail.wait.demoted", { title: of ? titleOfAfter(of) : after })}
    </p>
  );
}

// Unsent is what the user wrote of a work that went to the queue, or started, before kamar had it.
export function Unsent({ task }: { task: TaskView }) {
  const key = textKey(task.id);
  const written = useDraft(key);
  if (!written || written === task.asked || task.state === "backlog" || task.state === "cancelled") return null;
  return (
    <div className={cn(box, "mb-3.5 px-3.5 py-3")} data-unsent-text="">
      <p className="font-medium text-app-amber">{t(task.state === "queued" ? "detail.wait.unsentQueued" : "detail.wait.unsent")}</p>
      <p className="mt-1.5 max-h-60 overflow-y-auto whitespace-pre-wrap wrap-anywhere text-app-fg2">{written}</p>
      <div className="mt-2.5 flex flex-wrap gap-2">
        {task.state === "running" && (
          <button className={cn(smallButton, focus)} onClick={() => moveDraft(key, task.id)} type="button">
            {t("detail.wait.tell")}
          </button>
        )}
        <button className={cn(smallButton, focus)} onClick={() => setDraft(key, "")} type="button">
          {t("own.forget")}
        </button>
      </div>
    </div>
  );
}

const modes = { manual: Hand, auto: Zap, ask: CalendarCheck };

// WaitRail is where a work that waits runs, how it starts and what it goes behind.
export function WaitRail({ task, board, frame }: { task: TaskView; board?: Board; frame: FrameData }) {
  const machine = task.machine || "server";
  const mode = task.start ?? "manual";
  const Mode = modes[mode];
  const after = afterOf(task, board);
  return (
    <>
      <Datum label={t("own.computer")}>
        <Pick choices={placeChoices(frame.computers)} name={t("own.computer")} now={machine} pick={(to) => void editWait(task, { machine: to })}>
          <PlaceIcon machine={machine === "server" ? "" : machine} size={14} />
          <span className="truncate">{placeName(machine)}</span>
        </Pick>
      </Datum>
      <Datum label={t("own.starts")}>
        <Pick
          choices={(["manual", "auto"] as const).map((value) => ({
            value,
            label: t(`detail.wait.starts.${value}`),
            mark: value === "auto" ? <Zap size={14} /> : <Hand size={14} />,
          }))}
          name={t("own.starts")}
          now={mode}
          pick={(to) => void editWait(task, { start_mode: to as "manual" | "auto" })}
        >
          <Mode />
          <span className="truncate">{t(`detail.wait.starts.${mode}`)}</span>
        </Pick>
      </Datum>
      {/* One that waits for the user's OK starts with it, whatever others do. */}
      {mode !== "ask" && (
        <Datum label={t("own.after")}>
          <Behind after={after} before={beforeOf(board, after, (i) => i.task === task.id)} none={t("detail.wait.nothing")} save={(to) => void editWait(task, { after: to })} />
        </Datum>
      )}
    </>
  );
}
