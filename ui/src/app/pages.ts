import { Brain, Gauge, GitPullRequest, History, Repeat, SquareKanban, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import type { Key } from "~/i18n";
import { brainPath } from "~/work/notes";

// AppPage is a page of the new app. One that is made has whole: the one path it asks kamar for, and how it shows what
// that answers. Until then, its address opens the page of before inside the new frame.
export interface AppPage {
  name: "board" | "pulls" | "history" | "auto" | "brain" | "performance";
  to: string;
  icon: LucideIcon;
  // has says which other addresses are of the page.
  has: (path: string) => boolean;
  whole?: { path: string; show: (data: never) => ReactNode };
  // before are the pages of before that this one takes the place of, when they are more than one.
  before?: { to: string; label: Key }[];
}

const under = (to: string) => (path: string) => path === to || path.startsWith(to + "/");

// The six pages, in the bar's order, at the addresses the app of before has for the same things.
export const appPages: AppPage[] = [
  { name: "board", to: "/", icon: SquareKanban, has: (path) => path === "/" || path === "/review" },
  { name: "pulls", to: "/pulls", icon: GitPullRequest, has: under("/pulls") },
  {
    name: "history",
    to: "/tasks",
    icon: History,
    has: (path) => under("/tasks")(path) || under("/pages")(path),
    before: [
      { to: "/tasks", label: "nav.tasks" },
      { to: "/pages", label: "nav.pages" },
    ],
  },
  {
    name: "auto",
    to: "/schedules",
    icon: Repeat,
    has: (path) => path === "/schedules" || path === "/guards",
    before: [
      { to: "/schedules", label: "nav.schedules" },
      { to: "/guards", label: "nav.guards" },
    ],
  },
  { name: "brain", to: brainPath, icon: Brain, has: under(brainPath) },
  { name: "performance", to: "/settings/performance", icon: Gauge, has: under("/settings/performance") },
];

// On a phone these have a tab at the foot, and the others are under More.
export const tabs: AppPage["name"][] = ["board", "pulls", "history", "brain"];
