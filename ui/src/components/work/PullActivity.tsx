// What GitHub says of a pull request beyond its brief: whether it can be merged and why not, its checks, reviews
// and comments; and the actions on it, from merging to commenting.

export interface PullState {
  body: string;
  draft: boolean;
  state: string;
  merged: boolean;
  mergeable: boolean | null;
  mergeable_state: string;
  head_sha: string;
}

export interface CheckRun {
  name: string;
  status: string;
  conclusion?: string;
  url?: string;
}

export interface ReviewItem {
  author: string;
  state: string;
  body?: string;
  at: string;
}

export interface Activity {
  state: PullState;
  checks: CheckRun[];
  reviews: ReviewItem[];
  comments: { author: string; body: string; at: string }[];
  line_comments: { author: string; body: string; path: string; line?: number; at: string; url: string }[];
  // automerge is how kamar merges it once it is ready, when the user asked it to.
  automerge?: string;
  // checks_forbidden says GitHub would not let kamar read its CI.
  checks_forbidden?: boolean;
}

export function checkState(c: CheckRun): "ok" | "fail" | "running" | "skip" {
  if (c.status !== "completed") return "running";
  if (c.conclusion === "success") return "ok";
  if (c.conclusion === "skipped" || c.conclusion === "neutral") return "skip";
  return "fail";
}
