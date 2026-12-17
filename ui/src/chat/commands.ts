// Adapted from T3 Code (https://github.com/pingdotgg/t3code, commit 9a20dd5e5). MIT License, Copyright (c) 2026 T3 Tools Inc. See third_party/t3code/LICENSE.
// Command is a command or a skill of Claude Code's, as /api/chats/commands gives it.
export interface Command {
  name: string;
  description?: string;
  argumentHint?: string;
}

// subsequence scores the letters of query found in order in value, the closer together the lower, or null.
function subsequence(value: string, query: string): number | null {
  let first = -1;
  let last = -1;
  let gaps = 0;
  let from = 0;
  for (const letter of query) {
    const i = value.indexOf(letter, from);
    if (i < 0) return null;
    if (first < 0) first = i;
    else gaps += i - last - 1;
    last = i;
    from = i + letter.length;
  }
  return first * 2 + gaps * 3 + (last - first + 1 - query.length) + Math.min(64, value.length - query.length);
}

// score is how well value answers query, the lower the better, or null when it does not: the same, how it starts, how
// one of its words starts, what it contains and, with loose, its letters in order.
export function score(value: string, query: string, base = 0, loose = true): number | null {
  if (!value || !query) return null;
  const longer = Math.min(64, Math.max(0, value.length - query.length));
  if (value === query) return base;
  if (value.startsWith(query)) return base + 2 + longer;
  const words = [" ", "-", "_", "/", ":"].map((mark) => value.indexOf(mark + query)).filter((i) => i >= 0);
  if (words.length) return base + 4 + (Math.min(...words) + 1) * 2 + longer;
  const inside = value.indexOf(query);
  if (inside >= 0) return base + 6 + inside * 2 + longer;
  const spread = loose ? subsequence(value, query) : null;
  return spread === null ? null : base + 400 + spread;
}

// searchCommands are the commands that answer what is written after the slash, the best first: by their name, and after
// those by what they say they do.
export function searchCommands(commands: Command[], written: string): Command[] {
  const query = written.trim().replace(/^\/+/, "").normalize("NFC").toLowerCase();
  if (!query) return commands;
  return commands
    .map((command) => {
      const scores = [score(command.name.normalize("NFC").toLowerCase(), query), score((command.description || "").normalize("NFC").toLowerCase(), query, 200, false)];
      return { command, score: Math.min(...scores.map((s) => s ?? Infinity)) };
    })
    .filter((c) => c.score < Infinity)
    .sort((a, b) => a.score - b.score || a.command.name.localeCompare(b.command.name))
    .map((c) => c.command);
}
