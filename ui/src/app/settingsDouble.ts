import type { ComputerNow, ComputersNow } from "~/data/computers";
import { gateOf, type ProposedNow, type RepoNow } from "~/data/projectSettings";
import type { SettingNow, SettingsData } from "~/data/settingsWindow";

// The settings as the tests have kamar answer them: some of each type, in the shape of GET /settings/window.
const words = (label: string, desc: string, unit?: string, says?: string) => ({ en: { label, says, desc, unit }, es: { label, says, desc, unit } });
const one = (key: string, type: SettingNow["type"], value: unknown, label: string, desc: string, more: Partial<SettingNow> & { unit?: string; says?: string } = {}): SettingNow => {
  const { unit, says, ...rest } = more;
  const standard = "default" in rest ? rest.default : value;
  return { key, type, value, default: standard, changed: JSON.stringify(value) !== JSON.stringify(standard), ...words(label, desc, unit, says), ...rest };
};
const folded = true;
const model = { form: "model", max: 80 };

const usage = (five: number, week: number) => ({
  five_hour_used_percent: five,
  five_hour_resets: "2026-12-26T21:00:00Z",
  week_used_percent: week,
  week_resets: "2026-12-29T09:00:00Z",
  as_of: "2026-12-26T18:00:00Z",
});
export const adaAccount = { folder: "~/.claude", signed_in: true, email: "ada@example.com", plan: "max", usage: usage(40, 72) };
export const teamAccount = { folder: "~/.claude-team", signed_in: true, email: "team@example.com", plan: "team", usage: usage(5, 20) };

export const computerDouble = (name: string, more: Partial<ComputerNow> = {}): ComputerNow => ({
  name,
  device: "d-" + name,
  slots: 3,
  online: true,
  worker: true,
  seen: "2026-12-26T18:00:00Z",
  running: 0,
  waiting: 0,
  doing: [],
  memory: { limit: "10G" },
  accounts: { takes: true, in_use: "~/.claude", known: [adaAccount] },
  ...more,
});

// The server and one computer, desk, which share an account.
export const computersDouble = (): ComputersNow => ({
  folded_changed: 0,
  settings: [
    one("autostart.fallback", "one_of", "", "While its computer is off", "Where an automatic task goes meanwhile.", { options: ["", "server"], computers: true }),
    one("machine", "one_of", "any", "New tasks run on", "Where a new task goes.", { options: ["", "any"], computers: true, default: "" }),
    one("memory", "text", "", "Memory for the server's tasks", "The most they take together.", { folded, form: "size", min: "512M" }),
    one("ready_every", "number", 10, "Bring ready worktrees up to date every", "How often a free computer does it.", { folded, whole: true, min: 1, max: 1440, unit: "minutes" }),
    one("oom_score_adj", "number", 500, "Kill agents first when memory runs out", "The higher, the sooner.", { folded, whole: true, min: 0, max: 1000 }),
  ],
  server: { slots: 4, doing: [], waiting: 0, memory: {}, accounts: { takes: true, in_use: "~/.claude", known: [{ ...adaAccount, email: "Ada@example.com" }, teamAccount] } },
  machines: [computerDouble("desk", { running: 1, waiting: 2, doing: [{ id: "t1", task: "Fix the cart" }] })],
  places: [
    { name: "desk", repos: null, names: null, any: true },
    { name: "server", repos: null, names: null, any: false },
  ],
});

export const usualDeps = ["go.sum", "pnpm-lock.yaml"];

export const repoDouble = (source: string, more: Partial<RepoNow> = {}): RepoNow => ({
  source,
  name: source.split("/").slice(-2).join("/"),
  automerge: false,
  protected: [".github/**"],
  lines: 400,
  gates: [],
  found: [],
  setup: "",
  keys: [],
  base: "",
  branch: "main",
  issues: "",
  linear_team: "",
  linear_project: "",
  computers: ["server", "desk"],
  public: false,
  fixes: true,
  briefs: "",
  linear_started: "",
  linear_review: "",
  ready: true,
  deps: usualDeps,
  verify: "",
  mcp: [],
  release: { tags: "", branch: "", on_merge: false, on_merge_usual: false, notify: true, sections: [], files: [] },
  ...more,
});

export const proposedDouble: ProposedNow = {
  setup: "pnpm install",
  verify: "pnpm dev, and open the shop",
  gates: [{ name: "test", command: "pnpm test", why: "the CI runs it" }],
  notes: "From ci.yml.",
  at: "2026-12-20T10:00:00Z",
};

