import type { ApiKind } from "./brainPage";
import type { LibrarianRun } from "./work";

// BrainHealth is how the brain stands and how kamar keeps it in order, as GET /brain/health answers it.
// internal/api/brainhealth.go says what each field is.
export interface BrainHealth {
  off?: boolean;
  at?: string;
  checking?: boolean;
  failed?: string;
  notes: number;
  sound: number;
  fixed: FixedNote[];
  librarian: { on: boolean; at: string; next?: string; working: boolean; runs: LibrarianRun[] };
  idle_weeks: number;
  skills: { name: string; description?: string; source: string; path?: string }[];
}

export interface FixedNote {
  place: "me" | "project" | "others";
  project?: string;
  path: string;
  title: string;
  kind?: ApiKind;
  at: string;
  was: { ref: string; message: string }[];
}

export const healthAsks = "/brain/health";
export const skillAsks = (path: string) => "/wong/skill?path=" + encodeURIComponent(path);

// isHealth says whether what the page has is how the brain stands, and not its notes: one stays while the other comes.
export const isHealth = (data: unknown): data is BrainHealth => !!data && typeof data === "object" && "librarian" in data;
