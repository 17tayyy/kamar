import type { Decision } from "~/data/work";

// needsAgent says whether an option reaches the agent.
export const needsAgent = (o: { does?: string }) => !o.does || o.does === "go_on";

const closingDoes: string[] = ["fix", "comment", "resolve", "resolve_next", "silence", "nothing"];

// closesError says whether a decision is the one that closes an error's investigation: kamar does what each of its
// options says, and there is no other answer to give its agent.
export const closesError = (d: Decision) => d.options.some((o) => !!o.does && closingDoes.includes(o.does));
