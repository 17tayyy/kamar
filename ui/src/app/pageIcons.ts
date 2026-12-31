import { Brain, Gauge, History, Inbox, Repeat, SquareKanban, type LucideIcon } from "lucide-react";

export type PageName = "inbox" | "board" | "history" | "auto" | "brain" | "performance";

export const pageIcons: Record<PageName, LucideIcon> = {
  inbox: Inbox,
  board: SquareKanban,
  history: History,
  auto: Repeat,
  brain: Brain,
  performance: Gauge,
};
