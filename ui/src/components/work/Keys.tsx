const mac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

// Keys shows a shortcut with the keys of the user's own system: Ctrl on Windows and Linux, ⌘ on a Mac.
export function Keys({ k }: { k: string[] }) {
  return (
    <span className="inline-flex gap-[3px] ml-0.5">
      {k.map((key) => (
        <kbd key={key}>{key === "Mod" ? (mac ? "⌘" : "Ctrl") : key}</kbd>
      ))}
    </span>
  );
}
