import { CalendarClock, Play, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { AutoRow } from "~/components/work/AutoRow";
import { Chip } from "~/components/work/Chip";
import { Empty } from "~/components/work/Empty";
import { Failure, Hint, Input, Labeled, Segments, SidePanel, Switch, Textarea, Toggles } from "~/components/work/Form";
import { LatestRuns, RunLine } from "~/components/work/LatestRuns";
import { NotUpdated } from "~/components/work/NotUpdated";
import { anyMachine, placeName } from "~/components/work/MachinePicker";
import { Select } from "~/components/work/Select";
import { Skeleton } from "~/components/work/Skeleton";
import { Topbar } from "~/components/work/Topbar";
import { act, undoable } from "~/data/act";
import { api, changed, useData } from "~/data/api";
import type { Machine, Schedule, ScheduleRun, Status, When } from "~/data/work";
import { t } from "~/i18n";
import { useEscape } from "~/lib/escape";
import { useListKeys } from "~/lib/listKeys";
import { cn } from "~/lib/utils";
import { navigate, query, useAddress } from "~/router";
import { shortRepo } from "~/work/format";
import { scoped, useProject } from "~/work/project";
import { dayAt, dayName, onOne, runSays, week, whenText } from "~/work/schedules";

const open = (id?: string) => navigate("/schedules" + (id ? "?open=" + id : ""), true);

async function runNow(s: Schedule) {
  let run: ScheduleRun | undefined;
  const ran = await act(async () => {
    run = (await api<{ run: ScheduleRun }>(`/schedules/${s.id}/run`, {})).run;
  });
  if (ran && run) toast(run.task ? t("sched.ran") : t("sched.ranNone"), { sub: runSays(run).text, kind: run.task ? "ok" : "info" });
}

const switchOn = (s: Schedule, on: boolean) =>
  act(() => api(`/schedules/${s.id}/switch`, { on }), { change: onOne<Schedule>("/schedules", s.id, (x) => ({ ...x, on, next: on ? x.next : undefined })) });

function remove(s: Schedule) {
  if (query("open") === s.id) open();
  undoable(t("sched.removing", { name: s.name }), () => api(`/schedules/${s.id}/delete`, {}), { change: onOne<Schedule>("/schedules", s.id, () => undefined) });
}

function Row({ s, open: shown }: { s: Schedule; open: boolean }) {
  const last = s.last && runSays(s.last);
  return (
    <AutoRow
      chips={
        <>
          <Chip tone={s.start === "ask" ? "orange" : "green"}>{s.start === "ask" ? t("sched.start.ask") : t("start.auto")}</Chip>
          {s.report && <Chip tone="blue">{t("sched.report.chip")}</Chip>}
        </>
      }
      last={last ? { ...last, text: `${dayAt(s.last!.at, s.zone)}: ${last.text}` } : { tone: "gray", text: t("sched.never") }}
      name={s.name}
      next={!s.on ? t("sched.off") : s.next ? t("sched.next", { at: dayAt(s.next, s.zone) }) : "—"}
      on={s.on}
      onEdit={() => open(s.id)}
      onRemove={() => remove(s)}
      onRun={() => runNow(s)}
      onSwitch={(on) => switchOn(s, on)}
      open={shown}
      to={"/schedules?open=" + s.id}
      what={s.task.split("\n")[0]}
      when={whenText(s.when)}
      where={shortRepo(s.repo)}
    />
  );
}

interface Draft {
  name: string;
  repo: string;
  task: string;
  kind: When["kind"];
  days: string[];
  day: number;
  at: string;
  n: number;
  unit: "h" | "d";
  start: Schedule["start"];
  machine: string;
  report: boolean;
  on: boolean;
}

function draftOf(s?: Schedule): Draft {
  const every = s?.when.every || "1d";
  return {
    name: s?.name || "",
    repo: s?.repo || "",
    task: s?.task || "",
    kind: s?.when.kind || "week",
    days: s?.when.days || ["mon"],
    day: s?.when.day || 1,
    at: s?.when.at || "09:00",
    n: parseInt(every, 10) || 1,
    unit: every.endsWith("h") ? "h" : "d",
    start: s?.start || "auto",
    machine: s?.machine || "",
    report: !!s?.report,
    on: s ? s.on : true,
  };
}

function bodyOf(d: Draft, repo: string) {
  const when = d.kind === "week" ? { days: d.days, at: d.at } : d.kind === "month" ? { day: d.day, at: d.at } : { every: `${d.n}${d.unit}` };
  return { name: d.name, repo, task: d.task, when: d.kind, ...when, start: d.start, machine: d.machine, report: d.report, on: d.on };
}

// Editor makes a scheduled task, or edits one with its history.
function Editor({ schedule }: { schedule?: Schedule }) {
  const project = useProject();
  const { data: whole } = useData<Schedule>(schedule ? `/schedules/${schedule.id}` : null);
  const { data: status } = useData<Status>(scoped("/status", project));
  const { data: machines } = useData<Machine[]>("/machines");
  const [draft, setDraft] = useState<Draft>(() => draftOf(schedule));
  // kept is what kamar has of it: as it opened, and then as kamar wrote what was saved.
  const [kept, setKept] = useState(draft);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<string>();
  // Its switch may change from the list while it is open here.
  useEffect(() => {
    if (!schedule) return;
    setDraft((d) => ({ ...d, on: schedule.on }));
    setKept((d) => ({ ...d, on: schedule.on }));
  }, [schedule?.on]);
  const set = (change: Partial<Draft>) => setDraft((d) => ({ ...d, ...change }));
  const names = (status?.repos || []).map((r) => r.repo);
  const repo = draft.repo || names[0] || "";
  const repos = repo && !names.includes(repo) ? [repo, ...names] : names;
  const takers = (machines || []).filter((m) => m.slots > 0 || m.updating || m.name === draft.machine);
  // Escape leaves what is written and not saved where it is.
  const written = JSON.stringify(bodyOf(draft, repo)) !== JSON.stringify(bodyOf(kept, kept.repo || names[0] || ""));
  useEscape(() => written || open());
  const ready = draft.name.trim() && draft.task.trim() && repo && (draft.kind !== "week" || draft.days.length > 0);

  async function save() {
    if (busy || !ready) return;
    setBusy(true);
    setFailed(undefined);
    try {
      const out = await api<Schedule>(schedule ? `/schedules/${schedule.id}/edit` : "/schedules", bodyOf(draft, repo));
      changed();
      toast(schedule ? t("sched.saved") : t("sched.made", { name: out.name }));
      if (!schedule) return open(out.id);
      const now = draftOf(out);
      setKept(now);
      // What was written while it was being saved stays.
      setDraft((d) => (d === draft ? now : d));
    } catch (e) {
      setFailed((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <SidePanel
      foot={
        <>
          {schedule && (
            <>
              <Button onClick={() => runNow(schedule)} variant="ghost-muted">
                <Play /> {t("sched.runNow")}
              </Button>
              <Button onClick={() => remove(schedule)} variant="destructive-ghost">
                <Trash2 /> {t("sched.remove")}
              </Button>
            </>
          )}
          <Button className="ms-auto" disabled={busy || !ready} onClick={save}>
            {schedule ? t("sched.save") : t("sched.create")}
          </Button>
        </>
      }
      icon={<CalendarClock />}
      onClose={() => open()}
      title={schedule?.name || t("sched.new")}
    >
      {failed && <Failure>{failed}</Failure>}
      <Labeled htmlFor="sched-name" label={t("sched.f.name")}>
        <Input autoFocus={!schedule} id="sched-name" onChange={(e) => set({ name: e.target.value })} placeholder={t("sched.f.nameHint")} value={draft.name} />
      </Labeled>
      <Labeled label={t("sched.f.repo")}>
        <Select label={t("sched.f.repo")} onChange={(v) => set({ repo: v })} options={repos.map((r) => ({ value: r, label: r }))} value={repo} />
      </Labeled>
      <Labeled htmlFor="sched-task" label={t("sched.f.task")}>
        <Textarea id="sched-task" onChange={(e) => set({ task: e.target.value })} placeholder={t("sched.f.taskHint")} value={draft.task} />
      </Labeled>
      <Labeled label={t("sched.f.when")}>
        <Segments
          label={t("sched.f.when")}
          onChange={(kind) => set({ kind })}
          options={(["week", "month", "every"] as const).map((k) => ({ value: k, label: t(`sched.kind.${k}`) }))}
          value={draft.kind}
        />
        {draft.kind === "week" && (
          <Toggles
            label={t("sched.f.days")}
            options={week.map((d) => ({
              key: d,
              label: dayName(d, "short"),
              title: dayName(d, "long"),
              on: draft.days.includes(d),
              press: () => set({ days: draft.days.includes(d) ? draft.days.filter((x) => x !== d) : [...draft.days, d] }),
            }))}
          />
        )}
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-muted-foreground text-xs [&>label]:flex [&>label]:items-center [&>label]:gap-2">
          {draft.kind === "month" && (
            <label>
              {t("sched.f.day")}
              <Input className="w-18" max={31} min={1} onChange={(e) => set({ day: Number(e.target.value) })} type="number" value={draft.day} />
            </label>
          )}
          {draft.kind === "every" ? (
            <>
              <label>
                {t("sched.f.every")}
                <Input className="w-18" min={1} onChange={(e) => set({ n: Number(e.target.value) })} type="number" value={draft.n} />
              </label>
              <Select
                label={t("sched.f.every")}
                onChange={(v) => set({ unit: v as "h" | "d" })}
                options={[
                  { value: "h", label: t("sched.unit.h") },
                  { value: "d", label: t("sched.unit.d") },
                ]}
                value={draft.unit}
              />
            </>
          ) : (
            <label>
              {t("sched.f.at")}
              <Input className="w-32 max-md:w-38" onChange={(e) => set({ at: e.target.value })} type="time" value={draft.at} />
            </label>
          )}
        </div>
        <Hint>{t("sched.zone", { zone: schedule?.zone || Intl.DateTimeFormat().resolvedOptions().timeZone })}</Hint>
      </Labeled>
      <Labeled label={t("sched.f.ends")}>
        <Segments
          label={t("sched.f.ends")}
          onChange={(v) => set({ report: v === "on" })}
          options={[
            { value: "off", label: t("sched.report.off") },
            { value: "on", label: t("sched.report.on") },
          ]}
          value={draft.report ? "on" : "off"}
        />
        <Hint>{draft.report ? t("sched.report.onHint") : t("sched.report.offHint")}</Hint>
      </Labeled>
      <Labeled label={t("sched.f.start")}>
        <Segments
          label={t("sched.f.start")}
          onChange={(start) => set({ start })}
          options={[
            { value: "auto", label: t("start.auto") },
            { value: "ask", label: t("sched.start.ask") },
          ]}
          value={draft.start}
        />
        <Hint>{draft.start === "auto" ? t("sched.start.autoHint") : t("sched.start.askHint")}</Hint>
      </Labeled>
      <Labeled label={t("start.where")}>
        <Select
          label={t("start.where")}
          onChange={(machine) => set({ machine })}
          options={[
            { value: "", label: t("sched.machine.settings") },
            { value: anyMachine, label: placeName(anyMachine) },
            { value: "server", label: t("sched.machine.server") },
            ...takers.map((m) => ({ value: m.name, label: m.name })),
          ]}
          value={draft.machine}
        />
      </Labeled>
      <div className="flex items-center justify-between gap-2 font-medium text-xs">
        {t("sched.f.on")}
        <Switch label={t("sched.f.on")} on={draft.on} onChange={(on) => set({ on })} />
      </div>
      {schedule && (
        <section className="flex flex-col gap-1.5 border-t pt-4">
          <h3 className="font-medium text-xs">{t("sched.runs")}</h3>
          {whole && !whole.runs?.length && <Hint>{t("sched.never")}</Hint>}
          <ul className="flex flex-col gap-1">
            {whole?.runs?.map((r, i) => (
              <RunLine at={r.at} key={r.at + i} note={r.by === "hand" ? t("sched.byHand") : undefined} said={runSays(r)} zone={schedule.zone} />
            ))}
          </ul>
        </section>
      )}
    </SidePanel>
  );
}

// SchedulesPage is the work kamar makes a task of on its own each time it comes due: each with its switch, its last run
// and its next, and the panel that edits the one open, or makes a new one.
export function SchedulesPage() {
  useAddress();
  useListKeys();
  const project = useProject();
  const { data, error } = useData<Schedule[]>("/schedules");
  const { data: status } = useData<Status>(project ? scoped("/status", project) : null);
  const mine = data?.filter((s) => !project || !status || status.repos.some((r) => r.repo.toLowerCase() === s.repo.toLowerCase()));
  const id = query("open");
  const picked = data?.find((s) => s.id === id);
  const editing = id === "new" || !!picked;
  return (
    <div className="flex min-h-0 flex-1">
      <div className={cn("flex min-w-0 flex-1 flex-col", editing && "max-md:hidden")}>
        <Topbar crumbs={[t("nav.schedules")]}>
          <Button aria-label={t("sched.new")} onClick={() => open("new")}>
            <Plus /> <span className="max-md:hidden">{t("sched.new")}</span>
          </Button>
        </Topbar>
        {error && (data ? <NotUpdated why={error} /> : <p className="m-4 text-destructive-foreground text-sm">{t("common.error", { why: error })}</p>)}
        {!mine && !error && <Skeleton />}
        {mine && (
          <div className="min-h-0 flex-1 overflow-y-auto pb-4">
            <LatestRuns />
            {mine.length === 0 ? (
              <Empty desc={t("sched.noneHint")} kind="tasks" title={t("sched.none")}>
                <Button onClick={() => open("new")}>
                  <Plus /> {t("sched.new")}
                </Button>
              </Empty>
            ) : (
              <>
                <p className="border-b px-5 py-2 text-muted-foreground text-xs max-md:px-4">{t("sched.hint")}</p>
                {mine.map((s) => (
                  <Row key={s.id} open={s.id === id} s={s} />
                ))}
              </>
            )}
          </div>
        )}
      </div>
      {editing && <Editor key={id} schedule={picked} />}
    </div>
  );
}
