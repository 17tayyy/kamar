import { Layers } from "lucide-react";
import { createContext, useContext, useState } from "react";
import { logoUrl, plateOf } from "~/data/logos";
import { cn } from "~/lib/utils";

const sizes = {
  small: { box: "size-4.5 rounded-app-mark text-app-sm", inside: "p-0.5", all: "size-2.75" },
  large: { box: "size-7 rounded-app-row text-app", inside: "p-1", all: "size-3.75" },
  huge: { box: "size-11 rounded-app-card text-app-xl", inside: "p-1.75", all: "size-6" },
};

// Logos are the logos of the projects by their names, as the frame says them, for every mark under it.
export const Logos = createContext<Record<string, string | undefined>>({});

interface Props {
  name: string;
  // large is for one that heads two lines.
  large?: boolean;
}

// ProjectMark is a project by its logo, or by its initial when it has none, or all of them.
export function ProjectMark({ name, large }: Props) {
  const logo = useContext(Logos)[name];
  return <LogoMark logo={name ? logo : undefined} name={name} size={large ? "large" : "small"} />;
}

// Mark is that of a project beside something of it, with its name for who does not see it.
export function Mark({ name }: { name?: string }) {
  if (!name) return null;
  return (
    <span className="shrink-0" title={name}>
      <ProjectMark name={name} />
      <span className="sr-only">{name}</span>
    </span>
  );
}

// LogoMark is a logo by its id, whole and centered in its square, over the plate it needs to be seen in both themes. One
// that cannot be shown leaves the initial.
export function LogoMark({ logo, name, size }: Omit<Props, "large"> & { logo?: string; size: keyof typeof sizes }) {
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
    <span aria-hidden="true" className={cn("grid shrink-0 place-items-center bg-app-gray-soft font-semibold text-app-fg2", box)}>
      {name ? name[0].toUpperCase() : <Layers className={all} />}
    </span>
  );
}
