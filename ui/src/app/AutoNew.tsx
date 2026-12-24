import { CalendarClock, Eye } from "lucide-react";
import { useState } from "react";
import { toast } from "~/components/Toast";
import { autoAddress, type Auto, type AutoItem } from "~/data/auto";
import { draftOf, lasting, setDraft, useDraft } from "~/data/drafts";
import type { GuardKind } from "~/data/work";
import { t } from "~/i18n";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { navigate, query } from "~/router";
import { createGuard, createSchedule, lacksGuard, lacksSchedule, mergedSchedule, nameFrom, newGuard, newSchedule, type Edit, type GuardForm, type ScheduleForm } from "./autoEdit";
import { GuardFields, KindField, NameField, ScheduleFields } from "./AutoFields";
import { focus, mainButton } from "./look";
import { usePressed } from "./pressed";

const sorts = [
  ["schedule", CalendarClock, "auto.schedules"],
  ["watch", Eye, "auto.guards"],
] as const;

// What is written of a new one stays on this device until kamar has made it, apart for each sort.
const keyOf = (is: AutoItem["is"]) => lasting("auto:new:" + is);

function read<F>(written: string): Partial<F> {
  try {
    return written ? (JSON.parse(written) as Partial<F>) : {};
  } catch {
    return {};
  }
}

function useNew<F>(is: AutoItem["is"], formOf: (written: Partial<F>) => F, merged: (form: F, patch: Partial<F>) => Partial<F>): Edit<F> {
  const key = keyOf(is);
  const form = formOf(read<F>(useDraft(key)));
  const latest = () => formOf(read<F>(draftOf(key)));
  const set = async (patch: Partial<F>) => {
    setDraft(key, JSON.stringify({ ...read<F>(draftOf(key)), ...merged(latest(), patch) }));
    return "took" as const;
  };
  return { form, latest, set };
}

interface Props {
  is?: AutoItem["is"];
  data: Auto;
  full: boolean;
}

// AutoNew makes a new one: which sort it is first, and then all it says, with what is usual already there. It is not there
// until the user makes it, and then it is what is open.
export function AutoNew({ is, data, full }: Props) {
  const halves = { schedule: useDraft(keyOf("schedule")), watch: useDraft(keyOf("watch")) };
  const presses = usePressed();
  return (
    <>
      <div className="min-h-0 flex-1 overflow-y-auto [scrollbar-color:var(--app-track)_transparent] [scrollbar-width:thin]" data-new={is ?? ""} {...presses}>
        <div className={cn("relative px-5 pt-1.5 pb-7 phone:px-4", full && "mx-auto w-full max-w-198 px-9 pt-7.5")}>
          <h2 className="mb-3.5 text-pretty font-semibold text-lg leading-[1.32] tracking-[-.016em]">{t("auto.new.asks")}</h2>
          {sorts.map(([sort, Icon, label], i) => (
            <button
              aria-pressed={sort === is}
              autoFocus={!is && !i}
              className={cn(
                "mb-1.75 flex w-full cursor-pointer gap-2.5 rounded-app-card border border-app-line bg-app-card px-3 py-2.5 text-start shadow-app hover:border-app-mut aria-pressed:border-app-fg aria-pressed:ring-1 aria-pressed:ring-app-fg phone:min-h-app-touch",
                focus,
              )}
              data-sort={sort}
              key={sort}
              onClick={() => navigate(autoAddress({ work: sort + ":new" }), true)}
              type="button"
            >
              <Icon aria-hidden="true" className="mt-0.75 size-3.5 shrink-0 text-app-mut" />
              <span className="min-w-0 flex-1">
                <span className="block font-medium">{t(label)}</span>
                <span className="block text-app-mut text-app-sm">{t(`auto.new.${sort}.hint`)}</span>
                {!is && halves[sort] && (
                  <span className="mt-0.5 block text-app-amber text-app-sm" data-half="">
                    {t("auto.new.half")}
                  </span>
                )}
              </span>
            </button>
          ))}
          {is && <div className="h-3" />}
          {is === "schedule" && <NewSchedule data={data} />}
          {is === "watch" && <NewGuard data={data} />}
        </div>
      </div>
      {is && <Make data={data} full={full} is={is} key={is} />}
    </>
  );
}

function useNewSchedule(data: Auto) {
  const normal = newSchedule(data.options, useStored(projectKey));
  return useNew<ScheduleForm>(
    "schedule",
    (written) => ({ ...normal, ...written }),
    (form, patch) => (patch.when ? { when: mergedSchedule(form, patch).when } : patch),
  );
}

function useNewGuard(data: Auto) {
  const project = useStored(projectKey);
  return useNew<GuardForm>(
    "watch",
    (written) => ({ ...newGuard(data.options, project, written.kind), ...written }),
    (_, patch) => patch,
  );
}

function NewSchedule({ data }: { data: Auto }) {
  const edit = useNewSchedule(data);
  return <ScheduleFields edit={edit} named={<NameField edit={edit} hint={nameFrom(edit.form.text) || t("auto.nameHint")} />} options={data.options} />;
}

function NewGuard({ data }: { data: Auto }) {
  const edit = useNewGuard(data);
  // Another kind has its own of the rest, but for the name and the computer.
  const pick = (kind: GuardKind) => {
    const { name, machine } = read<GuardForm>(draftOf(keyOf("watch")));
    setDraft(keyOf("watch"), JSON.stringify({ kind, name, machine }));
  };
  const named = (
    <>
      <KindField now={edit.form.kind} pick={pick} />
      <NameField edit={edit} hint={t(`auto.name.${edit.form.kind}`)} />
    </>
  );
  return <GuardFields edit={edit} named={named} options={data.options} />;
}

function Make({ is, data, full }: Required<Props>) {
  const [schedule, guard] = [useNewSchedule(data), useNewGuard(data)];
  const [busy, setBusy] = useState(false);
  const lacks = is === "schedule" ? lacksSchedule(schedule.form) : lacksGuard(guard.form);
  const make = async () => {
    if (busy || lacks) return;
    setBusy(true);
    const written = draftOf(keyOf(is));
    const made = await (is === "schedule" ? createSchedule(schedule.latest(), data) : createGuard(guard.latest(), data));
    setBusy(false);
    if (!made) return;
    // What was written while it was being made is of the next one.
    if (draftOf(keyOf(is)) === written) setDraft(keyOf(is), "");
    // Who went elsewhere meanwhile stays there.
    const to = autoAddress({ work: made.id });
    if (location.pathname === "/schedules" && query("work") === is + ":new") navigate(to, true);
    else toast(t("auto.made", { name: made.name }), { ms: 5_000, open: () => navigate(to) });
  };
  return (
    <footer
      className={cn(
        "flex shrink-0 items-center gap-2 border-app-line border-t px-5 py-2.75 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))] [&>*]:flex-1",
        full && "justify-end [&>*]:min-w-30 [&>*]:flex-none",
      )}
      data-foot=""
    >
      <button className={cn(mainButton, focus)} data-deed="make" disabled={busy || lacks} onClick={() => void make()} type="button">
        {t("auto.new.make")}
      </button>
    </footer>
  );
}
