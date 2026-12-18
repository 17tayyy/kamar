import { Clock, CircleCheck, CircleX, Plus, X } from "lucide-react";
import { useState, useSyncExternalStore } from "react";
import { api, changed, useData, type AutostartLook, type Outlook, type StartMode, type TaskLine } from "../api";
import { at } from "../format";
import { t } from "../i18n";
import { Chip } from "./Chip";
import { Select } from "./Select";
import { toast } from "./Toast";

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

// whenText says when a task starts, as its outlook says.
export function whenText(o: Outlook | undefined, start: StartMode): string {
  if (!o) return "";
  if (o.now) return t("start.when.now");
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

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && close()} onKeyDown={(e) => e.key === "Escape" && close()}>
      <div className="dialog sp-panel" role="dialog" aria-label={t("start.title")}>
        <div className="sp-head">
          <span className="sp-title">{t("start.title")}</span>
          <span className="sp-id">{id}</span>
          <button className="icon-btn close" onClick={close} aria-label={t("common.close")}>
            <X size={15} />
          </button>
        </div>
        {task && !backlog && <div className="sp-note">{t("start.notBacklog")}</div>}
        <div className="seg sp-seg" role="radiogroup" aria-label={t("start.mode")}>
          {(["manual", "auto"] as const).map((m) => (
            <button
              key={m}
              role="radio"
              aria-checked={start === m}
              className={start === m ? "on" : ""}
              disabled={!backlog || busy}
              onClick={() => start !== m && put({ start_mode: m })}
            >
              {t(m === "auto" ? "start.auto" : "start.manual")}
            </button>
          ))}
        </div>
        <div className="sp-label">{t("start.waitsFor")}</div>
        {after.length === 0 && <div className="sp-none">{t("start.afterNone")}</div>}
        {after.map((x) => {
          const line = lineOf(x);
          const st = afterState(line);
          const Icon = st.tone === "green" ? CircleCheck : st.tone === "red" ? CircleX : Clock;
          return (
            <div className="sp-dep" key={x}>
              <Icon size={14} color={`var(--${st.tone})`} className="sp-dep-icon" />
              <span className="sp-dep-what">
                <b>{x}</b>
                {line && <> · {line.task}</>}
              </span>
              <span className="sp-dep-state">{st.text}</span>
              {backlog && (
                <button
                  className="icon-btn"
                  aria-label={t("start.removeAfter")}
                  title={t("start.removeAfter")}
                  disabled={busy}
                  onClick={() => put({ after: after.filter((a) => a !== x) })}
                >
                  <X size={13} />
                </button>
              )}
            </div>
          );
        })}
        {backlog &&
          (adding ? (
            <div className="sp-add">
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
            <button className="link sp-add-btn" onClick={() => setAdding(true)} disabled={busy}>
              <Plus size={13} /> {t("start.addAfter")}
            </button>
          ))}
        {backlog && (
          <dl className="sp-facts">
            <dt>{t("start.where")}</dt>
            <dd>{sentence(whereText(outlook, look))}</dd>
            <dt>{t("start.when")}</dt>
            <dd>{whenText(outlook, start)}</dd>
          </dl>
        )}
        <div className="sp-foot">{t("start.foot")}</div>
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
          <span className="wb-clip">{t("start.afterChip", { ids: after.length > 2 ? after.slice(0, 2).join(", ") + "…" : after.join(t("start.and")) })}</span>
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
