import { Pencil, Power, ShieldAlert, Trash2, X } from "lucide-react";
import { useEffect, useState } from "react";
import { api, changed, retryAlert, useData, type Alert, type Guard, type GuardKind, type GuardRun, type Machine, type Settings, type Status } from "../api";
import { at as clockAt, shortRepo } from "../format";
import { t, tn } from "../i18n";
import { link } from "../router";
import { Chip, type Tone } from "./Chip";
import { contextMenu } from "./ContextMenu";
import { Select } from "./Select";
import { dayAt, Switch } from "./Schedules";
import { later, toast } from "./Toast";

const kinds: GuardKind[] = ["ci", "errors", "stale_pulls"];

function reposText(repos: string[]): string {
  return repos.length ? repos.map(shortRepo).join(" · ") : t("guard.allRepos");
}

// subText is what sets a guard off and what it does, in a line.
function subText(g: Pick<Guard, "kind" | "start" | "source" | "days">): { when: string; does: string } {
  const when = g.kind === "errors" ? t("guard.sub.errors", { source: g.source || "" }) : g.kind === "stale_pulls" ? tn("guard.sub.stale_pulls", g.days || 3) : t("guard.sub.ci");
  return { when, does: t(`guard.does.${g.kind}.${g.kind === "stale_pulls" ? "notify" : g.start}` as "guard.does.ci.auto") };
}

function taskState(r: GuardRun): string {
  if (r.pr_state === "merged") return t("sched.run.merged");
  return (r.state === "removed" ? t("start.removed") : t(("state." + (r.state || "backlog")) as "state.done")).toLowerCase();
}

function taskTone(r: GuardRun): Tone {
  return r.state === "done" ? "green" : ["failed", "not_done"].includes(r.state || "") ? "red" : ["cancelled", "removed"].includes(r.state || "") ? "gray" : "yellow";
}

// byIncident are a guard's runs in their order, with those of one incident together where its newest is: an errors
// guard's incident of more than one error comes as a group.
export function byIncident(runs: GuardRun[]): { incident?: string; runs: GuardRun[] }[] {
  const out: { incident?: string; runs: GuardRun[] }[] = [];
  const at = new Map<string, number>();
  for (const r of runs) {
    const i = r.incident ? at.get(r.incident) : undefined;
    if (i !== undefined) {
      out[i].runs.push(r);
      continue;
    }
    if (r.incident) at.set(r.incident, out.length);
    out.push({ incident: r.incident, runs: [r] });
  }
  return out;
}

// guardRunSays is how a time a guard went off went: the task it made and where that stands, or what it told.
export function guardRunSays(kind: GuardKind, r: GuardRun, cap?: number): { tone: Tone | "gray"; text: string } {
  const where = r.repo ? shortRepo(r.repo) + " · " : "";
  const what = r.subject || "";
  const about = kind !== "errors" || !what ? "" : (r.cause === "regression" || r.cause === "burst" ? t(`guard.run.${r.cause}`, { what }) : what) + ": ";
  switch (r.outcome) {
    case "waiting":
      return { tone: "gray", text: where + about + t("guard.run.waiting") };
    case "added":
      return { tone: taskTone(r), text: where + about + t("guard.run.added", { id: r.task || "", state: taskState(r) }) };
    case "flaky":
      return { tone: "yellow", text: where + t("guard.run.flaky", { what: r.detail || r.subject || "" }) };
    case "billing":
      return { tone: "gray", text: where + t("guard.run.billing") };
    case "capped":
      return { tone: "gray", text: where + (r.subject ? r.subject + ": " : "") + t("guard.run.capped", { n: cap || 1 }) };
    case "task": {
      const made = t(kind === "ci" ? "guard.run.ciTask" : "guard.run.task", { id: r.task || "", state: taskState(r) });
      return { tone: taskTone(r), text: where + about + made };
    }
  }
  if (kind === "stale_pulls") return { tone: "orange", text: where + t("guard.run.stale", { pull: r.subject || "", who: r.who || "" }) };
  if (kind === "ci") return { tone: "red", text: where + t("guard.run.ciTold", { what: r.subject || "" }) };
  return { tone: "red", text: where + (r.subject || "") };
}

