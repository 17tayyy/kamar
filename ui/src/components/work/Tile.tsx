import type { LucideIcon } from "lucide-react";
import { toneFill, toneText, type Tone } from "~/components/work/Chip";
import { cn } from "~/lib/utils";

// Tile is an icon on a square of its color, tinted, that heads a row or a card.
export function Tile({ icon: Icon, tone = "gray", size = 28 }: { icon: LucideIcon; tone?: Tone; size?: number }) {
  return (
    <span className={cn("inline-grid flex-none place-items-center rounded-lg", toneFill[tone], toneText[tone])} style={{ width: size, height: size }}>
      <Icon size={Math.round(size * 0.57)} strokeWidth={1.8} />
    </span>
  );
}
