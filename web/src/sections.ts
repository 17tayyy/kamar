import { BookOpen, GitPullRequest, Inbox, MessageCircle, SquareKanban, type LucideIcon } from "lucide-react";
import type { Key } from "./i18n";

// The app's sections, in the sidebar's order. jump is the key after G that opens one; phone says whether the phone's tab
// bar has it, or its More, and short is its name on that tab bar when it has a shorter one.
export const sections: { to: string; key: Key; short?: Key; icon: LucideIcon; section: string; jump: string; phone: boolean }[] = [
  { to: "/", key: "nav.now", icon: Inbox, section: "", jump: "n", phone: true },
  { to: "/tasks", key: "nav.tasks", icon: SquareKanban, section: "tasks", jump: "t", phone: true },
  { to: "/pulls", key: "nav.pulls", short: "nav.pullsShort", icon: GitPullRequest, section: "pulls", jump: "p", phone: true },
  { to: "/chat", key: "nav.chat", icon: MessageCircle, section: "chat", jump: "c", phone: true },
  { to: "/memory", key: "nav.memory", icon: BookOpen, section: "memory", jump: "m", phone: false },
];

// sectionOf is the section a path is in: its first part.
export function sectionOf(path: string): string {
  return path.split("?")[0].split("/")[1] || "";
}
