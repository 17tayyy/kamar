const mac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

// Kbd draws a key as a small ring, beside what it does: Mod is Ctrl, or ⌘ on a Mac.
export function Kbd({ k, label }: { k: string | string[]; label?: string }) {
  const keys = typeof k === "string" ? [k] : k;
  return (
    <span className="inline-flex items-center gap-[3px] max-[1100px]:hidden flex-none max-md:hidden ml-0.5">
      {keys.map((key) => (
        <kbd key={key} className="rounded border bg-muted px-1 font-sans text-2xs text-muted-foreground leading-4">
          {key === "Mod" ? (mac ? "⌘" : "Ctrl") : key}
        </kbd>
      ))}
      {label && <span className="ml-1 text-muted-foreground text-xs">{label}</span>}
    </span>
  );
}
