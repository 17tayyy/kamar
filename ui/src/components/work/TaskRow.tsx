import { ArrowDown, ArrowUpToLine, Copy, ExternalLink, GitPullRequest, Link2, Monitor, Play, RotateCcw, Square, Trash2, Zap } from "lucide-react";
import { useEffect, useState } from "react";
import type { Outlook, TaskLine } from "~/data/work";
import { useAgentParts } from "~/work/agents";
import { at, clock, shortRepo, stopText, whyText } from "~/work/format";
import { t } from "~/i18n";
import { link, navigate } from "~/router";
import { Ago } from "~/components/work/Ago";
import { contextMenu } from "~/components/work/ContextMenu";
import { PlaceIcon, placeName } from "~/components/work/MachinePicker";
import { copyLink } from "~/components/work/Menu";
import { movable, moveTask } from "~/components/work/MoveTask";
import { Origin } from "~/components/work/Origin";
import { Pick, type Selection } from "~/components/work/Selection";
import { PullIcon, StatusIcon, Tag } from "~/components/work/Status";
import { openStart, StartChips } from "~/components/work/StartPanel";
import { stopTask } from "~/components/work/StopTask";
import { toast } from "~/components/Toast";
import { deleteTasks, duplicateTask, place, startTask, type Place } from "~/data/act";
import { Button } from "~/components/ui/button";
import { listRow } from "~/lib/listKeys";
import { cn } from "~/lib/utils";
import { pullIn } from "~/work/pull";

const ended = (s: string) => ["done", "not_done", "needs_human", "failed", "cancelled"].includes(s);

// TaskItems are what a task can do, on a right click on it wherever it is listed; down is the place under the next task of the
// backlog there, if any.
export function TaskItems({ task, down, close }: { task: TaskLine; down?: Place; close: () => void }) {
  const run = (what: () => unknown) => () => {
    close();
    what();
  };
  const pr = pullIn(task.pr);
  const removable = !["queued", "running", "waiting", "stopping"].includes(task.state);
  return (
    <>
      <button
        role="menuitem"
        onClick={() => {
          close();
          navigate("/tasks/" + task.id);
        }}
      >
        <ExternalLink size={13} /> {t("ctx.open")}
      </button>
      {task.state === "backlog" && (
        <button role="menuitem" onClick={run(() => startTask(task))}>
          <Play size={13} /> {t("task.start")}
        </button>
      )}
      {task.state === "backlog" && (
        <>
          <button
            role="menuitem"
            onClick={() => {
              close();
              openStart(task);
            }}
          >
            <Zap size={13} /> {t("start.open")}
          </button>
          <button role="menuitem" onClick={run(() => place(task.id, "top"))}>
            <ArrowUpToLine size={13} /> {t("start.top")}
          </button>
          {down && (
            <button role="menuitem" onClick={run(() => place(task.id, down))}>
              <ArrowDown size={13} /> {t("start.down")}
            </button>
          )}
        </>
      )}
      {movable(task) && (
        <button role="menuitem" onClick={run(() => moveTask(task))}>
          <Monitor size={13} /> {t("move.open")}
        </button>
      )}
      {(task.state === "queued" || task.state === "running" || task.state === "waiting" || task.state === "needs_human") && (
        <button
          role="menuitem"
          className="text-destructive-foreground [&_svg]:text-destructive-foreground!"
          onClick={() => {
            close();
            stopTask(task);
          }}
        >
          <Square size={12} /> {task.state === "running" ? t("task.stop") : task.state === "queued" ? t("task.cancel") : t("task.cancelWaiting")}
        </button>
      )}
      {ended(task.state) && (
        <button role="menuitem" onClick={run(() => duplicateTask(task, true))}>
          <RotateCcw size={13} /> {t("task.retry")}
        </button>
      )}
      {pr && (
        <button
          role="menuitem"
          onClick={() => {
            close();
            navigate(`/pulls/${pr.repo}/${pr.number}`);
          }}
        >
          <GitPullRequest size={13} /> {t("ctx.seePull")}
        </button>
      )}
      <div className="mx-2 my-1 h-px bg-border" />
      <button role="menuitem" onClick={run(() => duplicateTask(task, false))}>
        <Copy size={13} /> {t("task.duplicate")}
      </button>
      <button
        role="menuitem"
        onClick={() => {
          close();
          copyLink("/tasks/" + task.id, () => toast(t("common.linkCopied")));
        }}
      >
        <Link2 size={13} /> {t("common.copyLink")}
      </button>
      {removable && (
        <button
          role="menuitem"
          className="text-destructive-foreground [&_svg]:text-destructive-foreground!"
          onClick={() => {
            close();
            deleteTasks([task.id], t("task.deleting", { id: task.id }));
          }}
        >
          <Trash2 size={13} /> {t("task.delete")}
        </button>
      )}
    </>
  );
}

// useTick re-renders every second while on, for clocks that run.
export function useTick(on: boolean) {
  const [, set] = useState(0);
  useEffect(() => {
    if (!on) return;
    const timer = window.setInterval(() => set((n) => n + 1), 1000);
    return () => window.clearInterval(timer);
  }, [on]);
}

