import { Clock, CircleCheck, CircleX, Plus, X } from "lucide-react";
import { useEscape } from "~/lib/escape";
import { useState, useSyncExternalStore } from "react";
import { api, changed, useData } from "~/data/api";
import type { AutostartLook, Outlook, StartMode, TaskLine } from "~/data/work";
import { at } from "~/work/format";
import { t } from "~/i18n";
import { Chip } from "~/components/work/Chip";
import { Select } from "~/components/work/Select";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";

type Asked = Pick<TaskLine, "id" | "task" | "state">;

let asked: Asked | null = null;
const watchers = new Set<() => void>();
const emit = () => watchers.forEach((w) => w());

// openStart opens how a task of the backlog starts, for the user to change it.
export function openStart(task: Asked) {
  asked = task;
  emit();
}

const close = () => {
  asked = null;
  emit();
};

// StartPanel is the panel openStart opens, mounted once in the app.
export function StartPanel() {
  const now = useSyncExternalStore(
    (w) => {
      watchers.add(w);
      return () => watchers.delete(w);
    },
    () => asked,
  );
  return now ? <Panel key={now.id} id={now.id} /> : null;
}

// machineName is a computer as the user reads it, kamar's server for "".
export function machineName(m: string): string {
  return m === "any" ? t("start.any") : m ? m : t("start.server");
}

// sentence starts with a capital a text that starts with the server's name, and leaves a computer's name as it is.
function sentence(text: string): string {
  return text.startsWith(t("start.server")) ? text.charAt(0).toUpperCase() + text.slice(1) : text;
}

// whereText says where a task starts: its computer, and the fallback while it is off when there is one.
export function whereText(o: Outlook | undefined, look: AutostartLook | undefined): string {
  if (!o) return "";
  const fb = look?.settings.fallback || "";
  const own = machineName(o.machine);
  if (!o.machine || o.machine === "any" || !fb || fb === o.machine) return own;
  return t("start.whereOr", { machine: own, fallback: fb === "server" ? t("start.server") : fb });
}

const noneCan = ["machine_off", "machine_updating", "machine_paused", "machine_repo"] as const;

// whenText says when a task starts, as its outlook says.
export function whenText(o: Outlook | undefined, start: StartMode): string {
  if (!o) return "";
  if (o.now) return t("start.when.now");
  const none = o.machine === "any" && noneCan.find((w) => w === o.waits);
  if (none) return t(`board.queued.any.${none}`);
  switch (o.waits) {
    case "manual":
      return t("start.when.manual");
    case "after_failed":
      return t("start.when.failed");
    case "after":
      return start === "manual" ? t("start.when.manual") : t("start.when.after");
    case "off":
      return start === "manual" ? t("start.when.manual") : t("start.when.off");
    case "paused":
      return t("start.when.paused");
    case "plan":
      return t("start.when.plan", { at: o.until ? at(o.until) : "" });
    case "machine_off":
      return t("start.when.machineOff", { machine: machineName(o.machine) });
    case "machine_updating":
      return t("start.when.machineUpdating", { machine: machineName(o.machine) });
    case "machine_paused":
      return t("start.when.machinePaused", { machine: machineName(o.machine) });
    case "machine_repo":
      return t("start.when.machineRepo", { machine: machineName(o.machine) });
    case "slot":
      return t("start.when.slot", { machine: machineName(o.machine) });
    case "ok":
      return t("start.when.ok");
  }
  return "";
}

// afterState says where a task another goes after stands: in, never to be, or still to come in.
export function afterState(x: TaskLine | undefined): { tone: "green" | "red" | "yellow"; text: string } {
  if (!x) return { tone: "yellow", text: t("start.after.unknown") };
  if (["cancelled", "failed", "not_done"].includes(x.state) || (x.state === "done" && x.pr_state === "closed"))
    return { tone: "red", text: t("start.after.failed", { state: t(("state." + x.state) as "state.failed") }) };
  if (x.state === "done" && (x.pr_state === "merged" || (!x.pr && !x.wants_pr))) return { tone: "green", text: t("start.after.in") };
  return { tone: "yellow", text: t("start.after.waits") };
}