// guardNoticeText is the title and detail of a time a guard went off, as the Inbox tells it.
export function guardNoticeText(n: GuardRun & { kind: GuardKind; days?: number }, cap?: number): { title: string; detail?: string; tone: Tone } {
  const repo = shortRepo(n.repo || "");
  if (n.kind === "stale_pulls")
    return {
      title: t("inbox.guard.stale", { title: n.subject || "" }),
      detail: [tn("inbox.guard.staleDetail", n.days || 3, { who: n.who || "" }), n.detail].filter(Boolean).join(" · "),
      tone: "orange",
    };
  const after =
    n.outcome === "task"
      ? t("inbox.guard.taskDetail", { id: n.task || "" })
      : n.outcome === "added"
        ? t("inbox.guard.addedDetail", { id: n.task || "" })
        : n.outcome === "waiting"
          ? t("inbox.guard.waitingDetail")
          : n.outcome === "capped"
            ? t("inbox.guard.cappedDetail", { n: cap || 1 })
            : undefined;
  if (n.kind === "errors") {
    const title = n.cause === "regression" ? "inbox.guard.errorBack" : n.cause === "burst" ? "inbox.guard.errorBurst" : "inbox.guard.error";
    return { title: t(title, { source: n.who || "", title: n.subject || "" }), detail: after || n.detail, tone: "red" };
  }
  switch (n.outcome) {
    case "flaky":
      return { title: t("inbox.guard.ciFlaky", { repo }), detail: t("inbox.guard.flakyDetail", { what: n.detail || n.subject || "" }), tone: "yellow" };
    case "billing":
      return { title: t("inbox.guard.ciBilling", { repo }), detail: n.detail, tone: "gray" };
    case "told":
      return { title: t("inbox.guard.ciTold", { repo }), detail: n.detail || n.subject, tone: "red" };
  }
  return { title: t("inbox.guard.ciRed", { repo }), detail: [n.detail, after].filter(Boolean).join(" · "), tone: "red" };
}

// alertSays is what an alert of something kamar stopped tells: its title, what happened, what to do step by step, and
// where in the app to do it.
export function alertSays(a: Alert): { title: string; what: string; steps: string[]; to: string } {
  const [repo, number] = (a.name || "").split("#");
  const pull = repo && number ? `/pulls/${repo}/${number}` : "/pulls";
  if (a.kind === "merge_check") {
    return {
      title: t("alert.mergeCheck.title", { name: a.name || "" }),
      what: t("alert.mergeCheck.what", { n: a.times, since: clockAt(a.since), why: a.why }),
      steps: [t("alert.fix.retry"), t("alert.then")],
      to: pull,
    };
  }
  if (a.kind === "no_computer") {
    return {
      title: t("alert.noComputer.title", { name: a.name || "" }),
      what: t("alert.noComputer.what", { name: a.name || "", machine: a.machine || "" }),
      steps: [t("alert.fix.computer", { machine: a.machine || "" }), t("alert.then")],
      to: "/settings/computers",
    };
  }
  const guard = "/tasks?tab=schedules&guard=" + (a.ref || "");
  const to = { tracker: "/settings/errors", search: "/settings/errors", secret: "/settings/repos", token: "/settings/repos", github: "/settings/github" }[a.fix as string] || guard;
  return {
    title: t("alert.guard.title", { name: a.name || "" }),
    what: t("alert.guard.what", { n: a.times, since: clockAt(a.since), why: a.why }),
    steps: [t(("alert.fix." + a.fix) as "alert.fix.retry"), t("alert.then")],
    to,
  };
}

// tryAgain has kamar try again what it stopped, and says so.
export function tryAgain(a: Alert) {
  return act(() => retryAlert(a.key), t("alert.retried", { name: a.name || "" }));
}

