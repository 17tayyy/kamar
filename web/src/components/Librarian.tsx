import { BookOpen, Undo2 } from "lucide-react";
import { useState } from "react";
import { api, changed, useData, type Librarian, type LibrarianRun, type Settings } from "../api";
import { ago, at as clockAt } from "../format";
import { t, tn, type Key } from "../i18n";
import { applied, runSays, shelfSays, type Words } from "../librarian";
import { toast } from "./Toast";

// librarianWords say the librarian's summary in the user's language.
export const librarianWords: Words = {
  t: (key, vars) => t(key as Key, vars),
  tn: (key, n, vars) => tn(key as Key, n, vars),
};

async function undo(r: LibrarianRun) {
  try {
    await api("/brain/librarian/undo", { at: r.at });
    changed();
    toast(t("librarian.undoneToast"));
  } catch (e) {
    toast((e as Error).message, { kind: "error" });
  }
}

// LibrarianPanel is the librarian: what it does, when it runs next, a way to run it now, and its latest runs, each
// with what it wrote and proposed, and a way to undo what it wrote.
export function LibrarianPanel() {
  const { data: l } = useData<Librarian>("/brain/librarian");
  const { data: s } = useData<Settings>("/settings");
  const [starting, setStarting] = useState(false);
  if (!l) return null;
  const working = starting || l.working;

  async function run() {
    setStarting(true);
    try {
      await api("/brain/librarian", {});
      changed();
      toast(t("librarian.started"));
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setStarting(false);
    }
  }

  return (
    <section className="upkeep librarian">
      <div className="section-head">
        {t("librarian.section")}
        <span className="right faint upkeep-when">
          {l.on && l.next && !working ? t("librarian.next", { when: ago(l.next) }) : ""}
          <button className="btn quiet" disabled={working} onClick={run}>
            <BookOpen size={13} /> {working ? t("librarian.running") : t("librarian.run")}
          </button>
        </span>
      </div>
      <p className="upkeep-lead faint">{l.on ? t("librarian.lead", { weeks: s?.librarian.idle_weeks || 8 }) : t("librarian.off")}</p>
      <div className="boxed">
        {l.runs.length === 0 ? (
          <div className="calm faint">{t("librarian.never")}</div>
        ) : (
          l.runs.slice(0, 7).map((r) => {
            const said = runSays(r, librarianWords);
            return (
              <div className="upkeep-note librarian-run" key={r.at}>
                <BookOpen size={14} color="var(--text-3)" />
                <div className="lines">
                  <div className="title">
                    {said.title}{" "}
                    <span className="faint">
                      · {clockAt(r.at)}
                      {r.by === "hand" ? " · " + t("librarian.byHand") : ""}
                    </span>
                  </div>
                  <ul className="upkeep-findings">
                    {r.shelves.map((k) => (
                      <li key={k.shelf}>{shelfSays(k, librarianWords)}</li>
                    ))}
                    {r.held && <li>{t("librarian.held", { why: r.held })}</li>}
                    {r.undone && <li>{t("librarian.undone")}</li>}
                  </ul>
                </div>
                {applied(r) && !r.undone && (
                  <button className="btn quiet" onClick={() => undo(r)}>
                    <Undo2 size={13} /> {t("librarian.undo")}
                  </button>
                )}
              </div>
            );
          })
        )}
      </div>
    </section>
  );
}
