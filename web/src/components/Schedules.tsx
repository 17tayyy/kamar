import { CalendarClock, ChevronDown, Pencil, Play, Power, ShieldAlert, Trash2, X } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, changed, useData, type Guard, type Machine, type Schedule, type ScheduleRun, type Status, type When } from "../api";
import { at as clockAt, shortRepo } from "../format";
import { locale, t, tn } from "../i18n";
import { link } from "../router";
import { Chip } from "./Chip";
import { contextMenu } from "./ContextMenu";
import { Empty } from "./Empty";
import { GuardPanel, GuardRows } from "./Guards";
import { Select } from "./Select";
import { Skeleton } from "./Skeleton";
import { later, toast } from "./Toast";

const week = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
const dayIndex: Record<string, number> = { sun: 0, mon: 1, tue: 2, wed: 3, thu: 4, fri: 5, sat: 6 };

// dayName is a day of the week in the reader's language, long or short.
function dayName(day: string, style: "long" | "short"): string {
  return new Date(2024, 0, 7 + dayIndex[day]).toLocaleDateString(locale, { weekday: style });
}

function listOf(items: string[]): string {
  try {
    return new Intl.ListFormat(locale, { type: "conjunction" }).format(items);
  } catch {
    return items.join(", ");
  }
}

// whenText says when a scheduled task comes due, in the reader's language.
export function whenText(w: When): string {
  switch (w.kind) {
    case "week": {
      const days = week.filter((d) => w.days?.includes(d));
      if (days.length === 7) return t("sched.when.daily", { at: w.at || "" });
      return t("sched.when.week", { days: listOf(days.map((d) => dayName(d, "long"))), at: w.at || "" });
    }
    case "month":
      return t("sched.when.month", { day: w.day || 1, at: w.at || "" });
    case "every": {
      const n = parseInt(w.every || "", 10) || 1;
      return tn(w.every?.endsWith("d") ? "sched.when.days" : "sched.when.hours", n);
    }
  }
}

// zoneOf is a time zone the browser knows, as the settings name it; none, the browser's own, when it knows no such zone.
function zoneOf(zone?: string): string | undefined {
  try {
    if (zone) new Intl.DateTimeFormat(undefined, { timeZone: zone });
    return zone;
  } catch {
    return undefined;
  }
}

const dayOf = (d: Date, timeZone?: string) => d.toLocaleDateString("en-CA", { timeZone });

// dayAt is a moment as a day and its time in the time zone of the settings: today, tomorrow, or the weekday and date.
export function dayAt(when: string, zone?: string): string {
  const timeZone = zoneOf(zone);
  const d = new Date(when);
  const now = new Date();
  const time = d.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit", timeZone });
  if (dayOf(d, timeZone) === dayOf(now, timeZone)) return t("sched.today", { time });
  if (dayOf(d, timeZone) === dayOf(new Date(now.getTime() + 24 * 3600 * 1000), timeZone)) return t("sched.tomorrow", { time });
  return d.toLocaleDateString(locale, { weekday: "short", day: "numeric", month: "short", timeZone }) + ", " + time;
}

type Tone = "green" | "yellow" | "red" | "gray";

// runSays is how a run of a scheduled task went: the task it made and where that stands, or why it made none.
export function runSays(r: ScheduleRun): { tone: Tone; text: string } {
  if (!r.task) {
    const overlap = /^its task before, (\w+), is (.+) still$/.exec(r.skipped || "");
    return { tone: "gray", text: overlap ? t("sched.run.overlap", { id: overlap[1] }) : t("sched.run.none", { why: r.skipped || "" }) };
  }
  const state = r.state === "removed" ? t("start.removed") : t(("state." + (r.state || "backlog")) as "state.done");
  const merged = r.pr_state === "merged";
  const tone: Tone = r.state === "done" ? "green" : ["failed", "not_done"].includes(r.state || "") ? "red" : ["cancelled", "removed"].includes(r.state || "") ? "gray" : "yellow";
  return { tone, text: t("sched.run.task", { id: r.task, state: merged ? t("sched.run.merged") : state.toLowerCase() }) };
}

