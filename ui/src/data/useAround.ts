import { useEffect, useRef } from "react";
import { openNewTask } from "~/components/work/NewTask";
import { setPaused } from "~/components/work/Queue";
import { startDesktop, startTray, trayAsked, type Tray } from "~/lib/desktop";
import { notice, startNotices, tellsWorkers, type Notice } from "~/notifications";
import { moved, navigate, ownAddress, useAddress, useHash } from "~/router";
import { takeAgentEvent, type AgentEvent } from "~/work/agents";
import { useEvents } from "./api";

// useAround is what the app does around its pages, whichever frame it has: the notifications, the desktop app's tray,
// the old addresses and what waits in the window's title. paused is nothing until kamar says whether the queue is, and
// idea is for the frame where one is noted.
export function useAround(path: string, waiting: number, paused: boolean | undefined, idea?: () => void) {
  // With what it points at within its page: a setting has its place by it.
  const address = useAddress() + useHash();
  useEvents((e) => {
    if (e.type === "desktop") tellsWorkers(e.data as { key: string });
    else if (e.type === "notify") void notice(e.data as Notice, path);
    else takeAgentEvent(e as AgentEvent);
  });
  useEffect(startNotices, []);
  useEffect(startDesktop, []);
  // What the tray asks before kamar says whether the queue is paused waits for it.
  const toggles = useRef(false);
  const togglePause = () => {
    toggles.current = paused === undefined;
    if (paused !== undefined) void setPaused(!paused);
  };
  useEffect(() => {
    if (toggles.current) togglePause();
  }, [paused]);
  // The desktop app reaches the page through these, and one of before opens its window with ?tray= when it had none.
  const latest = useRef({ togglePause, idea });
  latest.current = { togglePause, idea };
  useEffect(() => {
    const tray: Tray = {
      newTask: openNewTask,
      togglePause: () => latest.current.togglePause(),
      open: (path) => {
        const to = ownAddress(path);
        if (to) navigate(to);
      },
      ...(idea && { idea: () => latest.current.idea?.() }),
    };
    const stop = startTray(tray);
    const asked = trayAsked();
    if (asked === "newTask" || asked === "togglePause") tray[asked]();
    return stop;
  }, []);
  // A page opened by an address of kamar's first web, as that of a notification or an old link.
  useEffect(() => {
    if (moved(address) !== address) navigate(address, true);
  }, [address]);
  useEffect(() => {
    document.title = waiting > 0 ? `(${waiting}) kamar` : "kamar";
  }, [waiting]);
}
