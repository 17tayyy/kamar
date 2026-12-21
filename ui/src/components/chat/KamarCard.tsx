import { Bell, BellOff, CornerDownRight, ExternalLink, Hand, MessageSquarePlus, PanelRight } from "lucide-react";
import { createContext, useContext, useEffect, useState } from "react";
import { viewPath, visualDoc, type Card } from "~/chat/cards";
import { act } from "~/data/act";
import { api, seldom, useData } from "~/data/api";
import type { PullQuestions, PullView, TaskState, TaskView } from "~/data/work";
import { GoOn, Reply } from "~/components/work/GoOn";
import { PullDecisions } from "~/components/work/PullDecision";
import { PullIcon, StatusIcon, stateName } from "~/components/work/Status";
import { Button } from "~/components/ui/button";
import { FileCard } from "~/components/chat/FileCard";
import { t, type Key } from "~/i18n";
import { link, navigate } from "~/router";
import { pullPath } from "~/work/review";

// box is the frame of a card of kamar's, as T3 Code frames one in its thread.
const box = "mx-1 flex flex-col gap-2.5 rounded-xl border border-border bg-card px-3 py-2.5 text-sm";
const ended = new Set<TaskState>(["waiting", "done", "not_done", "needs_human", "failed"]);
// running are the states in which its agent hears what the user tells it, without stopping.
const running = new Set<TaskState>(["running"]);

// KamarCard is a call to one of kamar's tools as a card: what it is about, kept up to date, with what the user can do.
// live says the call happens now, so a view it opens opens.
export function KamarCard({ card, call, at, live }: { card: Card; call?: string; at?: string; live?: boolean }) {
  switch (card.type) {
    case "task":
      return <TaskCard id={card.id} />;
    case "pull":
      return <PullCard pull={card.pull} />;
    case "waiting":
      return <WaitingCard tasks={card.tasks} />;
    case "view":
      return <ViewCard at={at} call={call} card={card} live={live} />;
    case "visual":
      return <Visual html={card.html} title={card.title} />;
    case "file":
      return <FileCard card={card} />;
    case "chapter":
      return (
        <h2 className="mt-2 flex scroll-mt-4 items-center gap-3 px-1 font-medium text-muted-foreground text-xs" data-chapter={call}>
          <span className="shrink-0">{card.title}</span>
          <span aria-hidden="true" className="h-px flex-1 bg-border" />
        </h2>
      );
  }
}

function Open({ to }: { to: string }) {
  return (
    <Button render={<a {...link(to)} />} size="xs" variant="outline">
      <ExternalLink />
      {t("card.open")}
    </Button>
  );
}

// CardChat is the conversation the cards are in, which a task's card can have follow it.
export const CardChat = createContext("");

// Follow has the conversation hear of the task, as kamar tells it of those its agent queued, or stop.
function Follow({ id }: { id: string }) {
  const chat = useContext(CardChat);
  const follows = `/chats/${encodeURIComponent(chat)}/follows`;
  // Each card asks for the list as it shows: one the agent queued a moment ago is followed already, though a list
  // asked for before it would say it is not for a while.
  const { data } = useData<{ tasks: string[] }>(chat ? `${follows}?task=${encodeURIComponent(id)}` : null, seldom);
  const tasks = data?.tasks;
  if (!chat || !tasks) return null;
  const following = tasks.includes(id);
  // The click shows at once on every card of the conversation, until each asks kamar again, which then has the last word.
  const change = (path: string, list: unknown) => {
    const was = (list as { tasks?: string[] } | undefined)?.tasks;
    if (path.split("?")[0] !== follows || !was) return list;
    const rest = was.filter((task) => task !== id);
    return { ...(list as object), tasks: following ? rest : [...rest, id] };
  };
  const flip = () =>
    act(() => api(`/chats/${encodeURIComponent(chat)}/follow`, { task: id, follow: !following }), {
      change,
      says: t(following ? "card.unfollowed" : "card.followed"),
    });
  return (
    <Button aria-pressed={following} data-action="follow" onClick={flip} size="xs" title={t(following ? "card.followingWhy" : "card.followWhy")} variant="ghost-muted">
      {following ? <Bell /> : <BellOff />}
      <span className="max-sm:sr-only">{t(following ? "card.following" : "card.follow")}</span>
    </Button>
  );
}

// asks says the task waits for the user to answer or decide, which its card shows without being asked.
const asks = (task: TaskView) => task.state === "waiting" || (task.state === "needs_human" && !!task.decision);

// AskChanges opens the box to tell a task that ended what to change, or how to go on.
function AskChanges({ state, open, onClick }: { state: TaskState; open: boolean; onClick: () => void }) {
  return (
    <Button aria-expanded={open} data-action="ask-changes" onClick={onClick} size="xs" variant="ghost-muted">
      <MessageSquarePlus />
      {t(state === "done" ? "goOn.doneSend" : "goOn.send")}
    </Button>
  );
}

