import { Plus, RotateCw, ShieldCheck, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { AutoRow } from "~/components/work/AutoRow";
import { Chip } from "~/components/work/Chip";
import { Empty } from "~/components/work/Empty";
import { Failure, Hint, Input, Labeled, Segments, SidePanel, Switch, Toggles } from "~/components/work/Form";
import { LatestRuns, RunLine } from "~/components/work/LatestRuns";
import { NotUpdated } from "~/components/work/NotUpdated";
import { anyMachine, placeName } from "~/components/work/MachinePicker";
import { Select } from "~/components/work/Select";
import { Skeleton } from "~/components/work/Skeleton";
import { Topbar } from "~/components/work/Topbar";
import { act, undoable } from "~/data/act";
import { api, changed, useData } from "~/data/api";
import type { Guard, GuardKind, Machine, Settings, Status } from "~/data/work";
import { t, tn } from "~/i18n";
import { useEscape } from "~/lib/escape";
import { useListKeys } from "~/lib/listKeys";
import { cn } from "~/lib/utils";
import { link, navigate, query, useAddress } from "~/router";
import { at as clockAt, shortRepo } from "~/work/format";
import { byIncident, guardRunSays, kinds, reposText, subText } from "~/work/guards";
import { tryAgain } from "~/work/notices";
import { scoped, useProject } from "~/work/project";
import { dayAt, onOne, type Said } from "~/work/schedules";

const open = (id?: string) => navigate("/guards" + (id ? "?open=" + id : ""), true);

const switchOn = (g: Guard, on: boolean) => act(() => api(`/guards/${g.id}/switch`, { on }), { change: onOne<Guard>("/guards", g.id, (x) => ({ ...x, on })) });

function remove(g: Guard) {
  if (query("open") === g.id) open();
  undoable(t("sched.removing", { name: g.name }), () => api(`/guards/${g.id}/delete`, {}), { change: onOne<Guard>("/guards", g.id, () => undefined) });
}

function StartChip({ start }: { start: Guard["start"] }) {
  if (start === "notify") return <Chip tone="blue">{t("guard.start.notify")}</Chip>;
  return start === "ask" ? <Chip tone="orange">{t("sched.start.ask")}</Chip> : <Chip tone="green">{t("start.auto")}</Chip>;
}

// lastOf is how the last time of a guard went, or what stops it now.
function lastOf(g: Guard, zone?: string): Said {
  if (g.stopped) return { tone: "red", text: t("guard.stopped", { n: g.stopped.times }) };
  if (g.problem) return { tone: "red", text: t("guard.problem", { why: g.problem }) };
  if (!g.last) return { tone: "gray", text: t("guard.never") };
  const said = guardRunSays(g.kind, g.last, g.cap);
  return { ...said, text: `${dayAt(g.last.at, zone)}: ${said.text}` };
}

function Row({ g, open: shown, zone }: { g: Guard; open: boolean; zone?: string }) {
  const sub = subText(g);
  return (
    <AutoRow
      chips={<StartChip start={g.start} />}
      last={lastOf(g, zone)}
      name={g.name}
      next={!g.on ? t("sched.off") : g.kind === "stale_pulls" ? tn("guard.idle", g.days || 3) : g.start === "notify" ? "" : t("guard.cap", { n: g.cap || 1 })}
      on={g.on}
      onEdit={() => open(g.id)}
      onRemove={() => remove(g)}
      onSwitch={(on) => switchOn(g, on)}
      open={shown}
      to={"/guards?open=" + g.id}
      what={sub.does}
      when={sub.when}
      where={reposText(g.repos)}
    />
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

function stepsOf(d: Draft): string[] {
  const notify = d.start === "notify";
  switch (d.kind) {
    case "ci":
      return notify
        ? [t("guard.step.ci.notify"), t("guard.step.ci.billing"), t("guard.step.tell")]
        : [t("guard.step.ci.rerun"), t("guard.step.ci.task"), t("guard.step.ci.billing"), t("guard.step.tell")];
    case "errors":
      return [notify ? t("guard.step.errors.notify") : t("guard.step.errors.task"), t("guard.step.tell")];
  }
  return [t("guard.step.stale"), t("guard.step.tell")];
}

// Editor makes a guard, or edits one with its history: what sets it off, what it does, its cap and where its tasks run.
function Editor({ guard, zone }: { guard?: Guard; zone?: string }) {
  const project = useProject();
  const { data: whole } = useData<Guard>(guard ? `/guards/${guard.id}` : null);
  const { data: status } = useData<Status>(scoped("/status", project));
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: settings } = useData<Settings>("/settings");
  const [draft, setDraft] = useState<Draft>(() => draftOf(guard));
  // kept is what kamar has of it: as it opened, and then as kamar wrote what was saved.
  const [kept, setKept] = useState(draft);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<string>();
  // Escape leaves what is written and not saved where it is.
  useEscape(() => JSON.stringify(draft) !== JSON.stringify(kept) || open());
  useEffect(() => {
    if (!guard) return;
    setDraft((d) => ({ ...d, on: guard.on }));
    setKept((d) => ({ ...d, on: guard.on }));
  }, [guard?.on]);
  const set = (change: Partial<Draft>) => setDraft((d) => ({ ...d, ...change }));
  const repos = [...new Set([...(status?.repos || []).map((r) => r.repo), ...draft.repos])];
  const trackers = settings?.error_trackers || [];
  const source = draft.source || trackers[0]?.name || "";
  const picked = draft.kind === "errors" ? [draft.repos[0] || repos[0] || ""].filter(Boolean) : draft.repos;
  const makes = draft.kind !== "stale_pulls" && draft.start !== "notify";
  const ready = draft.name.trim() && (draft.kind !== "errors" || (source && picked.length === 1));
  const takers = (machines || []).filter((m) => m.slots > 0 || m.name === draft.machine);
  const where = picked.length ? picked.map(shortRepo).join(", ") : t("guard.when.everyRepo");
  const when =
    draft.kind === "errors"
      ? t("guard.when.errors", { source: source || t("guard.when.noSource") })
      : draft.kind === "stale_pulls"
        ? t("guard.when.stale_pulls", { n: draft.days, repos: where })
        : t("guard.when.ci", { repos: where });
  const shown = whole || guard;

  async function save() {
    if (busy || !ready) return;
    setBusy(true);
    setFailed(undefined);
    const body = {
      name: draft.name,
      repos: picked,
      start: draft.start,
      machine: draft.machine,
      on: draft.on,
      ...(!guard && { kind: draft.kind }),
      ...(draft.kind !== "stale_pulls" && { cap: draft.cap }),
      ...(draft.kind === "errors" && { source }),
      ...(draft.kind === "stale_pulls" && { days: draft.days }),
    };
    try {
      const out = await api<Guard>(guard ? `/guards/${guard.id}/edit` : "/guards", body);
      changed();
      toast(guard ? t("sched.saved") : t("guard.made", { name: out.name }));
      if (!guard) return open(out.id);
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
          {guard && (
            <Button onClick={() => remove(guard)} variant="destructive-ghost">
              <Trash2 /> {t("sched.remove")}
            </Button>
          )}
          <Button className="ms-auto" disabled={busy || !ready} onClick={save}>
            {guard ? t("sched.save") : t("sched.create")}
          </Button>
        </>
      }
      icon={<ShieldCheck />}
      onClose={() => open()}
      title={guard?.name || t("guard.new")}
    >
      {failed && <Failure>{failed}</Failure>}
      {shown?.stopped ? (
        <Failure>
          <p>{t("alert.guard.what", { n: shown.stopped.times, since: clockAt(shown.stopped.since), why: shown.stopped.why })}</p>
          {shown.stopped.fix && <p>{t(`alert.fix.${shown.stopped.fix}`)}</p>}
          <Button onClick={() => tryAgain(shown.stopped!)} size="sm" variant="outline">
            <RotateCw /> {t("alert.retry")}
          </Button>
        </Failure>
      ) : (
        shown?.problem && <Failure>{t("guard.problem", { why: shown.problem })}</Failure>
      )}
      {!guard && (
        <Labeled label={t("guard.f.kind")}>
          <Segments
            label={t("guard.f.kind")}
            onChange={(kind) => set({ kind, ...defaults[kind] })}
            options={kinds.map((k) => ({ value: k, label: t(`guard.kind.${k}`) }))}
            value={draft.kind}
          />
        </Labeled>
      )}
      <Labeled htmlFor="guard-name" label={t("sched.f.name")}>
        <Input autoFocus={!guard} id="guard-name" onChange={(e) => set({ name: e.target.value })} placeholder={t(`guard.kind.${draft.kind}`)} value={draft.name} />
      </Labeled>
      <Labeled label={t("guard.f.when")}>
        <p className="text-sm">{when}</p>
      </Labeled>
      <Labeled label={t("guard.f.does")}>
        <ol className="list-decimal space-y-1 ps-4.5 text-muted-foreground text-sm">
          {stepsOf(draft).map((s) => (
            <li key={s}>{s}</li>
          ))}
        </ol>
      </Labeled>
      {draft.kind === "errors" && (
        <Labeled label={t("guard.f.source")}>
          {trackers.length ? (
            <Select label={t("guard.f.source")} onChange={(v) => set({ source: v })} options={trackers.map((x) => ({ value: x.name, label: x.name }))} value={source} />
          ) : (
            <a className="text-sm underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground" {...link("/settings/errors")}>
              {t("guard.f.noTrackers")}
            </a>
          )}
        </Labeled>
      )}
      <Labeled label={t("guard.f.repos")}>
        {draft.kind === "errors" ? (
          <Select label={t("guard.f.repos")} onChange={(v) => set({ repos: [v] })} options={repos.map((r) => ({ value: r, label: r }))} value={picked[0] || ""} />
        ) : (
          <Toggles
            label={t("guard.f.repos")}
            options={[
              { key: "", label: t("guard.allRepos"), on: !draft.repos.length, press: () => set({ repos: [] }) },
              ...repos.map((r) => {
                const on = draft.repos.includes(r);
                return { key: r, label: shortRepo(r), title: r, on, press: () => set({ repos: on ? draft.repos.filter((x) => x !== r) : [...draft.repos, r] }) };
              }),
            ]}
          />
        )}
      </Labeled>
      {draft.kind === "stale_pulls" && (
        <Labeled htmlFor="guard-days" label={t("guard.f.days")}>
          <Input className="w-20" id="guard-days" max={90} min={1} onChange={(e) => set({ days: Number(e.target.value) })} type="number" value={draft.days} />
        </Labeled>
      )}
      <Labeled label={t("sched.f.start")}>
        {draft.kind === "stale_pulls" ? (
          <StartChip start="notify" />
        ) : (
          <Segments
            label={t("sched.f.start")}
            onChange={(start) => set({ start })}
            options={[
              { value: "auto", label: t("start.auto") },
              { value: "ask", label: t("sched.start.ask") },
              { value: "notify", label: t("guard.start.notify") },
            ]}
            value={draft.start}
          />
        )}
        <Hint>{!makes ? t("guard.start.notifyHint") : draft.start === "auto" ? t("sched.start.autoHint") : t("sched.start.askHint")}</Hint>
      </Labeled>
      {makes && (
        <>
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
          <Labeled htmlFor="guard-cap" label={t("guard.f.cap")}>
            <div className="flex items-center gap-2 text-muted-foreground text-xs">
              <Input className="w-18" id="guard-cap" max={20} min={1} onChange={(e) => set({ cap: Number(e.target.value) })} type="number" value={draft.cap} />
              <span>
                {tn("guard.capUnit", draft.cap)}
                {!!shown?.plan_percent && " · " + t("guard.planText", { p: shown.plan_percent })}
              </span>
            </div>
          </Labeled>
        </>
      )}
      <div className="flex items-center justify-between gap-2 font-medium text-xs">
        {t("sched.f.on")}
        <Switch label={t("sched.f.on")} on={draft.on} onChange={(on) => set({ on })} />
      </div>
      {guard && (
        <section className="flex flex-col gap-1.5 border-t pt-4">
          <h3 className="font-medium text-xs">{t("sched.runs")}</h3>
          {whole && !whole.runs?.length && <Hint>{t("guard.never")}</Hint>}
          <ul className="flex flex-col gap-1">
            {byIncident(whole?.runs || []).map((runs) => {
              const lines = runs.map((r) => <RunLine at={r.at} key={r.seq} said={guardRunSays(guard.kind, r, guard.cap)} zone={zone} />);
              if (runs.length === 1) return lines;
              return (
                <li className="rounded-lg bg-muted px-2.5 py-2" key={runs[0].incident}>
                  <p className="pb-1 text-muted-foreground text-xs">{t("guard.incident", { n: runs.length })}</p>
                  <ul className="flex flex-col gap-1">{lines}</ul>
                </li>
              );
            })}
          </ul>
          {!!whole?.waiting?.length && (
            <>
              <h3 className="pt-2 font-medium text-xs">{t("guard.waiting")}</h3>
              <ul className="flex flex-col gap-1">
                {whole.waiting.map((r) => (
                  <RunLine at={r.at} key={r.seq} said={guardRunSays(guard.kind, r, guard.cap)} zone={zone} />
                ))}
              </ul>
            </>
          )}
        </section>
      )}
    </SidePanel>
  );
}

// GuardsPage is what kamar watches for the user: each guard with its switch and what it did last, and the panel that
// edits the one open, or makes a new one.
export function GuardsPage() {
  useAddress();
  useListKeys();
  const project = useProject();
  const { data, error } = useData<Guard[]>("/guards");
  const { data: settings } = useData<Settings>("/settings");
  const { data: status } = useData<Status>(project ? scoped("/status", project) : null);
  const inProject = (names: string[]) => !names.length || names.some((n) => status?.repos.some((r) => r.repo.toLowerCase() === n.toLowerCase()));
  const mine = data?.filter((g) => !project || !status || inProject(g.repos));
  const zone = settings?.strange.zone || undefined;
  const id = query("open");
  const picked = data?.find((g) => g.id === id);
  const editing = id === "new" || !!picked;
  return (
    <div className="flex min-h-0 flex-1">
      <div className={cn("flex min-w-0 flex-1 flex-col", editing && "max-md:hidden")}>
        <Topbar crumbs={[t("nav.guards")]}>
          <Button aria-label={t("guard.new")} onClick={() => open("new")}>
            <Plus /> <span className="max-md:hidden">{t("guard.new")}</span>
          </Button>
        </Topbar>
        {error && (data ? <NotUpdated why={error} /> : <p className="m-4 text-destructive-foreground text-sm">{t("common.error", { why: error })}</p>)}
        {!mine && !error && <Skeleton />}
        {mine && (
          <div className="min-h-0 flex-1 overflow-y-auto pb-4">
            <LatestRuns />
            {mine.length === 0 ? (
              <Empty desc={t("guard.noneHint")} title={t("guard.none")}>
                <Button onClick={() => open("new")}>
                  <Plus /> {t("guard.new")}
                </Button>
              </Empty>
            ) : (
              <>
                <p className="border-b px-5 py-2 text-muted-foreground text-xs max-md:px-4">{t("guard.hint")}</p>
                {mine.map((g) => (
                  <Row g={g} key={g.id} open={g.id === id} zone={zone} />
                ))}
              </>
            )}
          </div>
        )}
      </div>
      {editing && <Editor guard={picked} key={id} zone={zone} />}
    </div>
  );
}