// RunLine is a time a guard went off, in its history: what it did, linked to its task or to what set it off, and when.
function RunLine({ kind, r, cap, zone }: { kind: GuardKind; r: GuardRun; cap?: number; zone?: string }) {
  const said = guardRunSays(kind, r, cap);
  const to = r.task ? "/tasks/" + r.task : undefined;
  return (
    <div className="sch-run">
      <span className="ui-dot" style={{ background: `var(--${said.tone === "gray" ? "text-4" : said.tone})` }} />
      <span className="sch-run-what">
        {to ? (
          <a className="link" {...link(to)}>
            {said.text}
          </a>
        ) : r.url ? (
          <a className="link" href={r.url} target="_blank" rel="noopener noreferrer">
            {said.text}
          </a>
        ) : (
          said.text
        )}
      </span>
      <span className="sch-run-at" title={clockAt(r.at)}>
        {dayAt(r.at, zone)}
      </span>
    </div>
  );
}

function StartChip({ start }: { start: Guard["start"] }) {
  if (start === "notify") return <Chip tone="blue">{t("guard.start.notify")}</Chip>;
  return start === "ask" ? <Chip tone="orange">{t("sched.start.ask")}</Chip> : <Chip tone="green">{t("start.auto")}</Chip>;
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

function switchOn(g: Guard, on: boolean) {
  act(() => api(`/guards/${g.id}/switch`, { on }), on ? t("sched.turnedOn", { name: g.name }) : t("sched.turnedOff", { name: g.name }));
}

function remove(g: Guard, after?: () => void) {
  after?.();
  later(t("sched.removing", { name: g.name }), () => api(`/guards/${g.id}/delete`, {}).then(() => changed()));
}

function GuardItems({ g, close, onEdit }: { g: Guard; close: () => void; onEdit: () => void }) {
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
          switchOn(g, !g.on);
        }}
      >
        <Power size={13} /> {g.on ? t("sched.turnOff") : t("sched.turnOn")}
      </button>
      <div className="menu-sep" />
      <button
        role="menuitem"
        className="danger"
        onClick={() => {
          close();
          remove(g);
        }}
      >
        <Trash2 size={13} /> {t("sched.remove")}
      </button>
    </>
  );
}

function GuardRow({ g, on, onEdit, zone }: { g: Guard; on: boolean; onEdit: () => void; zone?: string }) {
  const last = g.last && guardRunSays(g.kind, g.last, g.cap);
  const sub = subText(g);
  return (
    <div
      className={"sch-row" + (on ? " on" : "")}
      role="button"
      tabIndex={0}
      onClick={onEdit}
      onKeyDown={(e) => e.key === "Enter" && onEdit()}
      {...contextMenu((close) => <GuardItems g={g} close={close} onEdit={onEdit} />)}
    >
      <Switch on={g.on} label={g.on ? t("sched.turnOff") : t("sched.turnOn")} onChange={(v) => switchOn(g, v)} />
      <div className="sch-main">
        <div className="sch-title">
          <span className="sch-name">{g.name}</span>
          <span className="sch-repo">{reposText(g.repos)}</span>
          <StartChip start={g.start} />
        </div>
        <div className="sch-sub">
          <b>{sub.when}</b>
          <span className="sch-what"> · {sub.does}</span>
        </div>
      </div>
      <div className="sch-end">
        {g.stopped ? (
          <span className="sch-last red" title={g.stopped.why}>
            <span className="ui-dot" style={{ background: "var(--red)" }} />
            {t("guard.stopped", { n: g.stopped.times })}
          </span>
        ) : g.problem ? (
          <span className="sch-last red" title={g.problem}>
            <span className="ui-dot" style={{ background: "var(--red)" }} />
            {t("guard.problem", { why: g.problem })}
          </span>
        ) : (
          <span className="sch-last">
            <span className="ui-dot" style={{ background: last ? `var(--${last.tone === "gray" ? "text-4" : last.tone})` : "var(--text-4)" }} />
            {g.last ? `${dayAt(g.last.at, zone)}: ${last!.text}` : t("guard.never")}
          </span>
        )}
        <span className="sch-next">{!g.on ? t("sched.off") : g.kind === "stale_pulls" ? tn("guard.idle", g.days || 3) : t("guard.cap", { n: g.cap || 1 })}</span>
      </div>
    </div>
  );
}