function TaskCard({ id }: { id: string }) {
  const { data: task, error } = useData<TaskView>("/tasks/" + encodeURIComponent(id));
  const [changing, setChanging] = useState(false);
  if (!task) return error ? <p className="text-muted-foreground text-xs">{t("card.gone", { id })}</p> : <div className={box} data-card="task" aria-busy="true" />;
  return (
    <div className={box} data-card="task" data-state={task.state}>
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
        <StatusIcon state={task.state} />
        <div className="min-w-0 flex-1 basis-48">
          <p className="line-clamp-2 font-medium">{task.task}</p>
          <p className="text-muted-foreground text-xs">
            {stateName(task.state)} · {task.repo} · {task.id}
          </p>
        </div>
        <div className="ms-auto flex min-w-0 flex-wrap items-center justify-end gap-1">
          <Follow id={task.id} />
          {ended.has(task.state) && !asks(task) && <AskChanges onClick={() => setChanging(!changing)} open={changing} state={task.state} />}
          {running.has(task.state) && (
            <Button aria-expanded={changing} data-action="tell" onClick={() => setChanging(!changing)} size="xs" variant="ghost-muted">
              <CornerDownRight />
              {t("card.tell")}
            </Button>
          )}
          <Open to={"/tasks/" + encodeURIComponent(task.id)} />
        </div>
      </div>
      {ended.has(task.state) && (asks(task) || changing) && <GoOn task={task} />}
      {running.has(task.state) && changing && <Reply focus label={t("card.tell")} onCancel={() => setChanging(false)} placeholder={t("card.tellWhat")} task={task} />}
    </div>
  );
}

function PullCard({ pull }: { pull: string }) {
  const here = pullPath(pull);
  const { data: p, error } = useData<PullView>(here);
  const { data: decided } = useData<PullQuestions>(p ? here + "/decisions" : null);
  if (!p) return error ? <p className="text-muted-foreground text-xs">{t("card.gone", { id: pull })}</p> : <div className={box} data-card="pull" aria-busy="true" />;
  return (
    <div className={box} data-card="pull" data-state={p.state}>
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
        <PullIcon state={p.state} />
        <div className="min-w-0 flex-1 basis-48">
          <p className="line-clamp-2 font-medium">{p.title}</p>
          <p className="text-muted-foreground text-xs">
            {p.pull} · +{p.additions} −{p.deletions}
          </p>
        </div>
        <Open to={here} />
      </div>
      {p.brief?.summary && <p className="text-muted-foreground text-xs leading-5">{p.brief.summary}</p>}
      {decided && decided.questions.length > 0 && <PullDecisions pq={decided} />}
    </div>
  );
}

function WaitingCard({ tasks }: { tasks: { id: string; state: string; repo: string; task: string }[] }) {
  return (
    <div className={box} data-card="waiting">
      <p className="flex items-center gap-2 font-medium">
        <Hand className="size-4 text-muted-foreground" />
        {tasks.length ? t("card.waiting", { n: tasks.length }) : t("card.nothingWaits")}
      </p>
      {tasks.map((w) => (
        <a className="-mx-1.5 flex min-w-0 items-center gap-2 rounded-md px-1.5 py-1 hover:bg-accent/60" key={w.id} {...link("/tasks/" + encodeURIComponent(w.id))}>
          <StatusIcon state={w.state as TaskState} />
          <span className="min-w-0 flex-1 truncate">{w.task}</span>
          <span className="shrink-0 text-muted-foreground text-xs">{w.repo}</span>
        </a>
      ))}
    </div>
  );
}

const shownKey = "kamar.shown";

// firstShow says whether the call to show has not moved the app yet, and remembers that it has: the view opens once,
// not each time the thread is drawn again while its turn goes on or waits for the user.
export function firstShow(call: string): boolean {
  let shown: string[] = [];
  try {
    shown = JSON.parse(localStorage.getItem(shownKey) || "[]");
  } catch {
    shown = [];
  }
  if (shown.includes(call)) return false;
  try {
    localStorage.setItem(shownKey, JSON.stringify([...shown, call].slice(-200)));
  } catch {
    // Without storage the view still opens, once for this page.
  }
  return true;
}

let opened = Date.now();

// openedNow marks when the page of a conversation opened: a call made before it, as one made while the user looked
// at another page, was not seen happen, and opens nothing when they come back.
export function openedNow(): number {
  opened = Date.now();
  return opened;
}

const sectionNames: Record<string, Key> = {
  now: "nav.now",
  tasks: "nav.tasks",
  pulls: "nav.pulls",
  schedules: "nav.schedules",
  guards: "nav.guards",
  settings: "nav.settings",
};

// viewName says what a view is, as a card names it.
export function viewName(view: string, id: string): string {
  switch (view) {
    case "task":
      return t("card.viewTask", { id });
    case "diff":
      return t("card.viewDiff", { id });
    case "pull":
      return t("card.viewPull", { id });
    default:
      return t("card.viewSection", { name: sectionNames[id] ? t(sectionNames[id]) : id });
  }
}

function ViewCard({ card, call, at, live }: { card: Extract<Card, { type: "view" }>; call?: string; at?: string; live?: boolean }) {
  const to = viewPath(card.view, card.id);
  useEffect(() => {
    if (!live || !call || !at || Date.parse(at) < opened - 1_000 || card.place !== "main" || !firstShow(call)) return;
    navigate(to);
  }, [live, call, at, card.place, to]);
  if (card.place === "panel" && card.view === "task") return <TaskCard id={card.id} />;
  if (card.place === "panel" && card.view === "pull") return <PullCard pull={card.id} />;
  return (
    <div className={box} data-card="view">
      <div className="flex items-center gap-3">
        <PanelRight className="size-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 flex-1 truncate">
          {viewName(card.view, card.id)}
          {card.title && <span className="text-muted-foreground"> · {card.title}</span>}
        </span>
        <Open to={to} />
      </div>
    </div>
  );
}

// Visual is HTML Claude drew, in a frame of its own that runs no script and reaches nothing of the app.
function Visual({ html, title }: { html: string; title?: string }) {
  return (
    <figure className="mx-1 flex flex-col gap-1.5" data-card="visual">
      {title && <figcaption className="text-muted-foreground text-xs">{title}</figcaption>}
      <iframe className="h-80 w-full rounded-xl border bg-white" referrerPolicy="no-referrer" sandbox="" srcDoc={visualDoc(html)} title={title || t("card.visual")} />
    </figure>
  );
}
