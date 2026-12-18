import { CalendarClock, FileText, GitPullRequest, Inbox, ShieldCheck, SquareKanban, type LucideIcon } from "lucide-react";

export type SectionName = "now" | "tasks" | "pulls" | "pages" | "schedules" | "guards";

export interface Section {
  name: SectionName;
  to: string;
  icon: LucideIcon;
  // jump is the key after G that opens it.
  jump: string;
}

// The app's sections, in the sidebar's order.
export const sections: Section[] = [
  { name: "now", to: "/", icon: Inbox, jump: "n" },
  { name: "tasks", to: "/tasks", icon: SquareKanban, jump: "t" },
  { name: "pulls", to: "/pulls", icon: GitPullRequest, jump: "p" },
  { name: "pages", to: "/pages", icon: FileText, jump: "a" },
  { name: "schedules", to: "/schedules", icon: CalendarClock, jump: "s" },
  { name: "guards", to: "/guards", icon: ShieldCheck, jump: "g" },
];
