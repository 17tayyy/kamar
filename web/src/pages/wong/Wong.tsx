import { BookOpen, Calendar, History, Puzzle, TriangleAlert, Waypoints } from "lucide-react";
import { useEffect } from "react";
import { api, useData } from "../../api";
import { toast } from "../../components/Toast";
import { t } from "../../i18n";
import { link, match, navigate, query, usePath } from "../../router";
import { ChangePage, HistoryPage } from "./History";
import { GraphPage } from "./Graph";
import { NewNote } from "./NewNote";
import { NotePage } from "./Note";
import { CorrectionsPage, SkillsPage, WeekPage } from "./Pages";
import { notePath, type Library } from "./shared";
import { ShelfList, WaitingPage } from "./Shelf";

// Wong is the brain inside kamar: the notes of a shelf with the one chosen beside them, each note as a page to edit,
// the graph, the corrections, the history with undo, the week and the skills.

export const views = [
  { id: "", icon: BookOpen, key: "wong.library" },
  { id: "graph", icon: Waypoints, key: "wong.graph" },
  { id: "corrections", icon: TriangleAlert, key: "wong.corrections" },
  { id: "history", icon: History, key: "wong.history" },
  { id: "week", icon: Calendar, key: "wong.week" },
  { id: "skills", icon: Puzzle, key: "wong.skills" },
] as const;

export function corrections(lib?: Library) {
  return (lib?.notes || []).filter((n) => !n.archived && n.findings?.length).length;
}

export function Wong() {
  const path = usePath();
  const view = match("/memory/:view", path)?.view || "";
  const seq = match("/memory/changes/:seq", path)?.seq;
  const note = query("note");
  const find = query("find");
  const { data: lib, error: libError } = useData<Library>("/wong/library");

  useEffect(() => {
    if (!find) return;
    const hit = lib?.notes.find((n) => n.name === find || n.path.endsWith("/" + find + ".md"));
    if (hit) {
      navigate(notePath(hit.path), true);
      return;
    }
    if (!lib) return;
    api<{ path: string; name: string }[]>("/memory/notes?q=" + encodeURIComponent(find))
      .then((found) => {
        if (found[0]) navigate(notePath(found[0].path), true);
        else {
          toast(t("memory.notFound", { name: find }), { kind: "info" });
          navigate("/memory", true);
        }
      })
      .catch(() => {});
  }, [find, lib]);

  let page;
  if (note && query("full")) page = <NotePage key={note} path={note} lib={lib} />;
  else if (seq) page = <ChangePage key={seq} seq={seq} />;
  else if (view === "graph") page = <GraphPage />;
  else if (view === "corrections") page = <CorrectionsPage lib={lib} />;
  else if (view === "history") page = <HistoryPage />;
  else if (view === "week") page = <WeekPage />;
  else if (view === "skills") page = <SkillsPage />;
  else if (view === "new") page = <NewNote lib={lib} />;
  else if (view === "waiting") page = <WaitingPage />;
  else page = <ShelfList lib={lib} error={libError} />;

  return <div className="wong-main">{page}</div>;
}

// ViewTabs are the views as tabs, for a phone, where the rail does not show.
export function ViewTabs({ lib, view }: { lib?: Library; view: string }) {
  const fix = corrections(lib);
  return (
    <nav className="wong-phone-tabs mobile-only" aria-label={t("nav.memory")}>
      {views.map((v) => (
        <a key={v.id} className={view === v.id ? "on" : ""} {...link(v.id ? "/memory/" + v.id : "/memory")}>
          <v.icon size={13} />
          {t(v.key)}
          {v.id === "corrections" && fix > 0 && <span className="wong-badge">{fix}</span>}
        </a>
      ))}
    </nav>
  );
}
