import { BookOpen, Bot, GitPullRequest, Inbox, MessageCircle, Rocket, ShieldCheck, SquareKanban, type LucideIcon } from "lucide-react";
import type { Key } from "./i18n";

// The app's sections, in the rail's order. jump is the key after G that opens one; phone says whether the phone's tab
// bar has it, or its More.
export const sections: { to: string; key: Key; icon: LucideIcon; section: string; jump: string; phone: boolean }[] = [
  { to: "/", key: "nav.now", icon: Inbox, section: "", jump: "n", phone: true },
  { to: "/chat", key: "nav.chat", icon: MessageCircle, section: "chat", jump: "c", phone: false },
  { to: "/tasks", key: "nav.tasks", icon: SquareKanban, section: "tasks", jump: "t", phone: true },
  { to: "/pulls", key: "nav.pulls", icon: GitPullRequest, section: "pulls", jump: "p", phone: false },
  { to: "/releases", key: "nav.releases", icon: Rocket, section: "releases", jump: "r", phone: true },
  { to: "/metrics", key: "nav.metrics", icon: ShieldCheck, section: "metrics", jump: "f", phone: true },
  { to: "/agents", key: "nav.agents", icon: Bot, section: "agents", jump: "a", phone: false },
  { to: "/memory", key: "nav.memory", icon: BookOpen, section: "memory", jump: "m", phone: false },
];

// sectionOf is the section a path is in: its first part.
export function sectionOf(path: string): string {
  return path.split("?")[0].split("/")[1] || "";
}
