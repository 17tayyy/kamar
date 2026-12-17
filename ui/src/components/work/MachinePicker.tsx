import { Check, ChevronDown, Cloud, Monitor, Shuffle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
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
              "flex items-center gap-2.5 px-2.5 py-2 border-0 rounded-md bg-transparent text-foreground text-left hover:bg-accent/60 disabled:opacity-60 disabled:hover:bg-transparent" +
                (o.name === value ? " bg-accent/60" : ""),
            )}
            disabled={no}
            onClick={() => onPick(o.name)}
          >
            <span className="flex items-center justify-center flex-none w-7.5 h-7.5 rounded-lg bg-muted text-muted-foreground">
              <PlaceIcon machine={o.name} size={15} />
            </span>
            <span className="flex flex-col flex-1 min-w-0">
              <span className="flex items-center gap-1.5 text-sm font-medium">
                {placeName(o.name)}
                {m && <span className={cn("inline-block flex-none w-[7px] h-[7px] rounded-full bg-muted-foreground/60" + (m.online ? " bg-success-foreground" : ""))} />}
                {m?.this && <span className="text-muted-foreground text-xs font-normal">{t("mp.this")}</span>}
              </span>
              <span className="text-muted-foreground text-xs">{sub}</span>
            </span>
            {o.name === value && <Check size={14} className="flex-none text-warning-foreground" />}
          </button>
        );
      })}
    </>
  );
}

// useHome is where a new task of repo runs when the user says nothing: the computer of the settings, or any of them when
// that one does not take the repository.
export function useHome(repo: string): string {
  const { data: me } = useData<{ machine?: string }>("/me");
  const { data: places } = useData<Place[]>("/machines/places");
  const home = me?.machine || "";
  const names = places?.find((p) => p.name === (home || "server"))?.names;
  return names && repo && !names.includes(repo) ? anyMachine : home;
}

// MachinePicker chooses where something runs, of MachineOptions.
export function MachinePicker({ value, onChange, align = "left", repo }: { value: string; onChange: (machine: string) => void; align?: "left" | "right"; repo?: string }) {
  const { data: machines } = useData<Machine[]>("/machines");
  const [open, setOpen] = useState(false);
  const [at, setAt] = useState<React.CSSProperties>({});
  const ref = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const within = (e: Event) => e.target instanceof Node && (!!ref.current?.contains(e.target) || !!list.current?.contains(e.target));
  // The list floats over the page, so that a dialog or a scrolling box does not cut it, below the button when it
  // fits there and above it when not. It is drawn out of the dialog, whose blur would place it from the dialog's corner.
  const place = () => {
    const r = ref.current?.getBoundingClientRect();
    if (!r) return;
    const width = Math.min(300, window.innerWidth - 16);
    const left = align === "right" ? Math.max(8, r.right - width) : Math.min(r.left, window.innerWidth - width - 8);
    const below = window.innerHeight - r.bottom;
    setAt(below > 260 || below > r.top ? { left, width, top: r.bottom + 4 } : { left, width, bottom: window.innerHeight - r.top + 4 });
  };
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => !within(e) && setOpen(false);
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      // Escape closes the list, not the dialog it is in.
      e.stopPropagation();
      setOpen(false);
    };
    const shut = (e: Event) => !within(e) && setOpen(false);
    document.addEventListener("mousedown", away);
    window.addEventListener("keydown", esc, true);
    window.addEventListener("resize", shut);
    document.addEventListener("scroll", shut, true);
    return () => {
      document.removeEventListener("mousedown", away);
      window.removeEventListener("keydown", esc, true);
      window.removeEventListener("resize", shut);
      document.removeEventListener("scroll", shut, true);
    };
  }, [open]);
  const chosen = machines?.find((m) => m.name === value);
  return (
    <div className="relative inline-block w-full" ref={ref}>
      <button
        type="button"
        className="inline-flex items-center gap-[7px] h-7 pr-[9px] pl-2.5 py-0 border-0 rounded-md bg-accent/60 text-foreground text-xs font-medium hover:bg-accent [&_svg]:first:text-muted-foreground w-full"
        onClick={() => {
          place();
          setOpen(!open);
        }}
        aria-haspopup="listbox"
        aria-expanded={open}
      >
        <PlaceIcon machine={value} size={14} />
        <span className="flex-1 text-left">{placeName(value)}</span>
        {value && value !== anyMachine && (
          <span className={cn("inline-block flex-none w-[7px] h-[7px] rounded-full bg-muted-foreground/60" + (chosen?.online ? " bg-success-foreground" : ""))} />
        )}
        <ChevronDown size={13} className="text-muted-foreground" />
      </button>
      {open &&
        createPortal(
          <div className="fixed z-[200] flex flex-col max-h-[min(420px,_70vh)] overflow-y-auto p-1 rounded-lg bg-popover shadow-lg border" role="listbox" style={at} ref={list}>
            <MachineOptions
              value={value}
              repo={repo}
              onPick={(name) => {
                onChange(name);
                setOpen(false);
              }}
            />
          </div>,
          document.body,
        )}
    </div>
  );
}
