const mac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

// Kbd draws a key as a small ring, beside what it does: Mod is Ctrl, or ⌘ on a Mac.
export function Kbd({ k, label }: { k: string | string[]; label?: string }) {
  const keys = typeof k === "string" ? [k] : k;
  return (
    <span className="ui-keys">
      {keys.map((key) => (
        <kbd key={key} className="ui-key">
          {key === "Mod" ? (mac ? "⌘" : "Ctrl") : key}
        </kbd>
      ))}
      {label && <span className="ui-key-label">{label}</span>}
    </span>
  );
}
