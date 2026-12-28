import { Check, Cloud, Monitor, Shuffle } from "lucide-react";
import { focus } from "~/app/look";
import { useData } from "~/data/api";
import type { Machine, Place } from "~/data/work";
import { ago } from "~/work/format";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";

// anyMachine is the computer of a task that the first of them that can take it runs.
export const anyMachine = "any";

// placeName is where a task runs as the user reads it: kamar's server for "", or any computer.
export function placeName(machine: string): string {
  return machine === anyMachine ? t("where.any") : machine === "" || machine === "server" ? t("where.server") : machine;
}

// PlaceIcon is the icon of where a task runs.
export function PlaceIcon({ machine, size }: { machine: string; size: number }) {
  const Icon = machine === anyMachine ? Shuffle : machine ? Monitor : Cloud;
  return <Icon size={size} />;
}

// MachineOptions lists where something may run: kamar's server, always on, the user's computers, each with whether it
// is on now and how busy it is, and any of them. One that does not take the tasks of repo, when given, cannot be picked.
export function MachineOptions({ value, onPick, repo }: { value: string; onPick: (machine: string) => void; repo?: string }) {
  const { data: machines } = useData<Machine[]>("/machines");
  const { data: places } = useData<Place[]>("/machines/places");
  // A computer that takes no tasks, such as one connected only for Claude Code's sessions, is no place to run one.
  const takers = (machines || []).filter((m) => m.slots > 0 || m.updating || m.name === value);
  const options: { name: string; machine?: Machine }[] = [{ name: anyMachine }, { name: "" }, ...takers.map((m) => ({ name: m.name, machine: m }))];
  const refuses = (name: string) => {
    const names = places?.find((p) => p.name === (name || "server"))?.names;
    return !!repo && name !== anyMachine && !!names && !names.includes(repo);
  };
  return (
    <>
      {options.map((o) => {
        const m = o.machine;
        const no = refuses(o.name);
        const sub = no
          ? t("mp.notItsRepo")
          : o.name === anyMachine
            ? t("mp.any")
            : !m
              ? t("mp.server")
              : m.updating
                ? t("mp.updating")
                : m.online
                  ? m.running
                    ? tn("mp.running", m.running, { slots: m.slots })
                    : tn("mp.free", m.slots)
                  : m.seen
                    ? t("mp.offSince", { when: ago(m.seen) })
                    : t("mp.off");
        return (
          <button
            type="button"
            role="option"
            aria-selected={o.name === value}
            key={o.name || "server"}
            className={cn(
              "flex min-h-app-touch shrink-0 cursor-pointer items-center gap-2.5 rounded-app-row px-2.5 py-1.5 text-start text-app text-app-fg hover:bg-app-hov disabled:cursor-default disabled:opacity-42 disabled:hover:bg-transparent",
              focus,
              "focus-visible:-outline-offset-2",
              o.name === value && "bg-app-sel hover:bg-app-sel",
            )}
            disabled={no}
            onClick={() => onPick(o.name)}
          >
            <span className="grid size-7.5 shrink-0 place-items-center rounded-app-row bg-app-gray-soft text-app-mut">
              <PlaceIcon machine={o.name} size={15} />
            </span>
            <span className="flex flex-col flex-1 min-w-0">
              <span className="flex min-w-0 items-center gap-1.5 font-medium">
                <span className="min-w-0 wrap-anywhere">{placeName(o.name)}</span>
                {m && <span className={cn("size-1.75 shrink-0 rounded-full", m.online ? "bg-app-green" : "bg-app-line2")} />}
                {m?.this && <span className="shrink-0 font-normal text-app-mut text-app-sm">{t("mp.this")}</span>}
              </span>
              <span className="text-app-mut text-app-sm">{sub}</span>
            </span>
            {o.name === value && <Check className="size-3.5 shrink-0" />}
          </button>
        );
      })}
    </>
  );
}
