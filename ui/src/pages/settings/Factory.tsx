import { ChevronRight, GitMerge } from "lucide-react";
import { Fragment } from "react";
import { Chip } from "~/components/work/Chip";
import { Toggles } from "~/components/work/Form";
import { Select } from "~/components/work/Select";
import { Box, Field, Row, Section } from "~/components/work/SetField";
import { seldom, useData } from "~/data/api";
import type { AgentRun, Harness, Machine, Settings, Status } from "~/data/work";
import { t, type Key } from "~/i18n";
import { link } from "~/router";
import { keep, NumberOpt, SwitchOpt, TextOpt } from "./fields";
import { Advanced, Opt } from "./Opt";
import { repoPath } from "./save";

// Factory is what kamar does on its own: what it starts, where an automatic task goes while its computer is off, what
// it sees to in pull requests, and the share of the plan past which it starts nothing.
export function Factory({ s }: { s: Settings }) {
  const a = s.autostart;
  const { data: machines } = useData<Machine[]>("/machines", seldom);
  const { data: status } = useData<Status>("/status");
  const put = (next: Partial<typeof a>) => keep({ autostart: { ...a, ...next } });
  const others = (machines || []).filter((m) => m.slots > 0 || m.updating);
  const decide = s.pull_decisions;
  const plan = status?.plan;
  const cap = (p?: number) => (p ? p + " %" : t("settings.planNever"));
  return (
    <>
      <Section desc={t("factory.settingsDesc")} title={t("factory.title")}>
        <Box>
          <SwitchOpt k="autostart.on" on={a.on} set={(on) => put({ on })} />
          <SwitchOpt disabled={!a.on} k="autostart.manual" on={a.manual} set={(manual) => put({ manual })} />
          <SwitchOpt k="autostart.linear" on={a.linear} set={(linear) => put({ linear })} />
          <Opt k="autostart.fallback">
            <Select
              align="right"
              label={t("factory.fallback")}
              onChange={(fallback) => put({ fallback })}
              options={[{ value: "", label: t("factory.fallbackNone") }, { value: "server", label: t("start.server") }, ...others.map((m) => ({ value: m.name, label: m.name }))]}
              value={a.fallback}
            />
          </Opt>
        </Box>
        <AgentRuns s={s} />
      </Section>
      <Section desc={t("settings.onItsOwnDesc")} title={t("settings.onItsOwn")}>
        <Box>
          <SwitchOpt k="ci_fix" on={s.ci_fix} set={(ci_fix) => keep({ ci_fix })} />
          <NumberOpt hi={10} k="rounds" lo={1} now={s.rounds} set={(rounds) => keep({ rounds })} />
          <NumberOpt hi={1440} k="brief_wait" lo={1} now={s.brief_wait} set={(brief_wait) => keep({ brief_wait })} />
          <NumberOpt hi={50} k="briefs_per_day" lo={1} now={s.briefs_per_day} set={(briefs_per_day) => keep({ briefs_per_day })} />
          <Opt k="pull_decisions.mode">
            <Select
              align="right"
              label={t("settings.decisionMode")}
              onChange={(mode) => keep({ pull_decisions: { on: mode !== "off", kinds: decide.kinds, mode } })}
              options={(decide.modes || ["recommended", "ask", "off"]).map((m) => ({ value: m, label: t(("pd.mode." + m) as Key) }))}
              value={decide.mode || (decide.on ? "ask" : "off")}
            />
          </Opt>
          {decide.on && (
            <Opt k="pull_decisions.kinds">
              <Toggles
                label={t("settings.decisionKinds")}
                options={(decide.all || ["product", "design", "technical"]).map((k) => {
                  const on = decide.kinds.includes(k);
                  return {
                    key: k,
                    label: t(("pd.kind." + k) as Key),
                    on,
                    // One kind at least: none is the switch above, off.
                    press: () => {
                      const kinds = on ? decide.kinds.filter((x) => x !== k) : [...decide.kinds, k];
                      if (kinds.length) keep({ pull_decisions: { on: true, kinds, mode: decide.mode } });
                    },
                  };
                })}
              />
            </Opt>
          )}
        </Box>
      </Section>
      <Section desc={t("settings.planCapsDesc")} title={t("settings.planCaps")}>
        <Box>
          <Field label={t("settings.planFive")}>
            <Chip>{plan ? cap(plan.five_hour_pause_percent) : "…"}</Chip>
          </Field>
          <Field label={t("settings.planWeek")}>
            <Chip>{plan ? cap(plan.week_pause_percent) : "…"}</Chip>
          </Field>
        </Box>
      </Section>
    </>
  );
}