// GuardRows are the guards of the tab of Work, under the scheduled tasks.
export function GuardRows({ list, editing, onEdit, zone }: { list: Guard[]; editing?: string; onEdit: (id?: string) => void; zone?: string }) {
  return (
    <>
      <div className="sch-group">
        {t("guard.title")} <span className="wb-n">{list.length}</span>
        <span className="sch-group-hint">· {t("guard.hint")}</span>
      </div>
      {list.map((g) => (
        <GuardRow key={g.id} g={g} on={editing === g.id} onEdit={() => onEdit(g.id)} zone={zone} />
      ))}
    </>
  );
}

interface Draft {
  name: string;
  kind: GuardKind;
  repos: string[];
  start: Guard["start"];
  cap: number;
  machine: string;
  source: string;
  days: number;
  on: boolean;
}

function draftOf(g?: Guard): Draft {
  return {
    name: g?.name || "",
    kind: g?.kind || "ci",
    repos: g?.repos || [],
    start: g?.start || "auto",
    cap: g?.cap || 1,
    machine: g?.machine || "",
    source: g?.source || "",
    days: g?.days || 3,
    on: g ? g.on : true,
  };
}

// defaults are what a guard of each kind does unless the user says otherwise.
const defaults: Record<GuardKind, Partial<Draft>> = {
  ci: { start: "auto", cap: 1 },
  errors: { start: "ask", cap: 3 },
  stale_pulls: { start: "notify" },
};

