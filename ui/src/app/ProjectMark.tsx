import { Layers } from "lucide-react";
import { cn } from "~/lib/utils";

const tones = ["bg-app-violet-soft text-app-violet", "bg-app-blue-soft text-app-blue", "bg-app-green-soft text-app-green", "bg-app-amber-soft text-app-amber"];

// ProjectMark is a project by its initial, in the color of its place in the list, or all of them. large is for one that heads
// two lines.
export function ProjectMark({ name, at, large }: { name: string; at: number; large?: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "grid shrink-0 place-items-center font-semibold",
        large ? "size-7 rounded-app-row text-sm" : "size-4 rounded-app-mark text-app-2xs",
        name ? tones[at % tones.length] : "bg-app-gray-soft text-app-fg2",
      )}
    >
      {name ? name[0].toUpperCase() : <Layers className={large ? "size-3.75" : "size-2.75"} />}
    </span>
  );
}