export function settingsDouble(): SettingsData {
  return {
    file: "~/.config/kamar/kamar.yaml",
    folded_changed: 2,
    general: {
      folded_changed: 1,
      settings: [
        one("strange.language", "text", "", "Language kamar writes in", "The language of what kamar writes for you.", { max: 40 }),
        one("strange.zone", "text", "Europe/Madrid", "Time zone", "The time zone of the hours you set.", { form: "zone" }),
        one("chat.idle", "duration", "45m", "Stops after", "How long Claude Code waits for you. Your next message starts it.", { folded, default: "30m", min: "1m" }),
        one("chat.permission", "one_of", "auto", "Permissions of a new conversation", "The mode it starts with.", { folded, options: ["auto", "manual", "plan"] }),
        one("chat.dictation", "yes_no", true, "Dictation", "A microphone to say the message.", { folded }),
        one("generated", "list", ["**/go.sum"], "Files that come closed", "The globs of the files whose diff comes closed.", { folded, max: 200 }),
        one("inbox_review.max", "number", 40, "Inbox: the most it reads", "What is past it stays out.", { folded, whole: true, min: 1, max: 150 }),
      ],
      update: { version: "v1.4.0", on: true, channel: "releases", repo: "acme/kamar", branch: "main", max_hold: "15m" },
      windows: { version: "1.4.0" },
    },
    agents: {
      folded_changed: 1,
      settings: [
        one("agents.task.model", "text", "claude-opus-5-5", "Model of the agent of a task", "The Claude model that makes the change.", model),
        one("agents.task.effort", "one_of", "medium", "Effort of the agent of a task", "From low to max.", { options: ["low", "medium", "high", "xhigh", "max"], default: "high" }),
        one("rounds", "number", 2, "Rounds before a task needs you", "The most rounds a task takes. More rounds spend more.", {
          says: "How many times it tries on its own before it asks you",
          whole: true,
          min: 1,
          max: 10,
          unit: "rounds",
        }),
        one("linear.plan", "yes_no", true, "Prepare each issue of Linear", "On, an agent makes a task of it."),
        one("github.plan", "yes_no", true, "Prepare each issue of GitHub", "On, an agent makes a task of it."),
        one("pull_decisions.mode", "one_of", "recommended", "Decisions of pull requests", "What kamar does with each.", { options: ["recommended", "ask", "off"] }),
        one("pull_decisions.kinds", "list", ["product", "design"], "Which decisions", "Of which kinds.", { options: ["product", "design", "technical"] }),
        one("learn", "yes_no", true, "Learn from each task", "Its agent proposes notes."),
        one("librarian.on", "yes_no", true, "Librarian", "Once a day an agent tidies each shelf."),
        one("librarian.at", "time", "04:00", "Hour of the librarian", "When it comes each day."),
        one("prompt_notes.min_score", "number", 8.5, "How well a note has to fit", "From 2 to 50. More brings fewer notes.", { folded, default: 6, min: 2, max: 50 }),
        one("prompt_notes.best_share", "number", 0.8, "Share of the best note", "From 10 to 100. A note has to reach it.", { folded, percent: true, min: 0.1, max: 1, unit: "%" }),
      ],
      sources: { github: { state: "saved", who: "me" }, linear: { state: "missing" } },
    },
    auto: {
      folded_changed: 0,
      settings: [
        one("autostart.on", "yes_no", false, "Start automatic tasks on their own", "On, they start in their order. Off, they wait for you."),
        one("autostart.manual", "yes_no", false, "Manual ones too", "The manual ones go out as well."),
        one("autostart.linear", "yes_no", false, "Issues from Linear come in automatic", "On, their tasks start on their own."),
        one("ci_fix", "yes_no", true, "Fix the checks of its pull requests", "Its agent goes on with what failed."),
        one("brief_wait", "number", 30, "Quiet before a brief", "It waits this long with no pushes.", { folded, whole: true, min: 1, max: 1440, unit: "minutes" }),
      ],
      sources: { github: { state: "saved", who: "me" }, linear: { state: "missing" } },
      pauses: { five_hour_percent: 90, week_percent: 80 },
    },
    projects: {
      projects: [
        {
          name: "shop",
          author: "",
          repos: [
            repoDouble("https://github.com/acme/shop", {
              automerge: true,
              gates: [{ ...gateOf("test[backend/**]=pnpm test"), last: { ok: true, at: "2026-12-20T10:00:00Z", task: "t1" } }, gateOf("lint=pnpm lint")],
              found: [gateOf("types=pnpm check")],
              keys: [{ name: "PAYMENTS_KEY", hosts: ["pay.example.com"], header: "", updated: "2026-12-20T10:00:00Z" }],
            }),
          ],
        },
        {
          name: "blog",
          author: "Ada <ada@example.com>",
          repos: [
            repoDouble("https://github.com/acme/blog", { automerge: true, gates: [gateOf("test=make test")] }),
            repoDouble("https://github.com/acme/theme", { proposal: "ready", proposed: proposedDouble, missing: true }),
          ],
        },
      ],
      automerge: { protected: [".github/**"], lines: 400 },
      header: "Authorization: Bearer",
      deps: usualDeps,
    },
    notices: {
      folded_changed: 0,
      settings: [
        one("notify.on.serious", "yes_no", true, "Something serious", "An error in production that is new."),
        one("notify.on.question", "yes_no", true, "A question", "A task asks you something."),
        one("notify.on.secret", "yes_no", true, "A missing secret", "A task waits for a secret only you have."),
        one("notify.on.pull", "yes_no", true, "A pull request that waits for your OK", "Once it has nothing left to do on it."),
        one("notify.on.failed", "yes_no", true, "Something did not work out", "With why."),
        one("notify.on.report", "yes_no", true, "A report is ready", "For you to read."),
        one("notify.on.releases", "yes_no", true, "Next releases", "What main has not deployed.", { folded }),
        one("notify.summary", "time", "off", "Daily summary", "Once a day.", { options: ["off"] }),
        one("notify.release.day", "one_of", "mon", "Next releases each week", "The day of the week.", {
          folded,
          options: ["mon", "tue", "wed", "thu", "fri", "sat", "sun", "off"],
        }),
        one("notify.release.at", "time", "09:00", "Time of the weekly release notice", "The time of that day.", { folded }),
        one("notify.webhook.url", "text", "", "Webhook", "An address kamar posts each notice to.", { folded, form: "address" }),
        one("notify.webhook.secret", "text", false, "Webhook secret", "kamar signs each body with it.", { folded, form: "secret" }),
        one("notify.desktop.on", "yes_no", false, "System notifications", "On the computers that run kamar worker.", { folded }),
        one("notify.contact", "text", "", "Contact for the push services", "Where they write to when something is wrong.", { folded, form: "contact" }),
      ],
      push: { ready: true, key: "AQAB", subscriptions: [] },
    },
    devices: {
      devices: [
        { id: "d1", name: "Chrome on Linux", paired: "2026-10-01T10:00:00Z", seen: "2026-10-05T10:00:00Z", this: true, notified: false },
        { id: "d2", name: "iPhone", paired: "2026-10-01T10:00:00Z", seen: "2026-10-04T10:00:00Z", this: false, notified: true },
      ],
    },
    connections: {
      folded_changed: 0,
      settings: [
        one("github_token_notice", "number", 14, "Notice before a token expires", "How many days before.", { whole: true, min: 1, max: 90, unit: "days" }),
        one("github.web", "text", "https://git.example.com", "Address of GitHub", "Where you open GitHub.", { folded, form: "site" }),
        one("github.api", "text", "", "Address of its API", "Where GitHub answers programs.", { folded, form: "https" }),
        one("linear.label", "text", "kamar", "Label", "An open issue with this label becomes a task."),
        one("linear.every", "duration", "", "Look for issues every", "How often kamar asks Linear.", { min: "30s" }),
        one("github.label", "text", "kamar", "Label on GitHub", "An open issue with this label becomes a task."),
        one("github.every", "duration", "", "Look for issues on GitHub every", "How often kamar asks GitHub.", { min: "30s" }),
      ],
      github: { web: "https://git.example.com", connected: false, accounts: null, keys: [{ name: "github:acme", owner: "acme", state: "saved", who: "octocat" }], held: true },
      linear: { state: "missing" },
      trackers: [{ name: "production", url: "https://errors.example.com", secret_name: "ERRORS_TOKEN", guards: ["New errors"], alerts: [] }],
      tracker_kinds: ["sentry", "other"],
    },
    accounts: {
      folded_changed: 0,
      settings: [
        one("claude_config", "text", "", "Claude account of the server's tasks", "The folder they run with.", { form: "folder", options: ["auto"] }),
        one("chat.claude_config", "text", "", "Claude account of the server's chats", "The folder the conversations run with.", { folded, form: "folder" }),
      ],
    },
    computers: computersDouble(),
  };
}
