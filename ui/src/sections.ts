import { BookOpen, CalendarClock, GitPullRequest, Inbox, ShieldCheck, SquareKanban, type LucideIcon } from "lucide-react";

export type SectionName = "now" | "tasks" | "pulls" | "schedules" | "guards" | "memory";

export interface Section {
  name: SectionName;
  // to is its address in this app, and today the one of the page of the web at / that does its work until it has its own.
  to: string;
  today: string;
  icon: LucideIcon;
  // jump is the key after G that opens it.
  jump: string;
}

// The app's sections, in the sidebar's order.
export const sections: Section[] = [
  { name: "now", to: "/", today: "/", icon: Inbox, jump: "n" },
  { name: "tasks", to: "/tasks", today: "/tasks", icon: SquareKanban, jump: "t" },
  { name: "pulls", to: "/pulls", today: "/pulls", icon: GitPullRequest, jump: "p" },
  { name: "schedules", to: "/schedules", today: "/tasks?tab=schedules", icon: CalendarClock, jump: "s" },
  { name: "guards", to: "/guards", today: "/tasks?tab=schedules", icon: ShieldCheck, jump: "g" },
  { name: "memory", to: "/memory", today: "/memory", icon: BookOpen, jump: "m" },
];
