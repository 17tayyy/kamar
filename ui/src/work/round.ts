import type { Round, TaskView } from "~/data/work";
import { t, type Key } from "~/i18n";

// isOpen says whether a round is the one its task is on: the last, while it runs and until kamar closes it.
export function isOpen(task: Pick<TaskView, "state" | "rounds">, round: Round): boolean {
  const running = task.state === "running" || task.state === "stopping";
  return running && round === task.rounds?.[task.rounds.length - 1] && !round.ended;
}

// roundText says how a round ended; of the one under way, that it goes on and what it does now.
export function roundText(task: Pick<TaskView, "state" | "rounds" | "phase">, round: Round): string {
  if (isOpen(task, round))
    return task.state === "stopping"
      ? t("activity.roundStopping", { n: round.number })
      : t("activity.roundRunning", { n: round.number, phase: t(`tasks.phase.${task.phase || "setup"}` as Key).toLocaleLowerCase() });
  if (round.agent_stopped) return t("task.agentStopped", { why: round.agent_stopped });
  return t("activity.round", { n: round.number, turns: round.turns });
}
