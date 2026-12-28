import { Brain, Gauge, GitPullRequest, History, Repeat, SquareKanban, type LucideIcon } from "lucide-react";
import { createElement, type ReactNode } from "react";
import { seldom } from "~/data/api";
import type { FrameData } from "~/data/frame";
import { moved } from "~/router";
import { brainPath } from "~/work/notes";
import { autoMoved } from "~/data/auto";
import { isHealth, type BrainHealth } from "~/data/brainHealth";
import { brainAsks, brainHome, type BrainPage as BrainNotes } from "~/data/brainPage";
import { historyAddress, historyPath } from "~/data/history";
import { performanceLeft, performanceMoved, performancePath } from "~/data/performance";
import { prsPath } from "~/data/prs";
import { setupAddress } from "~/data/whole";
import { AutoPage, AutoTop } from "./Auto";
import { useAutoBeside } from "./autoView";
import { boardBeside, type Around, type Beside } from "./beside";
import { BoardPage, BoardTop } from "./Board";
import { BrainPage, BrainTop } from "./Brain";
import { BrainHealthPage } from "./BrainHealth";
import { useBrainBeside } from "./brainView";
import { HistoryPage, HistoryTop } from "./History";
import { useHistoryBeside } from "./historyView";
import { OpenTask } from "./OpenTask";
import { PerformancePage } from "./Performance";
import { usePerformanceBeside } from "./performanceView";
import { PrsPage, PrsTop } from "./Prs";
import { usePrsBeside } from "./prsView";

// AppPage is a page of the new app. One that is made has whole: the one path it asks kamar for, and how it shows what
// that answers. Until then, its address opens the page of before inside the new frame.
export interface AppPage {
  name: "board" | "pulls" | "history" | "auto" | "brain" | "performance";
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
  top?: (data: never) => ReactNode;
  // With "words" it takes most of that of a phone, where the chosen project is only its mark.
  phoneTop?: boolean | "words";
  // moved is where an address opens that the page of before had with what follows its path.
  moved?: (address: string) => string | undefined;
  // left is its address without what only goes with the project of the bar, once another is chosen.
  left?: (address: string) => string | undefined;
  // own is what the page draws itself at an address under its own, where the page of before is drawn if it draws nothing.
  own?: (path: string) => ReactNode;
  // useBeside is what a work open beside the page takes from it; without it, none opens there.
  useBeside?: (data: never, around: Around) => Beside;
}

// elsewhere is where an address of a page opens by now, when that is another.
const elsewhere = (address: string) => {
  const to = moved(address);
  return to === address ? undefined : to;
};

const under = (to: string) => (path: string) => path === to || path.startsWith(to + "/");

// inboxOf is where a view of the inbox opens, which was at / and which notifications and links still open there.
const inboxOf = (address: string) => (/^\/\?(.*&)?(view|type|repo|show)=/.test(address) ? "/inbox" + address.slice(1) : undefined);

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
      moved: (address) => setupLink(address) ?? inboxOf(address),
      useBeside: boardBeside,
    },
  },
  {
    name: "pulls",
    to: "/pulls",
    icon: GitPullRequest,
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
    icon: History,
    has: (path) => under("/tasks")(path) || under("/pages")(path),
    whole: {
      path: historyPath,
      show: (data, frame) => createElement(HistoryPage, { data, frame }),
      top: () => createElement(HistoryTop),
      phoneTop: true,
      moved: (address) => (/^\/pages\/?(\?|$)/.test(address) ? historyAddress({ filter: "report" }) : undefined),
      own: (path) => {
        const [, id] = /^\/tasks\/([^/]+)$/.exec(path) || [];
        return id && createElement(OpenTask, { id, key: id });
      },
      useBeside: useHistoryBeside,
    },
  },
  {
    name: "auto",
    to: "/schedules",
    icon: Repeat,
    has: (path) => path === "/schedules" || path === "/guards",
    whole: {
      path: "/auto",
      show: (data, frame) => createElement(AutoPage, { data, frame }),
      top: () => createElement(AutoTop),
      phoneTop: "words",
      moved: autoMoved,
      useBeside: useAutoBeside,
    },
  },
  {
    name: "brain",
    to: brainHome,
    icon: Brain,
    // The addresses of before open it.
    has: (path) => [brainHome, brainPath, "/memory"].some((to) => under(to)(path)),
    whole: {
      path: brainAsks,
      show: (data: BrainNotes | BrainHealth, frame) => (isHealth(data) ? createElement(BrainHealthPage, { data, frame }) : createElement(BrainPage, { data, frame })),
      top: () => createElement(BrainTop),
      phoneTop: "words",
      moved: elsewhere,
      useBeside: useBrainBeside,
    },
  },
  {
    name: "performance",
    to: "/settings/performance",
    icon: Gauge,
    has: under("/settings/performance"),
    whole: {
      path: performancePath,
      pace: seldom,
      show: (data, frame) => createElement(PerformancePage, { data, frame }),
      moved: (address) => performanceMoved(address) ?? elsewhere(address),
      left: performanceLeft,
      useBeside: usePerformanceBeside,
    },
  },
];

// On a phone these have a tab at the foot, and the others are under More.
export const tabs: AppPage["name"][] = ["board", "pulls", "history", "brain"];
