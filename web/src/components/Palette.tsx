import { BookOpen, CornerDownLeft, FolderPlus, Monitor, Moon, Pause, Play, Plus, Search, Settings, Sun } from "lucide-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, type PullLine, type TaskLine } from "../api";
import { t } from "../i18n";
import { navigate } from "../router";
import { setTheme, theme } from "../theme";
import { setPaused } from "./Queue";
import { sections } from "../sections";
import { PullIcon, StatusIcon } from "./Status";

const themeActions = [
  { theme: "system", key: "theme.useSystem", icon: <Monitor size={15} /> },
  { theme: "light", key: "theme.useLight", icon: <Sun size={15} /> },
  { theme: "dark", key: "theme.useDark", icon: <Moon size={15} /> },
] as const;

type Item = { group: string; icon: ReactNode; label: string; keys?: string[]; run: () => void; text: string };

// Palette finds anything in kamar and does anything there, by typing: Ctrl+K opens it.
export function Palette({ onClose, onNewTask, paused }: { onClose: () => void; onNewTask: () => void; paused: boolean }) {
  const [q, setQ] = useState("");
  const [at, setAt] = useState(0);
  const [tasks, setTasks] = useState<TaskLine[]>([]);
  const [pulls, setPulls] = useState<PullLine[]>([]);
  const list = useRef<HTMLDivElement>(null);

  const [notes, setNotes] = useState<{ path: string; name: string; description: string; shelf: string }[]>([]);
  useEffect(() => {
    const words = q.trim();
    if (!words) {
      setTasks([]);
      setPulls([]);
      setNotes([]);
      return;
    }
    const timer = window.setTimeout(() => {
      const e = encodeURIComponent(words);
      api<TaskLine[]>("/tasks?limit=8&q=" + e)
        .then(setTasks)
        .catch(() => {});
      api<PullLine[]>("/pulls?state=all&limit=6&q=" + e)
        .then(setPulls)
        .catch(() => {});
      api<{ path: string; name: string; description: string; shelf: string }[]>("/memory/notes?q=" + e)
        .then((n) => setNotes(n.slice(0, 6)))
        .catch(() => {});
    }, 180);
    return () => window.clearTimeout(timer);
  }, [q]);

  const go = (to: string) => () => navigate(to);
  const items = useMemo<Item[]>(() => {
    const actions: Item[] = [
      { group: t("palette.actions"), icon: <Plus size={15} />, label: t("task.new"), keys: ["C"], run: onNewTask, text: "" },
      {
        group: t("palette.actions"),
        icon: paused ? <Play size={15} /> : <Pause size={15} />,
        label: paused ? t("queue.resumeLong") : t("queue.pauseLong"),
        run: () => setPaused(!paused),
        text: "",
      },
      ...sections.map((n) => ({ group: t("palette.goTo"), icon: <n.icon size={15} />, label: t(n.key), keys: ["G", n.jump.toUpperCase()], run: go(n.to), text: "" })),
      { group: t("palette.goTo"), icon: <Settings size={15} />, label: t("nav.settings"), keys: ["Mod", ","], run: go("/settings"), text: "" },
      { group: t("palette.actions"), icon: <FolderPlus size={15} />, label: t("settings.addRepos"), run: go("/settings"), text: "" },
      ...themeActions.filter((a) => a.theme !== theme()).map((a) => ({ group: t("palette.actions"), icon: a.icon, label: t(a.key), run: () => setTheme(a.theme), text: "" })),
    ];
    for (const a of actions) a.text = a.label.toLowerCase();
    if (!q.trim()) return actions;
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    const fits = (text: string) => words.every((w) => text.includes(w));
    const found: Item[] = [
      ...actions.filter((a) => fits(a.text)),
      ...tasks.map((x) => ({ group: t("nav.tasks"), icon: <StatusIcon state={x.state} />, label: x.task, run: go("/tasks/" + x.id), text: "" })),
      ...pulls.map((p) => ({ group: t("pulls.title"), icon: <PullIcon state={p.state} />, label: `${p.title}`, run: go("/pulls/" + p.pull.replace("#", "/")), text: "" })),
      ...notes.map((n) => ({ group: t("nav.memory"), icon: <BookOpen size={15} />, label: n.name, run: go("/memory?note=" + encodeURIComponent(n.path)), text: "" })),
    ];
    return found;
  }, [q, tasks, pulls, notes, onNewTask, paused]);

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