async function act(what: () => Promise<unknown>, done?: string) {
  try {
    await what();
    changed();
    if (done) toast(done);
  } catch (e) {
    toast((e as Error).message, { kind: "error" });
  }
}

function runNow(s: Schedule, after?: () => void) {
  act(async () => {
    const out = await api<{ run: ScheduleRun }>(`/schedules/${s.id}/run`, {});
    const said = runSays(out.run);
    toast(out.run.task ? t("sched.ran") : t("sched.ranNone"), { sub: said.text, kind: out.run.task ? "ok" : "info" });
    after?.();
  });
}

function switchOn(s: Schedule, on: boolean) {
  act(() => api(`/schedules/${s.id}/switch`, { on }), on ? t("sched.turnedOn", { name: s.name }) : t("sched.turnedOff", { name: s.name }));
}

function remove(s: Schedule, after?: () => void) {
  after?.();
  later(t("sched.removing", { name: s.name }), () => api(`/schedules/${s.id}/delete`, {}).then(() => changed()));
}

// ScheduleItems are what a scheduled task can do, on a right click on it.
function ScheduleItems({ s, close, onEdit }: { s: Schedule; close: () => void; onEdit: () => void }) {
  return (
    <>
      <button
        role="menuitem"
        onClick={() => {
          close();
          onEdit();
        }}
      >
        <Pencil size={13} /> {t("sched.edit")}
      </button>
      <button
        role="menuitem"
        onClick={() => {
          close();
          runNow(s);
        }}
      >
        <Play size={13} /> {t("sched.runNow")}
      </button>
      <button
        role="menuitem"
        onClick={() => {
          close();
          switchOn(s, !s.on);
        }}
      >
        <Power size={13} /> {s.on ? t("sched.turnOff") : t("sched.turnOn")}
      </button>
      <div className="menu-sep" />
      <button
        role="menuitem"
        className="danger"
        onClick={() => {
          close();
          remove(s);
        }}
      >
        <Trash2 size={13} /> {t("sched.remove")}
      </button>
    </>
  );
}

export function Switch({ on, label, onChange }: { on: boolean; label: string; onChange: (on: boolean) => void }) {
  return (
    <button
      role="switch"
      aria-checked={on}
      aria-label={label}
      className={"rp-switch sch-switch" + (on ? " on" : "")}
      onClick={(e) => {
        e.stopPropagation();
        onChange(!on);
      }}
    >
      <span />
    </button>
  );
}

function StartChip({ start }: { start: Schedule["start"] }) {
  return start === "ask" ? <Chip tone="orange">{t("sched.start.ask")}</Chip> : <Chip tone="green">{t("start.auto")}</Chip>;
}

function Row({ s, on, onEdit }: { s: Schedule; on: boolean; onEdit: () => void }) {
  const last = s.last && runSays(s.last);
  return (
    <div
      className={"sch-row" + (on ? " on" : "")}
      role="button"
      tabIndex={0}
      onClick={onEdit}
      onKeyDown={(e) => e.key === "Enter" && onEdit()}
      {...contextMenu((close) => <ScheduleItems s={s} close={close} onEdit={onEdit} />)}
    >
      <Switch on={s.on} label={s.on ? t("sched.turnOff") : t("sched.turnOn")} onChange={(v) => switchOn(s, v)} />
      <div className="sch-main">
        <div className="sch-title">
          <span className="sch-name">{s.name}</span>
          <span className="sch-repo">{shortRepo(s.repo)}</span>
          <StartChip start={s.start} />
          {s.report && <Chip tone="blue">{t("sched.report.chip")}</Chip>}
        </div>
        <div className="sch-sub">
          <b>{whenText(s.when)}</b>
          <span className="sch-what"> · {s.task.split("\n")[0]}</span>
        </div>
      </div>
      <div className="sch-end">
        <span className="sch-last">
          <span className="ui-dot" style={{ background: last ? `var(--${last.tone === "gray" ? "text-4" : last.tone})` : "var(--text-4)" }} />
          {s.last ? `${dayAt(s.last.at, s.zone)}: ${last!.text}` : t("sched.never")}
        </span>
        <span className="sch-next">{!s.on ? t("sched.off") : s.next ? t("sched.next", { at: dayAt(s.next, s.zone) }) : "—"}</span>
      </div>
    </div>
  );
}

