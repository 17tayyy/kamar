// What the pages of the brain show: its notes, what changed in them and how they stand.

// NoteUtility is what tasks and sessions did with a note, the older the less: how many tasks were given it, how many
// times sessions read it, and how many tasks it helped, went unused in, confused or whose reviewer repeated it; score
// sums it up from -1 to 1, and confused_why is what the latest task it confused said.
export interface NoteUtility {
  shown: number;
  read: number;
  helped: number;
  unused: number;
  confused: number;
  repeated: number;
  score: number;
  confused_why?: string;
  confused_task?: string;
}

export interface BrainNote {
  path: string;
  shelf: string;
  name: string;
  description: string;
  kind?: string;
  tags?: string[];
  verified?: string;
  written: string;
  archived?: boolean;
  status?: "stale" | "review" | "verified";
  learned?: { task: string; issue?: string; outcome: "kept" | "accepted"; why?: string; at: string };
  utility?: NoteUtility;
}
