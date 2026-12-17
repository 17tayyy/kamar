import { Bot } from "lucide-react";

function hue(s: string): number {
  let h = 0;
  for (const c of s) h = (h * 31 + c.charCodeAt(0)) % 360;
  return h;
}

// Avatar draws a person from their login alone, so nothing is loaded from GitHub: their initials on a color of
// their own. An agent of kamar's gets a bot instead.
export function Avatar({ name, size = 18, agent }: { name: string; size?: number; agent?: boolean }) {
  if (agent) {
    return (
      <span
        className="inline-flex items-center justify-center flex-none rounded-full font-medium select-none max-md:hidden bg-warning/14 text-warning-foreground"
        style={{ width: size, height: size }}
        title={name}
      >
        <Bot size={Math.round(size * 0.62)} />
      </span>
    );
  }
  const parts = name
    .replace(/[^a-zA-Z0-9]+/g, " ")
    .trim()
    .split(" ");
  const initials = (parts.length > 1 ? parts[0][0] + parts[1][0] : name.slice(0, 2)).toUpperCase();
  return (
    <span
      className="inline-flex items-center justify-center flex-none rounded-full text-[#fff] font-medium select-none max-md:hidden"
      title={name}
      style={{ width: size, height: size, fontSize: size * 0.42, background: `oklch(0.6 0.11 ${hue(name)})` }}
    >
      {initials}
    </span>
  );
}