// Schedules is the tab of the scheduled tasks and the guards in Work: each with its switch, its last run and its next,
// and the panel that edits the one picked, or makes a new one.
export function Schedules({ editing, onEdit, guarding, onGuard }: { editing?: string; onEdit: (id?: string) => void; guarding?: string; onGuard: (id?: string) => void }) {
  const { data: list, error } = useData<Schedule[]>("/schedules");
  const { data: guards, error: guardsError } = useData<Guard[]>("/guards");
  if (error || guardsError)
    return (
      <div className="error" style={{ margin: 14 }}>
        {t("common.error", { why: error || guardsError || "" })}
      </div>
    );
  if (!list || !guards) return <Skeleton />;
  // A schedule or a guard just made opens once the list has it, for its panel to start from what it says.
  const picked = list.find((s) => s.id === editing);
  const guarded = guards.find((g) => g.id === guarding);
  const zone = list[0]?.zone;
  const open = editing === "new" || !!picked || guarding === "new" || !!guarded;
  return (
    <div className={"sch-page" + (open ? " editing" : "")}>
      <div className="scroll sch-list">
        {list.length === 0 && guards.length === 0 && !open ? (
          <Empty kind="tasks" title={t("sched.none")} desc={t("sched.noneHint")}>
            <button className="btn primary" onClick={() => onEdit("new")}>
              <CalendarClock size={14} /> {t("sched.new")}
            </button>
            <button className="btn" onClick={() => onGuard("new")}>
              <ShieldAlert size={14} /> {t("guard.new")}
            </button>
          </Empty>
        ) : (
          <>
            <div className="sch-group">
              {t("sched.title")} <span className="wb-n">{list.length}</span>
              <span className="sch-group-hint">· {t("sched.hint")}</span>
            </div>
            {list.map((s) => (
              <Row key={s.id} s={s} on={editing === s.id} onEdit={() => onEdit(s.id)} />
            ))}
            <GuardRows list={guards} editing={guarding} onEdit={onGuard} zone={zone} />
          </>
        )}
      </div>
      {(editing === "new" || picked) && <Panel key={editing} id={editing!} schedule={picked} onClose={() => onEdit(undefined)} onMade={(id) => onEdit(id)} />}
      {!(editing === "new" || picked) && (guarding === "new" || guarded) && (
        <GuardPanel key={guarding} id={guarding!} guard={guarded} zone={zone} onClose={() => onGuard(undefined)} onMade={(id) => onGuard(id)} />
      )}
    </div>
  );
}

