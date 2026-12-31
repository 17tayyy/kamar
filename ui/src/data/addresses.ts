// Where every address kamar had before opens now. Links in pull requests, notifications already sent and pages left open
// still use them, so none may stop leading somewhere: this is the one table of them, and addresses.test.ts goes over it.
import { brainPath, brainMoved, notesMoved, servingMoved } from "~/work/notes";
import { brainHome } from "./brainPage";
import { historyAddress, releaseId } from "./history";
import { prsAddress } from "./prs";
import { settingsMoved } from "./settingsAt";
import { boardHome, inboxHome, itemOf, setupAddress, workAddress } from "./whole";

// The addresses of kamar's first web whose page has another one, as old links still use them.
const pagesMoved: Record<string, string> = {
  "/metrics": "/settings/performance",
  "/agents": "/settings/agents",
  "/settings/keys": "/settings/github",
  "/settings/review": "/settings/inbox",
  "/settings/routines": "/schedules",
  // Two sections of the settings of before were pages already.
  "/settings/schedules": "/schedules",
  "/settings/guards": "/guards",
};

// plain is a part of a path as it was before it was written in one.
function plain(part: string): string {
  try {
    return decodeURIComponent(part);
  } catch {
    return part;
  }
}

const parts = (address: string) => {
  const [, page, search = "", hash = ""] = /^([^?#]*)(?:\?([^#]*))?(#.*)?$/.exec(address) || ["", address];
  return { page: page.length > 1 ? page.replace(/\/$/, "") : page, search, hash };
};

// waitAt is where what waited for the user under a key opens: a proposal in its panel, a setup in the settings of its
// project, and the rest in its work or its pull request, which say how they stand when they no longer wait. One of a
// conversation of kamar's app, which are gone, has no page.
export function waitAt(key: string): string | undefined {
  if (key.startsWith("proposal:")) return workAddress("wait:" + key);
  if (key.startsWith("setup:")) return setupAddress("wait:" + key);
  const task = /^(?:ask|task|scheduled):([^:@]+)/.exec(key)?.[1];
  if (task) return "/tasks/" + encodeURIComponent(task);
  const [, repo, number] = /^(?:pull|decisions):([^/:#]+\/[^/:#]+)#(\d+)/.exec(key) || [];
  return repo && prsAddress({}, { work: `${repo}/${number}` });
}

const pullPage = /^\/pulls\/([^/]+\/[^/]+\/\d+)$/;

// pullsMoved is where the page of the pull requests opens, and that of each of them: all are in the history. Going through
// those that waited is of the inbox.
function pullsMoved(page: string, search: string, hash: string): string {
  const q = new URLSearchParams(search);
  const [, own] = pullPage.exec(page) || [];
  // The page each one had named its parts another way.
  if (own) return prsAddress({}, { work: own, tab: q.get("tab") === "changes" ? "changes" : undefined });
  const work = q.get("work");
  if (work && q.get("review")) return workAddress(work, "waiting");
  const left = search.split("&").filter((p) => p && !["closed", "review"].includes(p.split("=")[0]));
  return [prsAddress(), ...left].join("&") + hash;
}

// The views and the filters the page of before had at /, which the inbox has not.
const views = ["view", "type", "repo", "show", "open"];

// ofBoard says whether a work that opened at / when the board was there still opens beside the board: an idea, an issue,
// and what was in any column but that of what waits, which is the inbox now.
function ofBoard(q: URLSearchParams): boolean {
  const [work, column] = [q.get("work"), q.get("in")];
  return !!work && (column ? column !== "waiting" : ["idea", "issue"].includes(itemOf(work)?.is ?? ""));
}

// homeMoved is where what other pages had at / opens: the inbox has it all, but for what is the board's, what went in while
// nobody looked, of the summary of the morning, and what an address opened.
function homeMoved(page: string, search: string, hash: string): string | undefined {
  const q = new URLSearchParams(search);
  if (ofBoard(q)) return boardHome + "?" + search + hash;
  if (page === inboxHome && !views.some((name) => q.has(name))) return undefined;
  if (q.get("view") === "alone") return historyAddress({}, { day: "yesterday" });
  const waited = q.get("open") && waitAt(q.get("open")!);
  if (waited) return waited;
  const left = search
    .split("&")
    .filter((p) => p && !views.includes(p.split("=")[0]))
    .join("&");
  return inboxHome + (left && "?" + left) + hash;
}

// releaseMoved is where the page of a release opens, and that of the next one of a repository.
function releaseMoved(page: string): string {
  if (/^\/releases\/next(\/|$)/.test(page)) return historyAddress({ filter: "to_release" });
  const [, repo, name] = /^\/releases\/([^/]+\/[^/]+)\/(.+)$/.exec(page) || [];
  return historyAddress({}, { work: repo && releaseId(repo, plain(name)) });
}

function step(address: string): string {
  const { page, search, hash } = parts(address);
  if (["/", "/inbox", "/review"].includes(page)) return homeMoved(page, search, hash) ?? address;
  if (/^\/chat(\/|$)/.test(page)) return inboxHome;
  if (page === "/pages") return historyAddress({ filter: "report" });
  if (page === "/releases" || page.startsWith("/releases/")) return releaseMoved(page);
  if (page === "/pulls" || pullPage.test(page)) return pullsMoved(page, search, hash);
  if (page === "/memory" || page.startsWith("/memory/")) return brainMoved(page, search);
  if (page === brainPath || page === brainHome) return notesMoved(address);
  const q = new URLSearchParams(search);
  if (page === "/tasks" && q.get("tab") === "schedules") {
    const [guard, schedule] = [q.get("guard"), q.get("schedule")];
    return guard ? "/guards?open=" + encodeURIComponent(guard) : "/schedules" + (schedule ? "?open=" + encodeURIComponent(schedule) : "");
  }
  if (pagesMoved[page]) return servingMoved(pagesMoved[page] + (search && "?" + search) + hash);
  return servingMoved(address);
}

// moved is where an address opens: itself when it is one of those there are. The settings are a window over the page, which
// has their row in what follows the #.
export function moved(address: string): string {
  const at = step(address);
  return settingsMoved(address) ?? settingsMoved(at) ?? at;
}
