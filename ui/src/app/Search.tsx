import { Brain, CircleDot, GitPullRequest, Search as SearchIcon, Settings, X, type LucideIcon } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { api } from "~/data/api";
import type { BrainNote } from "~/data/brain";
import type { PullLine, TaskLine } from "~/data/work";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { settingsPages } from "~/pages/SettingsPage";
import { navigate } from "~/router";
import { notePath } from "~/work/notes";
import { Layer } from "./Layer";
import { touchButton } from "./look";
import type { AppPage } from "./pages";

interface Hit {
  key: string;
  icon: LucideIcon;
  text: string;
  kind: string;
  to: string;
}

const plain = (s: string) => s.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "");
const each = 12;
const latest = 30;

interface Found {
  q: string;
  hits: Hit[];
  error?: string;
}

const work = (x: TaskLine): Hit => ({ key: "t" + x.id, icon: CircleDot, text: x.task, kind: t("frame.found.task"), to: "/tasks/" + x.id });

async function find(q: string): Promise<Found> {
  if (!q) {
    return api<TaskLine[] | null>(`/tasks?limit=${latest}`).then(
      (tasks) => ({ q, hits: (tasks || []).map(work) }),
      (e: Error) => ({ q, hits: [], error: e.message }),
    );
  }
  const asked = encodeURIComponent(q);
  const [tasks, pulls, notes] = await Promise.allSettled([
    api<TaskLine[] | null>(`/tasks?limit=${each}&q=${asked}`),
    api<PullLine[] | null>(`/pulls?state=all&limit=${each}&q=${asked}`),
    api<BrainNote[] | null>(`/memory/notes?q=${asked}`),
  ]);
  const got = <T,>(r: PromiseSettledResult<T[] | null>) => (r.status === "fulfilled" && r.value) || [];
  const failed = [tasks, pulls, notes].find((r) => r.status === "rejected");
  return {
    q,
    error: failed && String((failed.reason as Error).message),
    hits: [
      ...got(tasks).map(work),
      ...got(pulls).map((x) => ({
        key: "p" + x.pull,
        icon: GitPullRequest,
        text: x.title,
        kind: `${t("frame.found.pull")} ${x.pull.split("#")[1]}`,
        to: "/pulls/" + x.pull.replace("#", "/"),
      })),
      ...got(notes)
        .slice(0, each)
        .map((x) => ({ key: "n" + x.path, icon: Brain, text: x.description || x.name, kind: t("frame.found.note"), to: notePath(x.path) })),
    ],
  };
}

// Search finds tasks, pull requests, notes and settings by their words, and with none has the pages and the latest
// tasks. What kamar finds comes all together.
export function Search({ open, onClose, pages, phone }: { open: boolean; onClose: () => void; pages: AppPage[]; phone: boolean }) {
  const [text, setText] = useState("");
  const [found, setFound] = useState<Found>({ q: "", hits: [] });
  const [at, setAt] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  const q = text.trim();

  useEffect(() => {
    if (!open) setText("");
  }, [open]);
  useEffect(() => {
    setAt(0);
    if (!open) return;
    let gone = false;
    const timer = window.setTimeout(() => void find(q).then((f) => !gone && setFound(f)), q ? 150 : 0);
    return () => {
      gone = true;
      window.clearTimeout(timer);
    };
  }, [open, q]);

  const places = useMemo(
    () => [
      ...pages.map((p) => ({ key: p.name, icon: p.icon, text: t(`frame.${p.name}`), kind: t("frame.goTo"), to: p.to })),
      ...settingsPages().map((s) => ({ key: "s" + s.to, icon: Settings, text: s.label, kind: t("frame.found.setting"), to: s.to })),
    ],
    [pages],
  );
  const answered = found.q === q;
  const known = answered ? found.hits : [];
  const hits: Hit[] = q ? [...known, ...places.filter((p) => plain(p.text).includes(plain(q)))] : [...places.slice(0, pages.length), ...known];
  const hot = Math.min(at, hits.length - 1);

  const go = (to: string) => {
    onClose();
    navigate(to);
  };
  const move = (by: number) => {
    if (!hits.length) return;
    const next = (hot + by + hits.length) % hits.length;
    setAt(next);
    list.current?.children[next]?.scrollIntoView?.({ block: "nearest" });
  };

  return (
    <Layer label={t("nav.search")} onClose={onClose} open={open} phone={phone}>
      <div className={cn("flex h-12.5 shrink-0 items-center gap-2.5 border-app-line border-b ps-4", phone ? "pe-1" : "pe-4")}>
        <SearchIcon className="size-4 shrink-0 text-app-mut" />
        <input
          aria-activedescendant={hits[hot] && "found-" + hot}
          aria-controls="found"
          aria-expanded="true"
          aria-label={t("nav.search")}
          autoComplete="off"
          autoFocus
          className="h-full min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-app-mut"
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              move(e.key === "ArrowDown" ? 1 : -1);
            }
            if (e.key === "Enter" && hits[hot] && !e.nativeEvent.isComposing) go(hits[hot].to);
          }}
          placeholder={t("frame.search")}
          role="combobox"
          value={text}
        />
        {phone ? (
          <button aria-label={t("common.close")} className={touchButton} onClick={onClose} type="button">
            <X />
          </button>
        ) : (
          <kbd className="rounded border border-app-line px-1 font-medium font-sans text-app-2xs text-app-mut">Esc</kbd>
        )}
      </div>
      <div className="min-h-0 overflow-y-auto p-1.25" id="found" ref={list} role="listbox">
        {hits.map((h, i) => (
          <button
            aria-selected={i === hot}
            className={cn(
              "flex w-full min-w-0 cursor-pointer items-center gap-2.5 rounded-app-row px-2.5 text-start aria-selected:bg-app-hov",
              phone ? "min-h-app-touch text-app-touch" : "min-h-9",
            )}
            id={"found-" + i}
            key={h.key}
            onClick={() => go(h.to)}
            onPointerMove={() => i !== hot && setAt(i)}
            role="option"
            tabIndex={-1}
            type="button"
          >
            <h.icon className="size-4 shrink-0 text-app-mut" />
            <span className="min-w-0 flex-1 truncate font-medium">{h.text}</span>
            <span className="shrink-0 text-app-mut text-app-sm">{h.kind}</span>
          </button>
        ))}
        {q && answered && !hits.length && !found.error && <p className="p-5.5 text-center text-app-mut">{t("frame.searchNone")}</p>}
        {answered && found.error && (
          <p className="px-2.5 py-3 text-app-red" role="alert">
            {t("frame.searchFailed", { why: found.error })}
          </p>
        )}
      </div>
    </Layer>
  );
}
