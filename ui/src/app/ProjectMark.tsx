import { Layers } from "lucide-react";
import { createContext, useContext, useState } from "react";
import { logoUrl, plateOf } from "~/data/logos";
import { cn } from "~/lib/utils";

const tones = ["bg-app-violet-soft text-app-violet", "bg-app-blue-soft text-app-blue", "bg-app-green-soft text-app-green", "bg-app-amber-soft text-app-amber"];

const sizes = {
  small: { box: "size-4 rounded-app-mark text-app-2xs", inside: "p-0.5", all: "size-2.75" },
  large: { box: "size-7 rounded-app-row text-sm", inside: "p-1", all: "size-3.75" },
  huge: { box: "size-11 rounded-app-card text-xl", inside: "p-1.75", all: "size-6" },
};

// Logos are the logos of the projects by their names, as the frame says them, for every mark under it.
export const Logos = createContext<Record<string, string | undefined>>({});

interface Props {
  name: string;
  at: number;
  // large is for one that heads two lines.
  large?: boolean;
}

// ProjectMark is a project by its logo, or by its initial in the color of its place in the list when it has none, or all of
// them.
export function ProjectMark({ name, at, large }: Props) {
  const logo = useContext(Logos)[name];
  return <LogoMark at={at} logo={name ? logo : undefined} name={name} size={large ? "large" : "small"} />;
}

// LogoMark is a logo by its id, whole and centered in its square, over the plate it needs to be seen in both themes. One
// that cannot be shown leaves the initial.
export function LogoMark({ logo, name, at, size }: Omit<Props, "large"> & { logo?: string; size: keyof typeof sizes }) {
  const [broken, setBroken] = useState("");
  const { box, inside, all } = sizes[size];
  if (logo && logo !== broken) {
    const plate = plateOf(logo);
    return (
      <span
        aria-hidden="true"
        className={cn(
          "relative grid shrink-0 place-items-center overflow-hidden after:absolute after:inset-0 after:rounded-[inherit] after:border after:border-app-ring",
          box,
          plate.plate === "light" && "bg-app-plate",
          plate.plate === "dark" && "bg-app-plate-dark",
          plate.inside && inside,
        )}
        data-logo={logo}
      >
        <img alt="" className="size-full min-h-0 min-w-0 object-contain" draggable={false} onError={() => setBroken(logo)} src={logoUrl(logo)} />
      </span>
    );
  }
  return (
    <span aria-hidden="true" className={cn("grid shrink-0 place-items-center font-semibold", box, name ? tones[Math.max(0, at) % tones.length] : "bg-app-gray-soft text-app-fg2")}>
      {name ? name[0].toUpperCase() : <Layers className={all} />}
    </span>
  );
}