// The agents, in the order of kamar.yaml's agents block, and the efforts Claude Code takes.
const agentNames = ["plan", "task", "trial", "reviewer", "learn", "notes", "librarian", "fix_notes", "briefs", "strange"];
const efforts = ["low", "medium", "high", "xhigh", "max"];

function AgentRuns({ s }: { s: Settings }) {
  const put = (name: string, next: Partial<AgentRun>) => keep({ agents: { ...s.agents, [name]: { ...s.agents[name], ...next } } });
  return (
    <Advanced n={agentNames.length * 2 + 3}>
      {agentNames.map((name) => {
        const run = s.agents?.[name] || { model: "", effort: "" };
        return (
          <Fragment key={name}>
            <TextOpt k={`agents.${name}.model`} mono now={run.model} ok={(v) => v !== "" && !/\s/.test(v)} set={(model) => put(name, { model })} />
            <Opt k={`agents.${name}.effort`}>
              <Select align="right" label={name} onChange={(effort) => put(name, { effort })} options={efforts.map((e) => ({ value: e, label: e }))} value={run.effort} />
            </Opt>
          </Fragment>
        );
      })}
      <TaskHarness s={s} />
    </Advanced>
  );
}

// TaskHarness is what the agents of a task work with besides Claude Code's default tools.
function TaskHarness({ s }: { s: Settings }) {
  const h = s.agents?.harness || {};
  const put = (next: Partial<Harness>) => keep({ agents: { ...s.agents, harness: { ...h, ...next } } });
  const list = (v: string) =>
    v
      .split(",")
      .map((x) => x.trim())
      .filter(Boolean);
  return (
    <>
      <SwitchOpt k="agents.harness.user_settings" on={h.user_settings !== false} set={(user_settings) => put({ user_settings })} />
      <TextOpt k="agents.harness.user_mcp" mono now={(h.user_mcp || []).join(", ")} set={(v) => put({ user_mcp: list(v) })} />
      <TextOpt k="agents.harness.denied" mono now={(h.denied || []).join(", ")} placeholder="Bash(git push *)" set={(v) => put({ denied: list(v) })} />
    </>
  );
}

// AutoMerge is which repositories have kamar merge the pull requests of their tasks, each set on its own page.
export function AutoMerge({ s }: { s: Settings }) {
  return (
    <Section desc={t("settings.automergeDesc", { lines: s.automerge.lines })} title={t("settings.pageAutomerge")}>
      <Box>
        {s.repos.length === 0 && <p className="px-4 py-3 text-muted-foreground text-sm">{t("settings.automergeNone")}</p>}
        {s.repos.map((r) => {
          const on = r.automerge === "safe";
          return (
            <a className="block outline-none hover:bg-accent/50 focus-visible:bg-accent" key={r.source} {...link(repoPath(r, s.repos, "quality"))}>
              <Row
                end={
                  <>
                    <Chip tone={on ? "green" : "gray"}>{on ? t("opt.on") : t("opt.off")}</Chip>
                    <ChevronRight className="size-3.5 text-muted-foreground" />
                  </>
                }
                icon={<GitMerge />}
                sub={on ? t("settings.automergeOn", { lines: r.automerge_lines || s.automerge.lines }) : t("settings.automergeOff")}
                title={r.name}
              />
            </a>
          );
        })}
      </Box>
    </Section>
  );
}