// NewMenu is the button that makes a scheduled task or a guard.
export function NewMenu({ onSchedule, onGuard, icon }: { onSchedule: () => void; onGuard: () => void; icon?: ReactNode }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);
  const pick = (f: () => void) => {
    setOpen(false);
    f();
  };
  return (
    <div className="wong-menu" ref={ref}>
      <button className="btn primary" aria-label={t("sched.newAny")} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>
        {icon}
        <span className="desktop-only">{t("sched.newAny")}</span>
        <ChevronDown size={13} className="desktop-only" />
      </button>
      {open && (
        <div className="wong-menu-pop right sch-new-menu" role="menu">
          <button role="menuitem" onClick={() => pick(onSchedule)}>
            <CalendarClock size={14} />
            <span>
              {t("sched.newSchedule")}
              <small>{t("sched.newScheduleHint")}</small>
            </span>
          </button>
          <button role="menuitem" onClick={() => pick(onGuard)}>
            <ShieldAlert size={14} />
            <span>
              {t("sched.newGuard")}
              <small>{t("sched.newGuardHint")}</small>
            </span>
          </button>
        </div>
      )}
    </div>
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

function Panel({ id, schedule, onClose, onMade }: { id: string; schedule?: Schedule; onClose: () => void; onMade: (id: string) => void }) {
  const fresh = id === "new";
  const { data: whole, reload } = useData<Schedule>(fresh ? null : `/schedules/${id}`);
  const { data: status } = useData<Status>("/status");
  const { data: machines } = useData<Machine[]>("/machines");
  const [draft, setDraft] = useState<Draft>(() => draftOf(schedule));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const repos = (status?.repos || []).map((r) => r.repo);
  const repo = draft.repo || repos[0] || "";
  const set = (change: Partial<Draft>) => setDraft((d) => ({ ...d, ...change }));
  const shown = whole || schedule;
  // Its switch may change from the list while the panel is open.
  useEffect(() => {
    if (schedule) setDraft((d) => ({ ...d, on: schedule.on }));
  }, [schedule?.on]);

  async function save() {
    if (busy) return;
    setBusy(true);
    setErr(undefined);
    const when = draft.kind === "week" ? { days: draft.days, at: draft.at } : draft.kind === "month" ? { day: draft.day, at: draft.at } : { every: `${draft.n}${draft.unit}` };
    const body = { name: draft.name, repo, task: draft.task, when: draft.kind, ...when, start: draft.start, machine: draft.machine, report: draft.report, on: draft.on };
    try {
      const out = await api<Schedule>(fresh ? "/schedules" : `/schedules/${id}/edit`, body);
      changed();
      toast(fresh ? t("sched.made", { name: out.name }) : t("sched.saved"));
      if (fresh) onMade(out.id);
      else reload();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const ready = draft.name.trim() && draft.task.trim() && repo && (draft.kind !== "week" || draft.days.length > 0);
  const takers = (machines || []).filter((m) => m.slots > 0 || m.updating);
  return (
    <aside className="sch-panel" aria-label={fresh ? t("sched.new") : draft.name}>
      <div className="sch-head">
        <CalendarClock size={16} className="sch-head-icon" />
        <span className="sch-head-title">{fresh ? t("sched.new") : schedule?.name}</span>
        <button className="icon-btn" onClick={onClose} aria-label={t("common.close")}>
          <X size={15} />
        </button>
      </div>
      <div className="sch-body">
        <label className="sch-label" htmlFor="sch-name">
          {t("sched.f.name")}
        </label>
        <input id="sch-name" className="sch-input" value={draft.name} placeholder={t("sched.f.nameHint")} onChange={(e) => set({ name: e.target.value })} />

        <span className="sch-label">{t("sched.f.repo")}</span>
        <Select value={repo} onChange={(v) => set({ repo: v })} label={t("sched.f.repo")} options={repos.map((r) => ({ value: r, label: r }))} />

        <label className="sch-label" htmlFor="sch-task">
          {t("sched.f.task")}
        </label>
        <textarea id="sch-task" className="sch-input sch-text" value={draft.task} placeholder={t("sched.f.taskHint")} onChange={(e) => set({ task: e.target.value })} />

        <span className="sch-label">{t("sched.f.when")}</span>
        <div className="seg sch-seg" role="radiogroup" aria-label={t("sched.f.when")}>
          {(["week", "month", "every"] as const).map((k) => (
            <button key={k} role="radio" aria-checked={draft.kind === k} className={draft.kind === k ? "on" : ""} onClick={() => set({ kind: k })}>
              {t(("sched.kind." + k) as "sched.kind.week")}
            </button>
          ))}
        </div>
        {draft.kind === "week" && (
          <div className="sch-days" role="group" aria-label={t("sched.f.days")}>
            {week.map((d) => {
              const picked = draft.days.includes(d);
              return (
                <button
                  key={d}
                  aria-pressed={picked}
                  className={picked ? "on" : ""}
                  title={dayName(d, "long")}
                  onClick={() => set({ days: picked ? draft.days.filter((x) => x !== d) : [...draft.days, d] })}
                >
                  {dayName(d, "short")}
                </button>
              );
            })}
          </div>
        )}
        <div className="sch-when">
          {draft.kind === "month" && (
            <label>
              {t("sched.f.day")}
              <input className="sch-input sch-num" type="number" min={1} max={31} value={draft.day} onChange={(e) => set({ day: Number(e.target.value) })} />
            </label>
          )}
          {draft.kind !== "every" ? (
            <label>
              {t("sched.f.at")}
              <input className="sch-input sch-time" type="time" value={draft.at} onChange={(e) => set({ at: e.target.value })} />
            </label>
          ) : (
            <label>
              {t("sched.f.every")}
              <input className="sch-input sch-num" type="number" min={1} value={draft.n} onChange={(e) => set({ n: Number(e.target.value) })} />
              <Select
                value={draft.unit}
                onChange={(v) => set({ unit: v as "h" | "d" })}
                label={t("sched.f.every")}
                options={[
                  { value: "h", label: t("sched.unit.h") },
                  { value: "d", label: t("sched.unit.d") },
                ]}
              />
            </label>
          )}
        </div>
        <div className="sch-zone">{t("sched.zone", { zone: shown?.zone || Intl.DateTimeFormat().resolvedOptions().timeZone })}</div>

        <dl className="sch-facts">
          <dt>{t("sched.f.ends")}</dt>
          <dd>
            <div className="seg sch-seg" role="radiogroup" aria-label={t("sched.f.ends")}>
              {([false, true] as const).map((r) => (
                <button key={String(r)} role="radio" aria-checked={draft.report === r} className={draft.report === r ? "on" : ""} onClick={() => set({ report: r })}>
                  {r ? t("sched.report.on") : t("sched.report.off")}
                </button>
              ))}
            </div>
            <div className="sch-hint">{draft.report ? t("sched.report.onHint") : t("sched.report.offHint")}</div>
          </dd>
          <dt>{t("sched.f.start")}</dt>
          <dd>
            <div className="seg sch-seg" role="radiogroup" aria-label={t("sched.f.start")}>
              {(["auto", "ask"] as const).map((m) => (
                <button key={m} role="radio" aria-checked={draft.start === m} className={draft.start === m ? "on" : ""} onClick={() => set({ start: m })}>
                  {m === "auto" ? t("start.auto") : t("sched.start.ask")}
                </button>
              ))}
            </div>
            <div className="sch-hint">{draft.start === "auto" ? t("sched.start.autoHint") : t("sched.start.askHint")}</div>
          </dd>
          <dt>{t("start.where")}</dt>
          <dd>
            <Select
              value={draft.machine}
              onChange={(v) => set({ machine: v })}
              label={t("start.where")}
              options={[
                { value: "", label: t("sched.machine.settings") },
                { value: "any", label: t("where.any") },
                { value: "server", label: t("sched.machine.server") },
                ...takers.map((m) => ({ value: m.name, label: m.name })),
              ]}
            />
          </dd>
          <dt>{t("sched.f.on")}</dt>
          <dd>
            <Switch on={draft.on} label={t("sched.f.on")} onChange={(v) => set({ on: v })} />
          </dd>
        </dl>
        {err && <div className="error">{err}</div>}
        <div className="sch-actions">
          {!fresh && schedule && (
            <>
              <button className="btn quiet" onClick={() => runNow(schedule, reload)}>
                <Play size={12} /> {t("sched.runNow")}
              </button>
              <button className="btn quiet danger" onClick={() => remove(schedule, onClose)}>
                <Trash2 size={12} /> {t("sched.remove")}
              </button>
            </>
          )}
          <button className="btn primary sch-save" disabled={busy || !ready} onClick={save}>
            {fresh ? t("sched.create") : t("sched.save")}
          </button>
        </div>

        {!fresh && (
          <>
            <div className="sch-label sch-runs-title">{t("sched.runs")}</div>
            {!whole?.runs?.length && <div className="sch-hint">{t("sched.never")}</div>}
            {whole?.runs?.map((r, i) => {
              const said = runSays(r);
              return (
                <div className="sch-run" key={i}>
                  <span className="ui-dot" style={{ background: `var(--${said.tone === "gray" ? "text-4" : said.tone})` }} />
                  <span className="sch-run-what">
                    {r.task ? (
                      <a className="link" {...link("/tasks/" + r.task)}>
                        {said.text}
                      </a>
                    ) : (
                      said.text
                    )}
                    {r.by === "hand" && <span className="sch-hint"> · {t("sched.byHand")}</span>}
                  </span>
                  <span className="sch-run-at" title={clockAt(r.at)}>
                    {dayAt(r.at, shown?.zone)}
                  </span>
                </div>
              );
            })}
          </>
        )}
      </div>
    </aside>
  );
}
