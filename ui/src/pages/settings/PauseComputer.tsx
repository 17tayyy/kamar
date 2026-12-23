import { useState } from "react";
import { Button } from "~/components/ui/button";
import { Hint } from "~/components/work/Form";
import { Select } from "~/components/work/Select";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { Change } from "~/data/live";
import type { Machine } from "~/data/work";
import { t } from "~/i18n";

type Lasts = "forever" | "hour" | "tomorrow";

// untilOf is when a pause that starts now ends, none for one until the user resumes it; tomorrow is by this device's
// clock.
export function untilOf(lasts: Lasts, now = new Date()): string | undefined {
  if (lasts === "hour") return new Date(now.getTime() + 60 * 60 * 1000).toISOString();
  if (lasts === "tomorrow") return new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 8).toISOString();
}

const paused = (name: string, pause: Machine["paused"]): Change => {
  return (path, data) => (path === "/machines" ? (data as Machine[]).map((m) => (m.name === name ? { ...m, paused: pause } : m)) : data);
};

// resume ends the pause of a computer, whose tasks go on.
export const resume = (name: string) => void act(() => api("/machines/resume", { machine: name }), { change: paused(name, undefined), says: t("pause.resumed", { name }) });

// PauseForm pauses a computer: for how long, and whether the tasks it runs end first or stop now.
export function PauseForm({ name, onClose }: { name: string; onClose: () => void }) {
  const [lasts, setLasts] = useState<Lasts>("forever");
  const [then, setThen] = useState("finish");
  function pause() {
    const until = untilOf(lasts);
    const stop = then === "stop";
    onClose();
    void act(() => api("/machines/pause", { machine: name, stop, until }), {
      change: paused(name, { since: new Date().toISOString(), until, stop }),
    });
  }
  return (
    <form
      className="mt-3 flex flex-col gap-2.5"
      onSubmit={(e) => {
        e.preventDefault();
        pause();
      }}
    >
      <div className="flex flex-wrap items-center gap-1.5">
        <Select
          label={t("pause.lasts")}
          onChange={(v) => setLasts(v as Lasts)}
          options={[
            { value: "forever", label: t("pause.forever") },
            { value: "hour", label: t("pause.hour") },
            { value: "tomorrow", label: t("pause.tomorrow") },
          ]}
          value={lasts}
        />
        <Select
          label={t("pause.running")}
          onChange={setThen}
          options={[
            { value: "finish", label: t("pause.finish") },
            { value: "stop", label: t("pause.stop") },
          ]}
          value={then}
        />
        <Button type="submit">{t("pause.pause")}</Button>
        <Button onClick={onClose} variant="ghost-muted">
          {t("pause.cancel")}
        </Button>
      </div>
      <Hint>{t("pause.note")}</Hint>
    </form>
  );
}
