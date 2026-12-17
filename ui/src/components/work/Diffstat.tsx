import { cn } from "~/lib/utils";

// Diffstat says how big a change is: lines added and removed, and five blocks on a log scale, split by both.
export function Diffstat({ add, del, bar = true, className }: { add: number; del: number; bar?: boolean; className?: string }) {
  const total = add + del;
  const filled = total === 0 ? 0 : Math.max(1, Math.min(5, Math.round(Math.log10(total) * 1.67)));
  const adds = total === 0 ? 0 : Math.round((filled * add) / total);
  return (
    <span className={cn("inline-flex flex-none items-center gap-1.5 font-mono text-2xs tabular-nums", className)} title={`+${add} −${del}`}>
      <span className="text-success-foreground">+{add}</span>
      <span className="text-destructive-foreground">−{del}</span>
      {bar && (
        <span aria-hidden="true" className="inline-flex gap-0.5">
          {Array.from({ length: 5 }, (_, i) => (
            <i className={cn("h-2 w-1.5 rounded-[1.5px]", i < adds ? "bg-success" : i < filled ? "bg-destructive" : "bg-foreground/12")} key={i} />
          ))}
        </span>
      )}
    </span>
  );
}
