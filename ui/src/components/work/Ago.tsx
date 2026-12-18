import { ago, short } from "~/work/format";
import { cn } from "~/lib/utils";

// Ago is how long ago something happened, in words, and in a few characters on a phone where a list is narrow.
export function Ago({ at, className = "" }: { at?: string; className?: string }) {
  return (
    <span
      className={cn("min-w-13 text-right text-muted-foreground text-xs whitespace-nowrap tabular-nums min-w-11 " + className)}
      title={at ? new Date(at).toLocaleString() : undefined}
    >
      <span className="max-md:hidden hidden">{ago(at)}</span>
      <span className="max-md:inline inline">{short(at)}</span>
    </span>
  );
}