function Panel({ id }: { id: string }) {
  const { data: task, reload } = useData<TaskLine>(`/tasks/${id}`);
  const { data: look, reload: relook } = useData<AutostartLook>("/autostart");
  const { data: list } = useData<TaskLine[]>("/tasks?limit=200");
  const [adding, setAdding] = useState(false);
  const [busy, setBusy] = useState(false);
  const start: StartMode = task?.start || "manual";
  const after = task?.after || [];
  const outlook = look?.tasks.find((o) => o.task === id);
  const lineOf = (x: string) => list?.find((l) => l.id === x);
  const candidates = (list || []).filter((l) => l.id !== id && !after.includes(l.id) && !["cancelled", "failed", "not_done"].includes(l.state));
  const backlog = task?.state === "backlog";

  async function put(change: { start_mode?: StartMode; after?: string[] }) {
    if (busy) return;
    setBusy(true);
    try {
      await api(`/tasks/${id}/start-mode`, change);
      changed();
      reload();
      relook();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }

  useEscape(close);

  return (
    <div
      className="dialog-backdrop fixed inset-0 z-[110] flex items-start justify-center overflow-y-auto px-4 pt-[12vh] pb-4"
      onMouseDown={(e) => e.target === e.currentTarget && close()}
    >
      <div className="dialog-glass flex max-w-xl flex-col rounded-xl border text-sm w-[min(400px,_100%)] px-4 pt-3.5 pb-3" role="dialog" aria-label={t("start.title")}>
        <div className="flex items-center gap-2 mb-3">
          <span className="font-medium">{t("start.title")}</span>
          <span className="text-muted-foreground font-mono text-xs">{id}</span>
          <Button variant="ghost-muted" size="icon-sm" className="ms-auto" onClick={close} aria-label={t("common.close")}>
            <X size={15} />
          </Button>
        </div>
        {task && !backlog && <div className="mb-2.5 text-muted-foreground text-xs">{t("start.notBacklog")}</div>}
        <div
          className="items-center gap-0.5 rounded-lg bg-muted p-0.5 [&_button]:flex [&_button]:h-7 [&_button]:min-w-7 [&_button]:cursor-pointer [&_button]:items-center [&_button]:justify-center [&_button]:gap-1.5 [&_button]:rounded-md [&_button]:px-2 [&_button]:text-muted-foreground [&_button]:text-xs [&_button]:whitespace-nowrap [&_button[aria-checked=true]]:bg-popover [&_button[aria-checked=true]]:text-foreground [&_button[aria-checked=true]]:shadow-xs grid auto-cols-fr grid-flow-col w-full mb-3.5"
          role="radiogroup"
          aria-label={t("start.mode")}
        >
          {/* Only a task that a scheduled task or a guard made asks for the user's OK; once changed, it does not go back. */}
          {(start === "ask" ? (["ask", "manual", "auto"] as const) : (["manual", "auto"] as const)).map((m) => (
            <button key={m} role="radio" aria-checked={start === m} disabled={!backlog || busy} onClick={() => start !== m && put({ start_mode: m })}>
              {t(m === "ask" ? "sched.start.ask" : m === "auto" ? "start.auto" : "start.manual")}
            </button>
          ))}
        </div>
        <div className="mb-1.5 text-muted-foreground text-xs font-medium">{t("start.waitsFor")}</div>
        {after.length === 0 && <div className="mb-2 text-muted-foreground text-xs">{t("start.afterNone")}</div>}
        {after.map((x) => {
          const line = lineOf(x);
          const st = afterState(line);
          const Icon = st.tone === "green" ? CircleCheck : st.tone === "red" ? CircleX : Clock;
          return (
            <div className="flex items-center gap-2 mb-1.5 px-2.5 py-2 rounded-lg bg-accent/60 text-xs" key={x}>
              <Icon size={14} color={`var(--${st.tone})`} className="flex-none" />
              <span className="flex-1 min-w-0 overflow-hidden text-ellipsis whitespace-nowrap">
                <b>{x}</b>
                {line && <> · {line.task}</>}
              </span>
              <span className="flex-none text-muted-foreground">{st.text}</span>
              {backlog && (
                <Button
                  variant="ghost-muted"
                  size="icon-sm"
                  aria-label={t("start.removeAfter")}
                  title={t("start.removeAfter")}
                  disabled={busy}
                  onClick={() => put({ after: after.filter((a) => a !== x) })}
                >
                  <X size={13} />
                </Button>
              )}
            </div>
          );
        })}
        {backlog &&
          (adding ? (
            <div className="mx-0 mt-1 mb-2.5">
              <Select
                value=""
                label={t("start.addAfter")}
                onChange={(v) => {
                  setAdding(false);
                  if (v) put({ after: [...after, v] });
                }}
                options={[{ value: "", label: t("start.pick") }, ...candidates.map((c) => ({ value: c.id, label: `${c.id} · ${c.task}` }))]}
              />
            </div>
          ) : (
            <button
              className="text-foreground underline decoration-foreground/24 underline-offset-3 hover:decoration-foreground inline-flex items-center gap-[5px] mx-0 mt-0.5 mb-3 text-xs"
              onClick={() => setAdding(true)}
              disabled={busy}
            >
              <Plus size={13} /> {t("start.addAfter")}
            </button>
          ))}
        {backlog && (
          <dl className="grid [grid-template-columns:auto_1fr] gap-y-1.5 gap-x-3.5 mx-0 mt-1 mb-3 text-xs [&_dt]:text-muted-foreground [&_dd]:m-0">
            <dt>{t("start.where")}</dt>
            <dd>{sentence(whereText(outlook, look))}</dd>
            <dt>{t("start.when")}</dt>
            <dd>{whenText(outlook, start)}</dd>
          </dl>
        )}
        <div className="pt-2.5 border-t text-muted-foreground text-xs leading-normal">{t("start.foot")}</div>
      </div>
    </div>
  );
}

// StartChips are how a task of the backlog starts: automatic or manual, the tasks it goes after, and that it starts
// now when it does.
export function StartChips({ task, outlook }: { task: TaskLine; outlook?: Outlook }) {
  if (task.state !== "backlog") return null;
  const auto = task.start === "auto";
  const after = task.after || [];
  return (
    <>
      {task.start === "ask" ? (
        <Chip key="mode" tone="orange">
          {t("sched.start.ask")}
        </Chip>
      ) : (
        <Chip key="mode" tone={auto ? "green" : "gray"}>
          {auto ? t("start.auto") : t("start.manual")}
        </Chip>
      )}
      {after.length > 0 && (
        <Chip key="after" tone={outlook?.waits === "after_failed" ? "red" : "yellow"} title={after.join(", ")}>
          <span className="overflow-hidden text-ellipsis">{t("start.afterChip", { ids: after.length > 2 ? after.slice(0, 2).join(", ") + "…" : after.join(t("start.and")) })}</span>
        </Chip>
      )}
      {outlook?.now && (
        <Chip key="now" tone="green">
          {t("start.nowChip")}
        </Chip>
      )}
    </>
  );
}
