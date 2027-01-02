import type { Alert } from "./work";
import { shortRepo } from "~/work/format";

export interface FrameProject {
  name: string;
  repos: string[];
  running: number;
  // logo is the id of its image, missing for its initial.
  logo?: string;
  // linear says its ideas and issues go in Linear, and not in kamar.
  linear?: boolean;
}

// What the frame of the new app draws, as GET /frame answers it.
export interface FrameData {
  projects: FrameProject[];
  // waiting is how many works wait for the user.
  waiting: number;
  // stopped is how many guards kamar stopped, of any project.
  stopped?: number;
  computers: FrameComputer[];
  accounts: FrameAccount[];
  // paused is the queue, and alerts what else kamar stopped or cut, but for the guards.
  paused?: boolean;
  alerts?: Alert[];
  // workday is the hour a day starts at for kamar, and the time zone it is of, missing when kamar cannot name it.
  workday?: { starts: number; zone?: string };
}

export interface FrameComputer {
  // name is empty for kamar's server, and slots 0 when kamar does not know them.
  name: string;
  online: boolean;
  paused?: boolean;
  // no_room says its disk has no room for new work.
  no_room?: boolean;
  slots: number;
  running: number;
}

export interface FrameAccount {
  name: string;
  email?: string;
  tasks?: boolean;
  chats?: boolean;
  usage?: {
    five_hour_used_percent: number;
    five_hour_resets?: string;
    week_used_percent: number;
    week_resets?: string;
    stale?: boolean;
  };
}

// projectOf is the name of the project a repository is in, or its own when it is in none.
export const projectOf = (projects: FrameData["projects"], repo: string) => projects.find((p) => p.repos.includes(repo))?.name || shortRepo(repo);

const known = (projects: FrameData["projects"]) => projects.flatMap((p) => p.repos);

// repoName is a repository in short, with its owner only where another of them has the same name.
export const repoName = (projects: FrameData["projects"], repo: string) => (known(projects).some((r) => r !== repo && shortRepo(r) === shortRepo(repo)) ? repo : shortRepo(repo));

// repoApart is that name where its project does not say it already, as the only one it has.
export const repoApart = (projects: FrameData["projects"], repo = "") => (repo && projects.find((p) => p.repos.includes(repo))?.repos.length !== 1 ? repoName(projects, repo) : "");

const hour = 3_600_000;
export const fiveHours = 5 * hour;
export const week = 7 * 24 * hour;

// passed is how much of a window of the plan is gone, in percent, or nothing when kamar does not know when it renews.
export function passed(resets: string | undefined, length: number, now: number): number | undefined {
  const at = Date.parse(resets || "");
  return Number.isNaN(at) ? undefined : Math.round(Math.min(1, Math.max(0, 1 - (at - now) / length)) * 100);
}

// warnsAt is the share of a window from which its ring and its bar change color.
export const warnsAt = 60;
