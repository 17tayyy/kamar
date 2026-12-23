import { lazy } from "react";
import { isStart } from "~/chat/starts";
import type { Loaded } from "~/data/live";
import type { Chat, Repo } from "~/data/types";
import { reviewPath } from "~/work/review";
import { GuardsPage } from "./GuardsPage";
import { NotFound } from "./Message";
import { NowPage } from "./NowPage";
import { PagesPage, PageWhole } from "./PagesPage";
import { PullPage } from "./PullPage";
import { PullsPage } from "./PullsPage";
import { ReviewPage } from "./ReviewPage";
import { SchedulesPage } from "./SchedulesPage";
import { SettingsPage } from "./SettingsPage";
import { TaskPage } from "./TaskPage";
import { TasksPage } from "./TasksPage";

// The editor and the markdown of a conversation come apart from the rest of the app.
export const ChatPage = lazy(() => import("./ChatPage").then((m) => ({ default: m.ChatPage })));
const NewChat = lazy(() => import("./NewChat").then((m) => ({ default: m.NewChat })));

// Page is the page of an address.
export function Page({ path, chats, repos }: { path: string; chats: Loaded<Chat[]>; repos: Repo[] }) {
  const task = /^\/tasks\/([^/]+)$/.exec(path)?.[1];
  if (task) return <TaskPage id={task} key={task} />;
  const pull = /^\/pulls\/([^/]+\/[^/]+)\/(\d+)$/.exec(path);
  if (pull) return <PullPage key={path} number={pull[2]} repo={pull[1]} />;
  // The new app has its board at / and opens there what only the inbox shows.
  if (path === "/" || path === "/inbox") return <NowPage />;
  if (path === reviewPath) return <ReviewPage />;
  if (path === "/pulls") return <PullsPage />;
  if (path === "/pages") return <PagesPage />;
  const page = /^\/pages\/([^/]+)$/.exec(path)?.[1];
  if (page) return <PageWhole id={page} key={page} />;
  if (path === "/tasks") return <TasksPage />;
  if (path === "/schedules") return <SchedulesPage />;
  if (path === "/guards") return <GuardsPage />;
  if (path === "/chat") return <NewChat repos={repos} />;
  const settings = /^\/settings(?:\/([^/]+)(?:\/([^/]+)(?:\/([^/]+))?)?)?$/.exec(path);
  if (settings) return <SettingsPage page={settings[1]} repo={settings[2] && decodeURIComponent(settings[2])} tab={settings[3]} />;
  const chat = /^\/chat\/([^/]+)$/.exec(path)?.[1];
  if (chat && isStart(chat)) return <NewChat id={chat} key={chat} repos={repos} />;
  return chat ? <ChatPage chats={chats} id={chat} /> : <NotFound />;
}
