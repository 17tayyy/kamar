import { Monitor } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "~/components/Toast";
import { Button } from "~/components/ui/button";
import { Failure, Input } from "~/components/work/Form";
import { Box, Field, Row } from "~/components/work/SetField";
import { api, useData } from "~/data/api";
import type { Machine } from "~/data/work";
import { t, tn } from "~/i18n";
import { askWorker, type WorkerState } from "~/lib/desktop";
import { cn } from "~/lib/utils";

const whyOf = (e: unknown) => (e as Error).message;

function doing(state: WorkerState, online?: boolean): string {
  if (!state.enabled) return t("where.thisDesc");
  if (state.updating) {
    if (!state.updateWaits) return t("app.updating");
    return state.updateWaits > 0 ? tn("where.thisUpdating", state.updateWaits) : t("where.thisUpdatingSome");
  }
  return online ? t("where.thisWorking", { name: state.machine }) : state.problem || t("where.thisStarting", { name: state.machine });
}

// ThisComputer, in the desktop app, has the computer it runs on run tasks for kamar: kamar connects it, and the app
// keeps kamar worker running in WSL. The Access service token's secret stays on the computer.
export function ThisComputer({ machines }: { machines?: Machine[] }) {
  const { data: me } = useData<{ access?: boolean; accessKept?: boolean }>("/me");
  const [state, setState] = useState<WorkerState>();
  const [name, setName] = useState("");
  const [slots, setSlots] = useState(3);
  const [accessId, setAccessId] = useState("");
  const [accessSecret, setAccessSecret] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [asked, setAsked] = useState(0);
  // cancels is how many tasks stopping kamar worker here would cancel, once the app said so; -1 when it cannot say.
  const [cancels, setCancels] = useState(0);
  useEffect(() => {
    setError(undefined);
    askWorker({ action: "status" }, 4000)
      .then((r) => {
        setState(r.state);
        setName((n) => n || r.state.machine || r.state.hostname);
      })
      .catch((e) => setError(whyOf(e)));
  }, [asked]);

  async function run(what: () => Promise<void>) {
    setBusy(true);
    setError(undefined);
    try {
      await what();
    } catch (e) {
      setError(whyOf(e));
    } finally {
      setBusy(false);
    }
  }
  const enable = () =>
    run(async () => {
      const got = await api<{ token: string; access_id?: string; access_secret?: string }>("/machines/connect", { name: name.trim() });
      const r = await askWorker({
        action: "enable",
        server: location.origin,
        token: got.token,
        machine: name.trim(),
        slots,
        accessId: accessId.trim() || got.access_id || "",
        accessSecret: accessSecret.trim() || got.access_secret || "",
      });
      setState(r.state);
      if (r.error) return setError(r.error);
      setAccessSecret("");
      toast(t("where.thisOn"), { sub: name.trim() });
    });
  const disable = (force = false) =>
    run(async () => {
      // Stopping waits for kamar worker to record its tasks cancelled.
      const r = await askWorker({ action: "disable", force }, 45000);
      setState(r.state);
      setCancels(r.state.tasks || 0);
      if (r.error && !r.state.tasks) setError(r.error);
    });

  if (!state)
    return (
      <Box className="mb-3">
        <Row
          end={
            error && (
              <Button onClick={() => setAsked(asked + 1)} variant="outline">
                {t("gate.retry")}
              </Button>
            )
          }
          icon={<Monitor />}
          sub={error || t("where.thisAsking")}
          title={t("where.this")}
        />
      </Box>
    );

  const online = machines?.find((m) => m.name === state.machine)?.online;
  const needsAccess = !!me?.access && !me.accessKept;
  return (
    <Box className="mb-3">
      <Row
        end={
          state.enabled &&
          (cancels ? (
            <>
              <Button disabled={busy} onClick={() => setCancels(0)} variant="ghost-muted">
                {t("common.cancel")}
              </Button>
              <Button disabled={busy} onClick={() => disable(true)} variant="destructive-outline">
                {cancels < 0 ? t("where.thisOffAnywaySome") : tn("where.thisOffAnyway", cancels)}
              </Button>
            </>
          ) : (
            <Button disabled={busy} onClick={() => disable()} variant="ghost-muted">
              {t("where.thisOff")}
            </Button>
          ))
        }
        icon={<Monitor />}
        sub={doing(state, online)}
        title={
          <>
            {t("where.this")}
            {state.enabled && <span aria-hidden="true" className={cn("size-1.5 rounded-full", online ? "bg-success" : "bg-muted-foreground/40")} />}
          </>
        }
      />
      {!state.enabled && (
        <>
          <Field desc={t("where.thisNameDesc")} label={t("where.thisName")}>
            <Input aria-label={t("where.thisName")} className="w-48" onChange={(e) => setName(e.target.value)} value={name} />
          </Field>
          <Field desc={t("where.thisSlotsDesc")} label={t("where.thisSlots")}>
            <Input aria-label={t("where.thisSlots")} className="w-24" max={16} min={1} onChange={(e) => setSlots(Number(e.target.value) || 1)} type="number" value={slots} />
          </Field>
          {needsAccess && (
            <Field desc={t("where.thisAccessDesc")} label={t("where.thisAccess")} wide>
              <div className="grid gap-2 sm:grid-cols-2">
                <Input aria-label="Client ID" className="font-mono" onChange={(e) => setAccessId(e.target.value)} placeholder="Client ID" value={accessId} />
                <Input
                  aria-label="Client Secret"
                  className="font-mono"
                  onChange={(e) => setAccessSecret(e.target.value)}
                  placeholder="Client Secret"
                  type="password"
                  value={accessSecret}
                />
              </div>
            </Field>
          )}
          <div className="flex justify-end px-4 py-3">
            <Button disabled={busy || !name.trim() || (needsAccess && (!accessId.trim() || !accessSecret.trim()))} onClick={enable}>
              {t("where.thisOn")}
            </Button>
          </div>
        </>
      )}
      {((state.enabled && cancels !== 0) || error) && (
        <div className="flex flex-col gap-2 px-4 py-3">
          {state.enabled && cancels !== 0 && <Failure>{cancels < 0 ? t("where.thisBusySome") : tn("where.thisBusy", cancels)}</Failure>}
          {error && <Failure>{error}</Failure>}
        </div>
      )}
    </Box>
  );
}
