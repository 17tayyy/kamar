import { Brain, Gauge, GitPullRequest, History, Inbox, Repeat, SquareKanban, type LucideIcon } from "lucide-react";

export type PageName = "inbox" | "board" | "pulls" | "history" | "auto" | "brain" | "performance";

export const pageIcons: Record<PageName, LucideIcon> = {
  inbox: Inbox,
  board: SquareKanban,
  pulls: GitPullRequest,
  history: History,
  auto: Repeat,
  brain: Brain,
  performance: Gauge,
};
