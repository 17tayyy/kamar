import type { LucideIcon } from "lucide-react";
import { createElement, type ReactNode } from "react";
import { seldom } from "~/data/api";
import type { FrameData } from "~/data/frame";
import { autoMoved } from "~/data/auto";
import { isHealth, type BrainHealth } from "~/data/brainHealth";
import { askOf, brainAsks, brainHome, type BrainPage as BrainNotes, type BrainVault } from "~/data/brainPage";
import { historyPath } from "~/data/history";
import { PageWhole } from "~/pages/PagesPage";
import { performanceLeft, performanceMoved, performancePath } from "~/data/performance";
import { prsPath } from "~/data/prs";
import { boardHome, inboxHome, setupAddress } from "~/data/whole";
import { AutoPage, AutoTop } from "./Auto";
import { useAutoBeside } from "./autoView";
import { boardBeside, type Around, type Beside } from "./beside";
import { BoardPage, BoardTop } from "./Board";
import { BrainPage, BrainTop } from "./Brain";
import { BrainHealthPage } from "./BrainHealth";
import { useBrainBeside } from "./brainView";
import { HistoryHead, HistoryPage, HistoryTop, ofDay } from "./History";
import { useHistoryBeside } from "./historyView";
import { InboxPage, InboxTop } from "./Inbox";
import { firstIn, useInboxBeside } from "./inboxView";
import { OpenTask } from "./OpenTask";
import { pageIcons, type PageName } from "./pageIcons";
import { PerformancePage } from "./Performance";
import { usePerformanceBeside } from "./performanceView";
import { PrsPage, PrsTop } from "./Prs";
import { usePrsBeside } from "./prsView";

// AppPage is a page of the app. whole is the one path it asks kamar for, and how it shows what that answers.
export interface AppPage {
  name: PageName;
  to: string;
  icon: LucideIcon;
  // has says which other addresses are of the page.
  has: (path: string) => boolean;
  whole?: Whole;
}

export interface Whole {
  // path is what it asks kamar for, by its address and the project of the bar when it takes them.
  path: string | ((address: string, project: string) => string);
  // pace is how often it is asked for again at most, in milliseconds, when what it answers takes kamar more to say.
  pace?: number;
  show: (data: never, frame: FrameData) => ReactNode;
  // top is what the page puts in its header: on a computer, and with phoneTop on a phone too.
  top?: (data: never, frame: FrameData) => ReactNode;
  // With "words" it takes most of that of a phone, where the chosen project is only its mark.
  phoneTop?: boolean | "words";
  // phoneHead takes the place of the whole header of a phone, where an address of the page is one inside it.
  phoneHead?: (data: never, address: string) => ReactNode;
  // moved is where an address of the page opens that it no longer shows itself.
  moved?: (address: string) => string | undefined;
  // left is its address without what only goes with the project of the bar, once another is chosen.
  left?: (address: string) => string | undefined;
  // own is what the page draws at an address under its own; at one where it draws nothing, there is no such page.
  own?: (path: string) => ReactNode;
  // useBeside is what a work open beside the page takes from it; without it, none opens there.
  useBeside?: (data: never, around: Around) => Beside;
  // middle says that what is open goes between the parts of the page, which draws them on its own, and not at its side.
  middle?: (address: string) => boolean;
  // first is what a page that is a list with what is open at its side opens by itself, where there is room for both.
  first?: (data: never, project: string) => string | undefined;
}

const under = (to: string) => (path: string) => path === to || path.startsWith(to + "/");

// setupLink is where a notice of a setup opens. From the list beside a card, or as the user goes through what waits, it
// stays there.
function setupLink(address: string) {
  const q = new URLSearchParams(address.split("?")[1]);
  return q.get("in") || q.get("review") ? undefined : setupAddress(q.get("work") ?? "");
}

// pullOf is where the address of a pull request opens, which had a page of its own.
function pullOf(address: string) {
  const [, id, rest = ""] = /^\/pulls\/([^/?]+\/[^/?]+\/\d+)\/?(\?.*)?$/.exec(address) || [];
  if (!id) return undefined;
  return `/pulls?work=${id}` + (new URLSearchParams(rest).get("tab") === "changes" ? "&tab=changes" : "");
}

// The pages, in the bar's order. ~/data/addresses says where the other addresses kamar had open.
export const appPages: AppPage[] = [
  {
    name: "inbox",
    to: inboxHome,
    icon: pageIcons.inbox,
    has: (path) => path === inboxHome,
    whole: {
      path: "/board",
      show: (data, frame) => createElement(InboxPage, { data, frame }),
      top: (data) => createElement(InboxTop, { data }),
      moved: setupLink,
      useBeside: useInboxBeside,
      first: firstIn,
    },
  },
  {
    name: "board",
    to: boardHome,
    icon: pageIcons.board,
    has: (path) => path === boardHome,
    whole: {
      path: "/board",
      show: (data, frame) => createElement(BoardPage, { data, frame }),
      top: (data) => createElement(BoardTop, { data }),
      phoneTop: true,
      useBeside: boardBeside,
    },
  },
  {
    name: "pulls",
    to: "/pulls",
    icon: pageIcons.pulls,
    has: under("/pulls"),
    whole: {
      path: prsPath,
      show: (data, frame) => createElement(PrsPage, { data, frame }),
      top: () => createElement(PrsTop),
      phoneTop: true,
      moved: pullOf,
      useBeside: usePrsBeside,
    },
  },
  {
    name: "history",
    to: "/tasks",
    icon: pageIcons.history,
    has: (path) => under("/tasks")(path) || under("/pages")(path),
    whole: {
      path: historyPath,
      show: (data, frame) => createElement(HistoryPage, { data, frame }),
      top: () => createElement(HistoryTop),
      phoneTop: true,
      phoneHead: (data, address) => ofDay(address) && createElement(HistoryHead, { data, address }),
      own: (path) => {
        const [, of, id] = /^\/(tasks|pages)\/([^/]+)$/.exec(path) || [];
        return id && createElement(of === "pages" ? PageWhole : OpenTask, { id, key: id });
      },
      useBeside: useHistoryBeside,
    },
  },
  {
    name: "auto",
    to: "/schedules",
    icon: pageIcons.auto,
    has: (path) => path === "/schedules" || path === "/guards",
    whole: {
      path: "/auto",
      show: (data) => createElement(AutoPage, { data }),
      top: () => createElement(AutoTop),
      phoneTop: "words",
      moved: autoMoved,
      useBeside: useAutoBeside,
    },
  },
  {
    name: "brain",
    to: brainHome,
    icon: pageIcons.brain,
    has: (path) => path === brainHome,
    whole: {
      path: brainAsks,
      show: (data: BrainNotes | BrainVault | BrainHealth) => (isHealth(data) ? createElement(BrainHealthPage, { data }) : createElement(BrainPage, { data })),
      top: () => createElement(BrainTop),
      phoneTop: "words",
      useBeside: useBrainBeside,
      middle: (address) => askOf(address).view !== "health",
    },
  },
  {
    name: "performance",
    to: "/settings/performance",
    icon: pageIcons.performance,
    has: (path) => path === "/settings/performance",
    whole: {
      path: performancePath,
      pace: seldom,
      show: (data) => createElement(PerformancePage, { data }),
      moved: performanceMoved,
      left: performanceLeft,
      useBeside: usePerformanceBeside,
    },
  },
];

// On a phone these have a tab at the foot, and the others are under More.
export const tabs: AppPage["name"][] = ["inbox", "board", "pulls", "history"];
