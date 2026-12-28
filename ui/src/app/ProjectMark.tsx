import { Layers } from "lucide-react";
import { cn } from "~/lib/utils";

const tones = ["bg-app-violet-soft text-app-violet", "bg-app-blue-soft text-app-blue", "bg-app-green-soft text-app-green", "bg-app-amber-soft text-app-amber"];

// ProjectMark is a project by its initial, in the color of its place in the list, or all of them.
export function ProjectMark({ name, at }: { name: string; at: number }) {
  return (
    <span
      aria-hidden="true"
      className={cn("grid size-4 shrink-0 place-items-center rounded-app-mark font-semibold text-app-2xs", name ? tones[at % tones.length] : "bg-app-gray-soft text-app-fg2")}
    >
      {name ? name[0].toUpperCase() : <Layers className="size-2.75" />}
    </span>
  );
}
