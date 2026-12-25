import { gateOf, type ProposedNow, type RepoNow } from "~/data/projectSettings";
import type { OtherSetting, SettingNow, SettingsData } from "~/data/settingsWindow";

// The settings as the tests have kamar answer them: some of each type, in the shape of GET /settings/window.
const words = (label: string, desc: string, unit?: string) => ({ en: { label, desc, unit }, es: { label, desc, unit } });
const one = (key: string, type: SettingNow["type"], value: unknown, label: string, desc: string, more: Partial<SettingNow> & { unit?: string } = {}): SettingNow => {
  const { unit, ...rest } = more;
  const standard = "default" in rest ? rest.default : value;
  return { key, type, value, default: standard, changed: JSON.stringify(value) !== JSON.stringify(standard), ...words(label, desc, unit), ...rest };
};
const other = (key: string, section: string, page: string, label: string, desc: string): OtherSetting => ({ key, section, page, ...words(label, desc) });
const folded = true;
const model = { form: "model", max: 80 };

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
        one("agents.task.effort", "one_of", "medium", "Effort of the agent of a task", "From low to max.", { options: ["low", "medium", "high"] }),
        one("rounds", "number", 2, "Rounds before a task needs you", "The most rounds a task takes. More rounds spend more.", { whole: true, min: 1, max: 10, unit: "rounds" }),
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
    others: [
      other("notify.contact", "notices", "notifications", "Contact for the push services", "Where they write to when something is wrong."),
      other("autostart.fallback", "computers", "factory", "If its computer is off", "Where an automatic task goes meanwhile."),
    ],
  };
}
