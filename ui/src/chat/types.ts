// A conversation with Claude, as /api/chats gives it, and what happens in it, as its events tell: see
// internal/chat/doc.go for the format.
import type { Chat } from "~/data/types";

export interface ChatFile {
  id?: string;
  name: string;
  type?: string;
  size: number;
}

export interface Queued {
  id: number;
  text: string;
  files?: ChatFile[];
  now?: boolean;
  at: string;
}

// OpenChat is a conversation as its page needs it.
export interface OpenChat extends Chat {
  machine?: string;
  // provider is the agent it talks with: claude, or one of those the chat talks with over the Agent Client Protocol.
  provider?: string;
  model?: string;
  effort?: string;
  // permission is the permission mode it goes on in.
  permission?: string;
  // fast is how its Claude Code's fast mode stands, on, off or cooldown, when it runs and has one.
  fast?: string;
  branch?: string;
  worktree?: boolean;
  running?: boolean;
  lost?: boolean;
  archived?: boolean;
  cost_usd?: number;
  queue?: Queued[];
  queue_held?: boolean;
}

export interface ChatEvent {
  seq?: number;
  kind: string;
  at: string;
  text?: string;
  files?: ChatFile[];
  block?: string;
  after?: number;
  tool?: string;
  tool_kind?: string;
  tool_id?: string;
  // parent is the call that launched the subagent this is of.
  parent?: string;
  input?: unknown;
  is_error?: boolean;
  permission?: { id: string; input?: unknown; description?: string; blocked_path?: string; suggestions?: unknown };
  request?: string;
  decision?: string;
  answers?: Record<string, string>;
  cost_usd?: number;
  tokens?: { input?: number; output?: number; cache_write?: number; cache_read?: number };
  stop?: string;
  code?: string;
  worktree?: { branch?: string; folder?: string };
  // git is what a commit, a push, a pull request or a merge of the user's did, in a git event.
  git?: { sha?: string; subject?: string; branch?: string; repo?: string; number?: number; url?: string };
  // changes are the files a turn changed, without their diffs, in its files_changed event.
  changes?: { files?: { path: string; status?: string; additions?: number; deletions?: number }[]; more?: number; unread?: boolean };
}

// Draft is what Claude writes now, after the kept event after.
export interface Draft {
  after: number;
  parts: ChatEvent[];
}

// Sending is a file the user attaches to a message, its data in base64.
export interface Sending {
  name: string;
  type: string;
  data: string;
}