// GuardPanel makes a guard, or edits one with its history: what sets it off, what it does, its cap and where its tasks
// run.
export function GuardPanel({ id, guard, onClose, onMade, zone }: { id: string; guard?: Guard; onClose: () => void; onMade: (id: string) => void; zone?: string }) {
  const fresh = id === "new";
  const { data: whole, reload } = useData<Guard>(fresh ? null : `/guards/${id}`);
  const { data: status } = useData<Status>("/status");
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: settings } = useData<Settings>("/settings");
  const [draft, setDraft] = useState<Draft>(() => draftOf(guard));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string>();
  const repos = (status?.repos || []).map((r) => r.repo);
  const trackers = settings?.error_trackers || [];
  const set = (change: Partial<Draft>) => setDraft((d) => ({ ...d, ...change }));
  const shown = whole || guard;
  useEffect(() => {
    if (guard) setDraft((d) => ({ ...d, on: guard.on }));
  }, [guard?.on]);
  const source = draft.source || trackers[0]?.name || "";
  const picked = draft.kind === "errors" ? [draft.repos[0] || repos[0] || ""].filter(Boolean) : draft.repos;

  async function save() {
    if (busy) return;
    setBusy(true);
    setErr(undefined);
    const body: Record<string, unknown> = { name: draft.name, repos: picked, start: draft.start, machine: draft.machine, on: draft.on };
    if (fresh) body.kind = draft.kind;
    if (draft.kind !== "stale_pulls") body.cap = draft.cap;
    if (draft.kind === "errors") body.source = source;
    if (draft.kind === "stale_pulls") body.days = draft.days;
    try {
      const out = await api<Guard>(fresh ? "/guards" : `/guards/${id}/edit`, body);
      changed();
      toast(fresh ? t("guard.made", { name: out.name }) : t("sched.saved"));
      if (fresh) onMade(out.id);
      else reload();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const ready = draft.name.trim() && (draft.kind !== "errors" || (source && picked.length === 1));
  const takers = (machines || []).filter((m) => m.slots > 0);
  const where = picked.length ? picked.map(shortRepo).join(", ") : t("guard.when.everyRepo");
  const whenText =
    draft.kind === "errors"
      ? t("guard.when.errors", { source: source || t("guard.when.noSource") })
      : draft.kind === "stale_pulls"
        ? t("guard.when.stale_pulls", { n: draft.days, repos: where })
        : t("guard.when.ci", { repos: where });
  const steps: string[] =
    draft.kind === "ci"
      ? draft.start === "notify"
        ? [t("guard.step.ci.notify"), t("guard.step.ci.billing"), t("guard.step.tell")]
        : [t("guard.step.ci.rerun"), t("guard.step.ci.task"), t("guard.step.ci.billing"), t("guard.step.tell")]
      : draft.kind === "errors"
        ? draft.start === "notify"
          ? [t("guard.step.errors.notify"), t("guard.step.tell")]
          : [t("guard.step.errors.task"), t("guard.step.tell")]
        : [t("guard.step.stale"), t("guard.step.tell")];
  const plan = shown?.plan_percent;
  return (
    <aside className="sch-panel" aria-label={fresh ? t("guard.new") : draft.name}>
      <div className="sch-head">
        <ShieldAlert size={16} className="sch-head-icon" />
        <span className="sch-head-title">{fresh ? t("guard.new") : t("guard.panelTitle", { name: guard?.name || "" })}</span>
        <button className="icon-btn" onClick={onClose} aria-label={t("common.close")}>
          <X size={15} />
        </button>
      </div>
      <div className="sch-body">
        {fresh && (
          <>
            <span className="sch-label">{t("guard.f.kind")}</span>
            <div className="seg sch-seg gd-kinds" role="radiogroup" aria-label={t("guard.f.kind")}>
              {kinds.map((k) => (
                <button key={k} role="radio" aria-checked={draft.kind === k} className={draft.kind === k ? "on" : ""} onClick={() => set({ kind: k, ...defaults[k] })}>
                  {t(("guard.kind." + k) as "guard.kind.ci")}
                </button>
              ))}
            </div>
          </>
        )}
        <label className="sch-label" htmlFor="gd-name">
          {t("sched.f.name")}
        </label>
        <input
          id="gd-name"
          className="sch-input"
          value={draft.name}
          placeholder={t(("guard.kind." + draft.kind) as "guard.kind.ci")}
          onChange={(e) => set({ name: e.target.value })}
        />

        <span className="sch-label">{t("guard.f.when")}</span>
        <div className="gd-when">{whenText}</div>

        <span className="sch-label">{t("guard.f.does")}</span>
        <ol className="gd-steps">
          {steps.map((s, i) => (
            <li key={i}>{s}</li>
          ))}
        </ol>

        <dl className="sch-facts">
          {draft.kind === "errors" && (
            <>
              <dt>{t("guard.f.source")}</dt>
              <dd>
                {trackers.length ? (
                  <Select value={source} onChange={(v) => set({ source: v })} label={t("guard.f.source")} options={trackers.map((x) => ({ value: x.name, label: x.name }))} />
                ) : (
                  <a className="link" {...link("/settings/errors")}>
                    {t("guard.f.noTrackers")}
                  </a>
                )}
              </dd>
            </>
          )}
          <dt>{t("guard.f.repos")}</dt>
          <dd>
            {draft.kind === "errors" ? (
              <Select value={picked[0] || ""} onChange={(v) => set({ repos: [v] })} label={t("guard.f.repos")} options={repos.map((r) => ({ value: r, label: r }))} />
            ) : (
              <div className="gd-repos" role="group" aria-label={t("guard.f.repos")}>
                <button aria-pressed={!draft.repos.length} className={!draft.repos.length ? "on" : ""} onClick={() => set({ repos: [] })}>
                  {t("guard.allRepos")}
                </button>
                {repos.map((r) => {
                  const on = draft.repos.includes(r);
                  return (
                    <button
                      key={r}
                      aria-pressed={on}
                      className={on ? "on" : ""}
                      title={r}
                      onClick={() => set({ repos: on ? draft.repos.filter((x) => x !== r) : [...draft.repos, r] })}
                    >
                      {shortRepo(r)}
                    </button>
                  );
                })}
              </div>
            )}
          </dd>
          {draft.kind === "stale_pulls" && (
            <>
              <dt>{t("guard.f.days")}</dt>
              <dd>
                <input className="sch-input sch-num gd-num" type="number" min={1} max={90} value={draft.days} onChange={(e) => set({ days: Number(e.target.value) })} />
              </dd>
            </>
          )}
          <dt>{t("sched.f.start")}</dt>
          <dd>
            {draft.kind === "stale_pulls" ? (
              <StartChip start="notify" />
            ) : (
              <div className="seg sch-seg" role="radiogroup" aria-label={t("sched.f.start")}>
                {(["auto", "ask", "notify"] as const).map((m) => (
                  <button key={m} role="radio" aria-checked={draft.start === m} className={draft.start === m ? "on" : ""} onClick={() => set({ start: m })}>
                    {m === "auto" ? t("start.auto") : m === "ask" ? t("sched.start.ask") : t("guard.start.notify")}
                  </button>
                ))}
              </div>
            )}
            <div className="sch-hint">
              {draft.start === "notify" || draft.kind === "stale_pulls"
                ? t("guard.start.notifyHint")
                : draft.start === "auto"
                  ? t("sched.start.autoHint")
                  : t("sched.start.askHint")}
            </div>
          </dd>
          {draft.kind !== "stale_pulls" && draft.start !== "notify" && (
            <>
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
              <dt>{t("guard.f.cap")}</dt>
              <dd className="gd-cap">
                <input
                  className="sch-input sch-num gd-num"
                  type="number"
                  min={1}
                  max={20}
                  value={draft.cap}
                  aria-label={t("guard.f.cap")}
                  onChange={(e) => set({ cap: Number(e.target.value) })}
                />
                <span>
                  {tn("guard.capUnit", draft.cap)}
                  {plan ? " · " + t("guard.planText", { p: plan }) : ""}
                </span>
              </dd>
            </>
          )}
          <dt>{t("sched.f.on")}</dt>
          <dd>
            <Switch on={draft.on} label={t("sched.f.on")} onChange={(v) => set({ on: v })} />
          </dd>
        </dl>
        {shown?.stopped ? (
          <div className="error">
            <p>{t("alert.guard.what", { n: shown.stopped.times, since: clockAt(shown.stopped.since), why: shown.stopped.why })}</p>
            <p>{t(("alert.fix." + shown.stopped.fix) as "alert.fix.retry")}</p>
            <button className="btn quiet" onClick={() => tryAgain(shown.stopped!).then(() => reload())}>
              {t("alert.retry")}
            </button>
          </div>
        ) : (
          shown?.problem && <div className="error">{t("guard.problem", { why: shown.problem })}</div>
        )}
        {err && <div className="error">{err}</div>}
        <div className="sch-actions">
          {!fresh && guard && (
            <button className="btn quiet danger" onClick={() => remove(guard, onClose)}>
              <Trash2 size={12} /> {t("sched.remove")}
            </button>
          )}
          <button className="btn primary sch-save" disabled={busy || !ready} onClick={save}>
            {fresh ? t("sched.create") : t("sched.save")}
          </button>
        </div>

        {!fresh && (
          <>
            <div className="sch-label sch-runs-title">{t("sched.runs")}</div>
            {!whole?.runs?.length && <div className="sch-hint">{t("guard.never")}</div>}
            {whole &&
              byIncident(whole.runs || []).map((group) =>
                group.runs.length > 1 ? (
                  <div className="sch-incident" key={group.incident}>
                    <div className="sch-incident-title">{t("guard.incident", { n: group.runs.length })}</div>
                    {group.runs.map((r) => (
                      <RunLine key={r.seq} kind={whole.kind} r={r} cap={whole.cap} zone={zone} />
                    ))}
                  </div>
                ) : (
                  <RunLine key={group.runs[0].seq} kind={whole.kind} r={group.runs[0]} cap={whole.cap} zone={zone} />
                ),
              )}
            {!!whole?.waiting?.length && (
              <>
                <div className="sch-label sch-runs-title">{t("guard.waiting")}</div>
                {whole.waiting.map((r) => (
                  <RunLine key={r.seq} kind={whole.kind} r={r} cap={whole.cap} zone={zone} />
                ))}
              </>
            )}
          </>
        )}
      </div>
    </aside>
  );
}
