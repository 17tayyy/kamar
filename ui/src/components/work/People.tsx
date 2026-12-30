import { Bot } from "lucide-react";

// Avatar draws a person from their login alone, so nothing is loaded from GitHub: their initials. An agent of kamar's
// gets a bot instead.
export function Avatar({ name, size = 18, agent }: { name: string; size?: number; agent?: boolean }) {
  if (agent) {
    return (
      <span
        className="inline-flex items-center justify-center flex-none rounded-full font-medium select-none max-md:hidden bg-app-gray-soft text-app-fg2"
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
      className="inline-flex items-center justify-center flex-none rounded-full bg-app-gray-soft text-app-fg2 font-medium select-none max-md:hidden"
      title={name}
      style={{ width: size, height: size, fontSize: size * 0.42 }}
    >
      {initials}
    </span>
  );
}
