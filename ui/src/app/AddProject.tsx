import { Check, LoaderCircle, Search } from "lucide-react";
import { useEffect, useState } from "react";
import { api } from "~/data/api";
import { elsewhere } from "~/data/settingsAt";
import type { Found } from "~/data/work";
import { t, tn } from "~/i18n";
import { cn } from "~/lib/utils";
import { link } from "~/router";
import { ago } from "~/work/format";
import { focus, mainButton, plainButton } from "./look";
import { Named, Typed } from "./ProjectForm";
import { addRepos } from "./projectSave";
import { openSettings } from "./settingsNav";
import { h3, Says, under } from "./SettingsRow";

// AddProject has the repositories kamar finds on its computer and on GitHub, to choose one or several, and a field for the
// address of any other. To look for them asks GitHub: it is only done once the user asks to add one. first is with none yet,
// where nobody asked.
export function AddProject({ first, close }: { first?: boolean; close?: () => void }) {
  const [looking, setLooking] = useState(!first);
  const [found, setFound] = useState<Found>();
  const [failed, setFailed] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  const [q, setQ] = useState("");
  const [typed, setTyped] = useState("");
  const [why, setWhy] = useState("");
  const [busy, setBusy] = useState(false);
  const [tries, setTries] = useState(0);
  useEffect(() => {
    if (!looking) return;
    let gone = false;
    setFailed("");
    api<Found>("/settings/found")
      .then((f) => void (!gone && setFound(f)))
      .catch((e) => void (!gone && setFailed((e as Error).message)));
    return () => {
      gone = true;
    };
  }, [looking, tries]);

  const add = async (sources: string[]) => {
    if (busy || !sources.length) return;
    setBusy(true);
    setWhy("");
    const added = await addRepos(sources);
    setBusy(false);
    // What was written or chosen stays, with why, for it to be put right.
    if (typeof added === "string") return setWhy(added);
    close?.();
    if (added.length === 1) openSettings("projects", "", { project: added[0].project, repo: added[0].repo.source });
  };
  const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const shown = (found?.repos ?? []).filter((r) => words.every((w) => [r.shown, r.github, r.about].join(" ").toLowerCase().includes(w)));
  const { github } = found ?? {};
  return (
    <section aria-label={t("set.p.add")} className={cn(!first && "mt-5")} data-add-project="">
      <h3 className={h3}>{t(first ? "set.p.addFirst" : "set.p.add")}</h3>
      <Says>{t("set.p.addSays")}</Says>
      <form
        className="mt-3.5 grid grid-cols-[minmax(0,1fr)_auto] items-end gap-x-2 phone:grid-cols-1"
        onSubmit={(e) => {
          e.preventDefault();
          void add([typed.trim()].filter(Boolean));
        }}
      >
        <Named label={t("set.p.addAddress")}>
          <Typed label={t("set.p.addAddress")} placeholder="https://github.com/acme/api" set={setTyped} value={typed} />
        </Named>
        <button className={cn(plainButton, "phone:order-last phone:mt-2.5", focus)} data-deed="add-typed" disabled={busy || !typed.trim()} type="submit">
          {t("set.p.addOne")}
        </button>
        <div className="col-span-full mt-0.5">
          <Says>{t("set.p.addAddressSays")}</Says>
        </div>
      </form>
      {why && (
        <p className="mt-2.5 wrap-anywhere rounded-app-row bg-app-red-soft px-3 py-2 text-app-red text-app-sm phone:text-app" data-why="" role="alert">
          {why}
        </p>
      )}
      {!looking && (
        <button className={cn(plainButton, "mt-4 phone:w-full", focus)} data-deed="look" onClick={() => setLooking(true)} type="button">
          {t("set.p.addLook")}
        </button>
      )}
      {looking && !found && !failed && (
        <div className="flex items-center gap-2.5 py-6 text-app-mut" data-looking="" role="status">
          <LoaderCircle className="size-4 shrink-0 animate-spin motion-reduce:animate-none" />
          {t("set.p.addLooking")}
        </div>
      )}
      {failed && (
        <div className="mt-4 flex flex-wrap items-center gap-2.5" data-failed="">
          <p className="min-w-0 flex-1 wrap-anywhere text-app-red">{t("set.p.addFailed", { why: failed })}</p>
          <button className={cn(plainButton, focus)} onClick={() => setTries(tries + 1)} type="button">
            {t("gate.retry")}
          </button>
        </div>
      )}
      {found && (
        <>
          {github?.state !== "ok" && (
            <p className="mt-4 wrap-anywhere rounded-app-row bg-app-amber-soft px-3 py-2 text-app-amber text-app-sm phone:text-app" data-github={github?.state}>
              {github?.state === "none" ? t("set.p.addNoGitHub") : t("settings.githubFailed", { why: github?.problem ?? "" })}{" "}
              <a className={cn(under, focus)} {...link(elsewhere.connections)}>
                {t("set.p.addConnect")}
              </a>
            </p>
          )}
          {found.repos.length > 0 && (
            <label className="mt-4 flex h-8 items-center gap-2.25 rounded-app-row border border-app-line bg-app-card px-2.25 focus-within:border-app-mut phone:h-app-touch">
              <Search className="size-4 shrink-0 text-app-mut" />
              <input
                aria-label={t("set.p.addFind")}
                autoComplete="off"
                className="h-full min-w-0 flex-1 bg-transparent outline-none placeholder:text-app-mut phone:text-base"
                onChange={(e) => setQ(e.target.value)}
                placeholder={t("set.p.addFind")}
                value={q}
              />
            </label>
          )}
          {shown.length === 0 && (
            <p className="py-4 text-app-mut" data-none="">
              {t(words.length ? "settings.noMatch" : "set.p.addNone")}
            </p>
          )}
          <div aria-label={t("set.p.addFound")} className="mt-1.5 max-h-90 overflow-y-auto overscroll-contain" role="group">
            {shown.map((r) => {
              const on = r.added || picked.includes(r.source);
              return (
                <button
                  aria-pressed={on}
                  className={cn(
                    "flex min-h-11 w-full cursor-pointer items-center gap-3 rounded-app-row px-2 py-1.5 text-start hover:bg-app-hov disabled:cursor-default disabled:opacity-55 disabled:hover:bg-transparent",
                    focus,
                    "focus-visible:-outline-offset-2",
                  )}
                  data-found-repo={r.source}
                  disabled={r.added}
                  key={r.source}
                  onClick={() => setPicked(on ? picked.filter((x) => x !== r.source) : [...picked, r.source])}
                  type="button"
                >
                  <span
                    className={cn(
                      "grid size-4 shrink-0 place-items-center rounded-[5px] border border-app-line [&>svg]:size-3",
                      on && "border-app-primary bg-app-primary text-app-primary-fg",
                    )}
                  >
                    {on && <Check />}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block wrap-anywhere font-medium font-mono text-app-sm phone:text-app">{r.shown}</span>
                    {r.about && <span className="line-clamp-1 text-app-mut text-app-sm">{r.about}</span>}
                  </span>
                  <span className="shrink-0 text-app-mut text-app-sm">
                    {r.added ? t("settings.added") : [r.private && t("settings.private"), r.last && ago(r.last)].filter(Boolean).join(" · ")}
                  </span>
                </button>
              );
            })}
          </div>
        </>
      )}
      <div className="mt-4 flex gap-2 phone:[&>button]:flex-1">
        {found && found.repos.length > 0 && (
          <button className={cn(mainButton, focus)} data-deed="add-picked" disabled={busy || !picked.length} onClick={() => void add(picked)} type="button">
            {picked.length ? tn("settings.addN", picked.length) : t("settings.pick")}
          </button>
        )}
        {close && (
          <button className={cn(plainButton, focus)} onClick={close} type="button">
            {t("common.cancel")}
          </button>
        )}
      </div>
    </section>
  );
}
