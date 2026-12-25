import { useLayoutEffect, type ReactNode, type RefObject } from "react";
import { useHash } from "~/router";
import { cn } from "~/lib/utils";

export const h3 = "pb-1 font-semibold text-app phone:text-sm";
export const block = "not-first:mt-5.5 phone:not-first:mt-6";
export const under = "underline underline-offset-3 hover:text-app-fg";

export const Says = ({ children, title, name }: { children: ReactNode; title?: string; name?: string }) => (
  <div className="mt-px wrap-anywhere text-app-mut text-app-sm phone:text-app" data-says={name} title={title}>
    {children}
  </div>
);

export const Read = ({ children }: { children: ReactNode }) => <span className="wrap-anywhere text-end text-app-mut tabular-nums phone:text-start">{children}</span>;

// SetLine is a row of the settings: its name with what it says of itself, and what changes it at the right, or under them
// and as wide as the row. One that is off is seen and not touched.
export function SetLine({ id, label, says, wide, off, children }: { id: string; label: ReactNode; says?: ReactNode; wide?: boolean; off?: boolean; children?: ReactNode }) {
  return (
    <div
      className={cn(
        "relative flex min-h-13 gap-x-4 gap-y-2 border-app-line border-b py-2.75 last:border-b-0 phone:gap-x-3.5 phone:py-3.25",
        // The mark of the one that was asked for goes behind it, a little wider.
        "before:pointer-events-none before:absolute before:-inset-x-2.5 before:inset-y-0 before:rounded-app-row before:bg-app-sel before:opacity-0 before:transition-opacity before:duration-300 data-marked:before:opacity-100 motion-reduce:before:transition-none",
        wide ? "flex-col" : "items-center phone:flex-wrap",
      )}
      data-row={id}
    >
      <div className={cn("relative min-w-0", !wide && "flex-1 phone:flex-[1_1_180px]", off && "opacity-55")}>
        <div className="wrap-anywhere font-medium phone:text-app-touch">{label}</div>
        {says}
      </div>
      {children && (
        <div className={cn("relative flex min-w-0 items-center gap-2.5", wide ? "w-full" : "shrink-0 phone:max-w-full", off && "opacity-42")} inert={off}>
          {children}
        </div>
      )}
    </div>
  );
}

// useWanted is the row the address asks for, which is brought in sight and marked a moment, each time it is asked for.
export function useWanted(box: RefObject<HTMLElement | null>, seek: number, found: (row: string) => void = () => {}): string {
  const hash = useHash();
  const wanted = hash.startsWith("#opt-") ? hash.slice("#opt-".length) : "";
  useLayoutEffect(() => {
    if (!wanted) return;
    found(wanted);
    const timers = [
      window.setTimeout(() => {
        const row = [...(box.current?.querySelectorAll<HTMLElement>("[data-row]") ?? [])].find((el) => el.dataset.row === wanted);
        if (!row) return;
        row.scrollIntoView?.({ block: "center" });
        row.dataset.marked = "";
        timers.push(window.setTimeout(() => delete row.dataset.marked, 1_800));
      }),
    ];
    return () => {
      timers.forEach((timer) => window.clearTimeout(timer));
      box.current?.querySelectorAll<HTMLElement>("[data-marked]").forEach((row) => delete row.dataset.marked);
    };
  }, [wanted, seek]);
  return wanted;
}