// TaskRow is a task in a list: where it stands, what it asked for and, while it runs, what its agent does now and
// for how long.
export function TaskRow({ task, live, verb, sel, outlook, down }: { task: TaskLine; live?: boolean; verb?: string; sel?: Selection; outlook?: Outlook; down?: Place }) {
  const parts = useAgentParts(task.id);
  const running = task.state === "running";
  const last = live && running ? [...parts].reverse().find((p) => p.kind === "tool" || p.text) : undefined;
  useTick(running && !!live);
  const stop = task.state !== "waiting" && task.state !== "done" && stopText(task);
  const why = task.state === "waiting" ? whyText(task.question) : task.state !== "done" && (stop || whyText(task.why));
  const plan = running && task.plan_until ? t("tasks.planWait", { at: at(task.plan_until) }) : "";
  const second = plan ? "" : last ? `${last.tool || ""} ${last.kind === "tool" ? last.detail || "" : last.text || ""}`.trim() : "";
  const tall = !!(plan || second || why);
  return (
    <a
      className={cn(
        "relative flex scroll-mt-9 -outline-offset-2 items-center gap-2.5 min-h-9.5 mx-1.5 my-0 px-3 py-0 rounded-md text-foreground max-md:min-h-12 max-md:mx-1 max-md:my-0 min-h-10 m-0 px-5 rounded-none gap-3" +
          (tall ? " items-start pt-[9px] pb-[9px] pt-2.5 pb-2.5" : " max-md:py-2") +
          (sel?.has(task.id) ? " bg-warning/14" : ""),
      )}
      {...listRow}
      {...link("/tasks/" + task.id)}
      {...contextMenu((close) => <TaskItems task={task} down={down} close={close} />)}
    >
      {verb && <span className="flex-none min-w-14.5 text-xs font-medium max-md:hidden max-md:text-warning-foreground text-warning-foreground mt-0.5">{verb}</span>}
      <Pick id={task.id} sel={sel}>
        <StatusIcon state={task.state} />
      </Pick>
      <span className="flex-none text-muted-foreground text-xs tabular-nums max-md:hidden min-w-13 w-10 hidden">{task.id}</span>
      <div className="flex-1 min-w-0 flex flex-col">
        <div className="min-w-0 flex-1 overflow-hidden text-ellipsis whitespace-nowrap font-medium text-sm max-md:line-clamp-2 max-md:whitespace-normal">{task.task}</div>
        <div className="truncate text-muted-foreground text-xs md:hidden">
          {shortRepo(task.repo)}
          {task.machine && " · " + placeName(task.machine)}
        </div>
        <Origin className="self-start md:hidden" task={task} />
        {second && (
          <div
            className="flex items-center w-[calc(100%_+_16px)] h-7.5 mx-[-8px] mb-3 px-2 py-0 border-0 rounded-md bg-transparent text-muted-foreground text-xs font-medium text-left hover:bg-accent/60 hover:[transition-duration:0s] [&_svg]:flex-none [&_svg]:text-muted-foreground no-underline gap-1.5 min-w-0 mt-0.5"
            key={second}
          >
            <span>{second}</span>
          </div>
        )}
        {plan && <div className="mt-[1px] text-muted-foreground text-xs overflow-hidden text-ellipsis whitespace-nowrap">{plan}</div>}
        {!plan && !second && why && (
          <div
            className={cn(
              "mt-[1px] text-muted-foreground text-xs overflow-hidden text-ellipsis whitespace-nowrap" +
                (stop ? " [display:-webkit-box] [-webkit-box-orient:vertical] [-webkit-line-clamp:2] [line-clamp:2] whitespace-normal leading-[1.45]" : ""),
            )}
          >
            {why}
          </div>
        )}
      </div>
      <div className="flex items-center flex-none gap-3">
        {running && (
          <Button
            variant="destructive-ghost"
            className="opacity-100"
            onClick={(e) => {
              e.preventDefault();
              stopTask(task);
            }}
          >
            <Square size={11} /> {t("task.stop")}
          </Button>
        )}
        {task.state === "backlog" && (
          <span className="inline-flex gap-[5px] min-w-0 max-md:hidden">
            <StartChips task={task} outlook={outlook} />
          </span>
        )}
        <Origin className="max-w-56 max-md:hidden" task={task} />
        {task.issue && <Tag>{task.issue}</Tag>}
        <span className="flex gap-3 max-md:hidden">
          <Tag>{shortRepo(task.repo)}</Tag>
          {task.machine && (
            <Tag title={t("prop.machine") + ": " + placeName(task.machine)}>
              <PlaceIcon machine={task.machine} size={11} /> {placeName(task.machine)}
            </Tag>
          )}
        </span>
        {task.pr && <PullIcon state={task.pr_state || "open"} size={14} />}
        {running && live ? (
          <span className="relative inline-flex items-center gap-1.5 h-5 pr-2 pl-1.5 py-0 rounded-lg border text-muted-foreground text-xs font-medium tabular-nums overflow-hidden after:content-[''] after:absolute after:inset-0 after:bg-[linear-gradient(100deg,_transparent_30%,_color-mix(in_oklch,_var(--warning-foreground)_22%,_transparent)_50%,_transparent_70%)]">
            <span className="animate-status-pulse" style={{ width: 5, height: 5, borderRadius: 3, background: "var(--warning-foreground)" }} />
            {clock(task.started)}
          </span>
        ) : (
          <Ago at={task.ended || task.started || task.created} />
        )}
      </div>
    </a>
  );
}
