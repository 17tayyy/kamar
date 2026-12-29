import { Monitor } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "~/components/Toast";
import { api } from "~/data/api";
import { runsAs, type ComputerNow } from "~/data/computers";
import { t, tn } from "~/i18n";
import { askWorker, desktop, type WorkerState } from "~/lib/desktop";
import { cn } from "~/lib/utils";
import { focus, mainButton } from "./look";
import { Do, Line } from "./SettingsBits";
import { Says } from "./SettingsRow";
import { field } from "./WorkParts";

// Here is the computer the desktop app runs on, as the app says it, and what can be asked of it.
export interface Here {
  state?: WorkerState;
  error?: string;
  busy: boolean;
  // cancels is how many tasks stopping it would cancel, -1 when it cannot say.
  cancels: number;
  ask: () => void;
  // start leaves the tasks at once of its own file with keepSlots, and slots is then for an app that cannot, or a file with none.
  start: (name: string, slots: number, keepSlots: boolean, accessId: string, accessSecret: string) => void;
  stop: (force?: boolean) => void;
  keep: () => void;
}

// useThisComputer is none out of the desktop app.
export function useThisComputer(): Here | undefined {
  const [state, setState] = useState<WorkerState>();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [cancels, setCancels] = useState(0);
  const run = async (what: () => Promise<string | undefined>) => {
    setBusy(true);
    setError(await what().catch((e) => (e as Error).message));
    setBusy(false);
  };
  const ask = () =>
    void run(async () => {
      const { state } = await askWorker({ action: "status" }, 4000);
      setState(state);
      // It may have joined from a terminal, with a name the app has to read in WSL, which may have to start.
      if (!state.enabled) {
        const joined = await askWorker({ action: "status", joined: true }, 12_000).catch(() => undefined);
        if (joined) setState(joined.state);
      }
      return undefined;
    });
  useEffect(() => {
    if (desktop) ask();
  }, []);
  if (!desktop) return undefined;
  return {
    state,
    error,
    busy,
    cancels,
    ask,
    keep: () => setCancels(0),
    start: (name, slots, keepSlots, accessId, accessSecret) =>
      void run(async () => {
        // The server drops the connection of the one that runs there on its own, which first has to say that its work is
        // cut, to go on there. An app of before cannot stop it, and connects all the same.
        await askWorker({ action: "makeWay" }, 60_000).catch(() => undefined);
        const got = await api<{ token: string; access_id?: string; access_secret?: string }>("/machines/connect", { name });
        const r = await askWorker({
          action: "enable",
          server: location.origin,
          token: got.token,
          machine: name,
          slots,
          keepSlots,
          accessId: accessId || got.access_id || "",
          accessSecret: accessSecret || got.access_secret || "",
        });
        setState(r.state);
        if (!r.error) toast(t("where.thisOn"), { sub: name });
        return r.error;
      }),
    stop: (force = false) =>
      void run(async () => {
        // Stopping waits for its tasks to be recorded as cancelled.
        const r = await askWorker({ action: "disable", force }, 45_000);
        setState(r.state);
        setCancels(r.state.tasks || 0);
        return r.state.tasks ? undefined : r.error;
      }),
  };
}

function doing(state: WorkerState, online: boolean): string {
  if (state.updating) {
    if (!state.updateWaits) return t("app.updating");
    return state.updateWaits > 0 ? tn("where.thisUpdating", state.updateWaits) : t("where.thisUpdatingSome");
  }
  if (online) return t("where.thisWorking", { name: state.machine });
  return state.alone ? t("where.thisAlone") : state.problem || t("where.thisStarting", { name: state.machine });
}

const Wrong = ({ error }: { error?: string }) =>
  error ? (
    <Says name="wrong">
      <span className="text-app-red">{error}</span>
    </Says>
  ) : null;

// GoesOn says that the kamar worker the app did not start still runs once the app no longer uses the computer.
const GoesOn = ({ state }: { state?: WorkerState }) =>
  state?.alone && !state.enabled ? (
    <Says name="goes-on">
      {t("where.thisGoesOn")} <code className="font-mono wrap-anywhere">systemctl --user disable --now kamar-worker</code>
    </Says>
  ) : null;

