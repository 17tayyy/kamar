import { projectKey, useStored } from "~/lib/stored";
import type { SectionName } from "~/sections";
import { often, seldom, useLive } from "./api";
import type { Loaded } from "./live";
import { computersOf, mergesWaiting, notesWaiting, projectOf, waitingFor, type Computer } from "./sidebar";
import type { Chat, Machine, Marks, Plan, Pull, PullQuestions, Repo, Status, Suggestion, Switched } from "./types";

export interface Sidebar {
  project: string;
  counts: Partial<Record<SectionName, number>>;
  chats: Loaded<Chat[]>;
  repos: Repo[];
  computers: Computer[];
  plan?: Plan;
  chatPlans?: Plan[];
}

// useSidebar gathers what the sidebar shows. Only the status and the chats follow every change closely; without a
// project chosen, the status of the project and that of all of kamar are one request.
export function useSidebar(): Sidebar {
  const project = useStored(projectKey);
  const { data: all } = useLive<Status>("/status", often);
  const { data: status } = useLive<Status>(project ? "/status?project=" + encodeURIComponent(project) : "/status", often);
  const chats = useLive<Chat[]>("/chats?limit=100", often);
  // The status counts the drafts among the open pull requests, and only their list tells them apart.
  const { data: pulls } = useLive<Pull[]>("/pulls?state=open&limit=200" + (project ? "&project=" + encodeURIComponent(project) : ""), seldom);
  const { data: machines } = useLive<Machine[]>("/machines", seldom);
  const { data: schedules } = useLive<(Switched & { repo: string })[]>("/schedules", seldom);
  const { data: guards } = useLive<(Switched & { repos: string[] })[]>("/guards", seldom);
  const { data: decisions } = useLive<PullQuestions[]>("/decisions", seldom);
  const { data: suggestions } = useLive<Suggestion[]>("/suggestions", seldom);
  const { data: marks } = useLive<Marks>("/inbox/marks", seldom);

  // With a project chosen, what names repositories counts only when one of them is the project's.
  const repos = status?.repos || [];
  const inProject = (names: string[]) => !project || !names.length || names.some((n) => repos.some((r) => r.repo.toLowerCase() === n.toLowerCase()));

  return {
    project,
    counts: status
      ? {
          now: waitingFor({ status, chats: chats.data?.filter((c) => !project || projectOf(repos, c.repo) === project), decisions, suggestions, marks }),
          tasks: status.running.length,
          pulls: pulls && mergesWaiting(pulls, repos),
          schedules: schedules?.filter((s) => s.on && inProject([s.repo])).length,
          guards: guards?.filter((g) => g.on && inProject(g.repos)).length,
          memory: notesWaiting(status),
        }
      : {},
    chats,
    repos: all?.repos || [],
    computers: all ? computersOf(all.running, machines || []) : [],
    plan: all?.plan,
    chatPlans: all?.chat_plans,
  };
}
