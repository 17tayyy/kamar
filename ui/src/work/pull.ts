// pullIn is the pull request whose address on GitHub, the public one or a company's, a text has: its repository as
// owner/name and that repository's address, and its number.
export function pullIn(text: string | undefined): { repo: string; home: string; number: string } | undefined {
  const m = text ? /(https?:\/\/[^/\s"]+\/([^/\s"]+\/[^/\s"]+))\/pull\/(\d+)/.exec(text) : null;
  return m ? { repo: m[2], home: m[1], number: m[3] } : undefined;
}