// ThisDoes is what the desktop app says of its computer, in the row of it, and stopping it.
export function ThisDoes({ here, online }: { here: Here; online: boolean }) {
  const { state, busy, cancels } = here;
  if (!state) return null;
  return (
    <div data-this="">
      <Says>{doing(state, online)}</Says>
      {cancels !== 0 && <Says name="cancels">{cancels < 0 ? t("where.thisBusySome") : tn("where.thisBusy", cancels)}</Says>}
      <Wrong error={here.error} />
      <div className="mt-2 flex flex-wrap gap-2">
        {cancels === 0 ? (
          <Do disabled={busy} name="this-off" run={() => here.stop()}>
            {t("where.thisOff")}
          </Do>
        ) : (
          <>
            <Do disabled={busy} name="this-force" run={() => here.stop(true)}>
              {cancels < 0 ? t("where.thisOffAnywaySome") : tn("where.thisOffAnyway", cancels)}
            </Do>
            <Do disabled={busy} run={here.keep}>
              {t("common.cancel")}
            </Do>
          </>
        )}
      </div>
    </div>
  );
}

// ThisOn has the desktop app's computer work for kamar: listed, as the one of its row, whose own file keeps its tasks at once
// unless another number is written, or with a name that is written.
export function ThisOn({ here, needsAccess, listed }: { here: Here; needsAccess: boolean; listed?: ComputerNow }) {
  const { state, error, busy } = here;
  const runs = listed && runsAs(listed);
  // Set in Settings, or not known while it goes back to its file, a number here would only change that file unseen.
  const hidden = !!runs && (runs.slotsHere || runs.goingBack);
  const own = runs?.slots || (hidden && listed?.slots) || 3;
  const [name, setName] = useState<string>();
  const [written, setSlots] = useState<string>();
  const [id, setId] = useState("");
  const [secret, setSecret] = useState("");
  const called = (listed?.name ?? name ?? (state?.machine || state?.hostname || "")).trim();
  const slots = written ?? String(own);
  const n = Number(slots);
  const keeps = hidden || (!!runs?.slots && n === own);
  const ok = called && (keeps || (Number.isInteger(n) && n >= 1 && n <= 16)) && (!needsAccess || (id.trim() && secret.trim()));
  const small = cn(field, "h-8 px-2.25 py-0 phone:h-app-touch");
  return (
    <form
      className="flex flex-wrap items-center gap-2"
      data-this-on=""
      onSubmit={(e) => {
        e.preventDefault();
        if (ok && !busy) here.start(called, n, keeps, id.trim(), secret.trim());
      }}
    >
      {!listed && <input aria-label={t("where.thisName")} className={cn(small, "w-44")} onChange={(e) => setName(e.target.value)} value={name ?? called} />}
      {!hidden && (
        <label className="flex items-center gap-2 text-app-mut">
          {t("where.thisSlots")}
          <input className={cn(small, "w-14 text-end tabular-nums")} inputMode="numeric" onChange={(e) => setSlots(e.target.value)} value={slots} />
        </label>
      )}
      {needsAccess && (
        <>
          <Says>{t("where.thisAccessDesc")}</Says>
          <input aria-label="Client ID" className={cn(small, "w-full font-mono")} onChange={(e) => setId(e.target.value)} placeholder="Client ID" value={id} />
          <input
            aria-label="Client Secret"
            autoComplete="off"
            className={cn(small, "w-full font-mono")}
            onChange={(e) => setSecret(e.target.value)}
            placeholder="Client Secret"
            type="password"
            value={secret}
          />
        </>
      )}
      <button className={cn(mainButton, focus)} data-do="this-on" disabled={busy || !ok} type="submit">
        {t("where.thisOn")}
      </button>
      <GoesOn state={state} />
      <Wrong error={error} />
    </form>
  );
}

// ThisStarts is the row of the desktop app's computer while it is none of those of the list: how to have it work.
export function ThisStarts({ here, needsAccess }: { here: Here; needsAccess: boolean }) {
  const { state, error } = here;
  return (
    <Line
      end={
        !state && error ? (
          <Do name="this-ask" run={here.ask}>
            {t("gate.retry")}
          </Do>
        ) : undefined
      }
      id="this"
      says={!state ? <Says>{error || t("where.thisAsking")}</Says> : state.enabled ? <ThisDoes here={here} online={false} /> : <Says>{t("set.m.this.says")}</Says>}
      title={
        <>
          <Monitor className="size-4 text-app-mut" />
          {t("set.m.this")}
        </>
      }
    >
      {state && !state.enabled && <ThisOn here={here} needsAccess={needsAccess} />}
    </Line>
  );
}
