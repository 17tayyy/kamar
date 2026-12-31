import { Check } from "lucide-react";
import { dismiss, toast } from "~/components/Toast";
import { act } from "~/data/act";
import { api } from "~/data/api";
import type { History } from "~/data/history";
import type { Work } from "~/data/whole";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { focus } from "./look";

interface Item {
  item: string;
  what: string;
}

// without takes something done out of where it shows: the history and its work.
function without(path: string, data: unknown, repo: string, item: string): unknown {
  if (path.split("?")[0] === "/history") {
    const all = data as History;
    const releases = all.releases?.map((r) => (r.repo === repo ? { ...r, todo: r.todo.filter((x) => x.item !== item) } : r));
    return { ...all, releases: releases?.filter((r) => r.rows.length || r.todo.length) };
  }
  const work = path.startsWith("/work/") ? (data as Work) : undefined;
  if (!work?.task?.after_deploy) return data;
  return { ...work, task: { ...work.task, after_deploy: work.task.after_deploy.filter((x) => x.item !== item) } };
}

function checkTodo(repo: string, { item, what }: Item) {
  const check = (done: boolean) => api(`/next/${repo}/check`, { item, done });
  void act(() => check(true), { change: (path, data) => without(path, data, repo, item) }).then((took) => {
    if (!took) return;
    const undo = () => {
      dismiss(id);
      void act(() => check(false));
    };
    const id = toast(t("history.todoSaid"), { sub: what, ms: 5000, undo });
  });
}

// CheckTodo marks as done something left to do for a release, or once one is deployed.
export function CheckTodo({ repo, todo, className }: { repo: string; todo: Item; className?: string }) {
  return (
    <button
      aria-label={t("history.todoDone", { what: todo.what })}
      className={cn("group -m-1 grid shrink-0 cursor-pointer place-items-center p-1 phone:-my-2 phone:size-app-touch phone:-ms-3 phone:-me-2.5", focus, className)}
      data-todo={todo.item}
      onClick={() => checkTodo(repo, todo)}
      type="button"
    >
      <span className="grid size-4 place-items-center rounded-app-mark border border-app-line2 text-transparent group-hover:border-app-mut group-hover:text-app-mut">
        <Check className="size-3" />
      </span>
    </button>
  );
}
