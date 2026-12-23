import { Brain, Gauge, GitPullRequest, History, Repeat, SquareKanban, type LucideIcon } from "lucide-react";
import { createElement, type ReactNode } from "react";
import type { FrameData } from "~/data/frame";
import type { Key } from "~/i18n";
import { brainPath } from "~/work/notes";
import { BoardPage, BoardTop } from "./Board";

// AppPage is a page of the new app. One that is made has whole: the one path it asks kamar for, and how it shows what
// that answers. Until then, its address opens the page of before inside the new frame.
export interface AppPage {
  name: "board" | "pulls" | "history" | "auto" | "brain" | "performance";
  to: string;
  icon: LucideIcon;
  // has says which other addresses are of the page.
  has: (path: string) => boolean;
  // top is what the page puts in its header, on a computer.
  // moved is where an address opens that the page of before had with what follows its path.
  whole?: { path: string; show: (data: never, frame: FrameData) => ReactNode; top?: (data: never) => ReactNode; moved?: (address: string) => string | undefined };
  // before are the pages of before that this one takes the place of, when they are more than one.
  before?: { to: string; label: Key }[];
}

const under = (to: string) => (path: string) => path === to || path.startsWith(to + "/");

// inboxOf is where a view of the inbox opens, which was at / and which notifications and links still open there.
const inboxOf = (address: string) => (/^\/\?(.*&)?(view|type|repo|show)=/.test(address) ? "/inbox" + address.slice(1) : undefined);

// The six pages, in the bar's order, at the addresses the app of before has for the same things.
export const appPages: AppPage[] = [
  {
    name: "board",
    to: "/",
    icon: SquareKanban,
    has: (path) => ["/", "/review", "/inbox"].includes(path),
    whole: {
      path: "/board",
      show: (data, frame) => createElement(BoardPage, { data, frame }),
      top: (data) => createElement(BoardTop, { data }),
      moved: inboxOf,
    },
  },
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
