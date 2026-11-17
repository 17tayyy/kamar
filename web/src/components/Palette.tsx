import { BookOpen, CornerDownLeft, FolderPlus, GitPullRequest, LayoutGrid, MessageCircle, Newspaper, Pause, Play, Plus, Rocket, Search, Settings, SquareTerminal, Sun } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, type ConversationLine, type PullLine, type TaskLine } from "../api";
import { t } from "../i18n";
import { navigate } from "../router";
import { setPaused } from "./Queue";
import { PullIcon, StatusIcon } from "./Status";

type Item = { group: string; icon: ReactNode; label: string; keys?: string[]; run: () => void; text: string };

// Palette finds anything in kamar and does anything there, by typing: Ctrl+K opens it.
export function Palette({ onClose, onNewTask, onDigest, onAsk, paused }: { onClose: () => void; onNewTask: () => void; onDigest: () => void; onAsk: () => void; paused: boolean }) {
  const [q, setQ] = useState("");
  const [at, setAt] = useState(0);
  const [tasks, setTasks] = useState<TaskLine[]>([]);
  const [pulls, setPulls] = useState<PullLine[]>([]);
  const [convs, setConvs] = useState<ConversationLine[]>([]);
  const list = useRef<HTMLDivElement>(null);

  const [notes, setNotes] = useState<{ path: string; name: string; description: string; shelf: string }[]>([]);
  useEffect(() => {
    const words = q.trim();
    if (!words) {
      setTasks([]);
      setPulls([]);
      setConvs([]);
      setNotes([]);
      return;
    }
    const timer = window.setTimeout(() => {
      const e = encodeURIComponent(words);
      api<TaskLine[]>("/tasks?limit=8&q=" + e).then(setTasks).catch(() => {});
      api<PullLine[]>("/pulls?state=all&limit=6&q=" + e).then(setPulls).catch(() => {});
      api<ConversationLine[]>("/conversations?limit=6&q=" + e).then(setConvs).catch(() => {});
      api<{ path: string; name: string; description: string; shelf: string }[]>("/memory/notes?q=" + e).then((n) => setNotes(n.slice(0, 6))).catch(() => {});
    }, 180);
    return () => window.clearTimeout(timer);
  }, [q]);

  const go = (to: string) => () => navigate(to);
  const items = useMemo<Item[]>(() => {
    const actions: Item[] = [
      { group: t("palette.actions"), icon: <Plus size={15} />, label: t("task.new"), keys: ["C"], run: onNewTask, text: "" },
      { group: t("palette.actions"), icon: <MessageCircle size={15} />, label: t("strange.ask"), keys: ["Mod", "J"], run: onAsk, text: "" },
      { group: t("palette.actions"), icon: <SquareTerminal size={15} />, label: t("sessions.new"), run: go("/sessions/new"), text: "" },
      { group: t("palette.actions"), icon: paused ? <Play size={15} /> : <Pause size={15} />, label: paused ? t("queue.resumeLong") : t("queue.pauseLong"), run: () => setPaused(!paused), text: "" },
      { group: t("palette.actions"), icon: <Newspaper size={15} />, label: t("strange.digest"), run: onDigest, text: "" },
      { group: t("palette.goTo"), icon: <Sun size={15} />, label: t("nav.now"), keys: ["G", "N"], run: go("/"), text: "" },
      { group: t("palette.goTo"), icon: <MessageCircle size={15} />, label: t("nav.strange"), keys: ["G", "S"], run: go("/strange"), text: "" },
      { group: t("palette.goTo"), icon: <SquareTerminal size={15} />, label: t("nav.sessions"), keys: ["G", "X"], run: go("/sessions"), text: "" },
      { group: t("palette.goTo"), icon: <LayoutGrid size={15} />, label: t("nav.tasks"), keys: ["G", "T"], run: go("/tasks"), text: "" },
      { group: t("palette.goTo"), icon: <GitPullRequest size={15} />, label: t("nav.pulls"), keys: ["G", "P"], run: go("/pulls"), text: "" },
      { group: t("palette.goTo"), icon: <Rocket size={15} />, label: t("nav.releases"), keys: ["G", "R"], run: go("/releases"), text: "" },
      { group: t("palette.goTo"), icon: <BookOpen size={15} />, label: t("nav.memory"), keys: ["G", "M"], run: go("/memory"), text: "" },
      { group: t("palette.goTo"), icon: <Settings size={15} />, label: t("nav.settings"), keys: ["Mod", ","], run: go("/settings"), text: "" },
      { group: t("palette.actions"), icon: <FolderPlus size={15} />, label: t("settings.addRepos"), run: go("/settings"), text: "" },
    ];
    for (const a of actions) a.text = a.label.toLowerCase();
    if (!q.trim()) return actions;
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    const fits = (text: string) => words.every((w) => text.includes(w));
    const found: Item[] = [
      ...actions.filter((a) => fits(a.text)),
      ...tasks.map((x) => ({ group: t("nav.tasks"), icon: <StatusIcon state={x.state} />, label: x.task, run: go("/tasks/" + x.id), text: "" })),
      ...pulls.map((p) => ({ group: t("nav.pulls"), icon: <PullIcon state={p.state} />, label: `${p.title}`, run: go("/pulls/" + p.pull.replace("#", "/")), text: "" })),
      ...convs.map((c) =>
        c.kind === "session"
          ? { group: t("nav.sessions"), icon: <SquareTerminal size={15} />, label: c.title || c.id, run: go("/sessions/" + c.id), text: "" }
          : { group: t("nav.strange"), icon: <MessageCircle size={15} />, label: c.title || c.id, run: go("/strange/" + c.id), text: "" },
      ),
      ...notes.map((n) => ({ group: t("nav.memory"), icon: <BookOpen size={15} />, label: n.name, run: go("/memory?note=" + encodeURIComponent(n.path)), text: "" })),
    ];
    return found;
  }, [q, tasks, pulls, convs, notes, onNewTask, onDigest, onAsk, paused]);

  useEffect(() => setAt(0), [q]);
  useEffect(() => {
    list.current?.querySelector(".palette-item.on")?.scrollIntoView({ block: "nearest" });
  }, [at]);

  function run(i: number) {
    const item = items[i];
    if (!item) return;
    onClose();
    item.run();
  }

  let lastGroup = "";
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="dialog palette" role="dialog">
        <div className="palette-input">
          <Search size={17} />
          <input
            autoFocus
            placeholder={t("palette.placeholder")}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown") {
                e.preventDefault();
                setAt((a) => Math.min(a + 1, items.length - 1));
              } else if (e.key === "ArrowUp") {
                e.preventDefault();
                setAt((a) => Math.max(a - 1, 0));
              } else if (e.key === "Enter") {
                e.preventDefault();
                run(at);
              } else if (e.key === "Escape") {
                onClose();
              }
            }}
          />
          <kbd>Esc</kbd>
        </div>
        <div className="palette-list" ref={list}>
          {items.length === 0 && <div className="palette-group">{t("palette.nothing", { q })}</div>}
          {items.map((it, i) => {
            const head = it.group !== lastGroup ? it.group : "";
            lastGroup = it.group;
            return (
              <div key={i}>
                {head && <div className="palette-group">{head}</div>}
                <div className={"palette-item" + (i === at ? " on" : "")} onMouseMove={() => setAt(i)} onClick={() => run(i)}>
                  {it.icon}
                  <span className="t">{it.label}</span>
                  {it.keys ? (
                    <span className="k">
                      {it.keys.map((k) => (
                        <kbd key={k}>{k}</kbd>
                      ))}
                    </span>
                  ) : (
                    i === at && <CornerDownLeft size={13} className="faint" />
                  )}
                </div>
              </div>
            );
          })}
        </div>
        <div className="palette-foot">
          <span>
            <kbd>↑</kbd>
            <kbd>↓</kbd> {t("palette.move")}
          </span>
          <span>
            <kbd>↵</kbd> {t("palette.open")}
          </span>
          <span>
            <kbd>C</kbd> {t("task.new")}
          </span>
          <span>
            <kbd>G</kbd> + <kbd>T</kbd> {t("palette.goTo")}
          </span>
        </div>
      </div>
    </div>
  );
}
