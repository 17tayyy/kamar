import { useEffect } from "react";
import { openNewTask } from "~/components/work/NewTask";
import { setPaused } from "~/components/work/Queue";
import { startDesktop, startTray, trayAsked } from "~/lib/desktop";
import { notice, startNotices, type Notice } from "~/notifications";
import { moved, navigate, useAddress, useHash } from "~/router";
import { takeAgentEvent, type AgentEvent } from "~/work/agents";
import { useEvents } from "./api";

// useAround is what the app does around its pages, whichever frame it has: the notifications, the desktop app's tray,
// the old addresses and what waits in the window's title.
export function useAround(path: string, waiting: number, paused: boolean) {
  // With what it points at within its page: a setting has its place by it.
  const address = useAddress() + useHash();
  useEvents((e) => (e.type === "notify" ? notice(e.data as Notice, path) : takeAgentEvent(e as AgentEvent)));
  useEffect(startNotices, []);
  useEffect(startDesktop, []);
  // The desktop app's tray reaches the page through these, and opens its window with ?tray= when it had none.
  useEffect(() => startTray({ newTask: openNewTask, togglePause: () => void setPaused(!paused) }), [paused]);
  useEffect(() => {
    if (trayAsked() === "newTask") openNewTask();
  }, []);
  // A page opened by an address of kamar's first web, as that of a notification or an old link.
  useEffect(() => {
    if (moved(address) !== address) navigate(address, true);
  }, [address]);
  useEffect(() => {
    document.title = waiting > 0 ? `(${waiting}) kamar` : "kamar";
  }, [waiting]);
}
