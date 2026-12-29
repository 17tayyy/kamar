import { ChevronLeft, User, X } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { draftOf, setDraft, useDraft } from "~/data/drafts";
import type { FrameProject } from "~/data/frame";
import { t } from "~/i18n";
import { useShortcuts } from "~/lib/keyboard";
import { projectKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { takePlace } from "./brainView";
import { Choice, Choices } from "./Idea";
import { aside, focus, iconButton, mainButton, touchButton } from "./look";
import { aboutMe, teach, teachKey, teachProject } from "./noteSaid";
import { leaveField, useFocusBack } from "./PanelTop";
import { ProjectMark } from "./ProjectMark";
import { field } from "./WorkParts";

interface Props {
  onClose: () => void;
  projects: FrameProject[];
  phone: boolean;
}

// Teach tells kamar something in the user's words, in a panel where the brain opens a note. Saved, it is one, which opens in
// its place.
export function Teach({ onClose, projects, phone }: Props) {
  const text = useDraft(teachKey);
  const picked = useDraft(teachProject);
  const shown = useStored(projectKey);
  const own = projects.filter((p) => p.repos.length);
  const project = picked === aboutMe ? undefined : (own.find((p) => p.name === picked) ?? own.find((p) => p.name === shown));
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState("");
  const box = useRef<HTMLTextAreaElement>(null);
  const here = useRef(true);
  useFocusBack();
  useLayoutEffect(takePlace, []);
  useEffect(() => {
    // What it is about goes with what is written: with nothing left in the field, the next time is about the bar's project.
    const forget = () => void (draftOf(teachKey).trim() || setDraft(teachProject, ""));
    here.current = true;
    box.current?.focus();
    forget();
    return () => {
      here.current = false;
      forget();
    };
  }, []);
  useShortcuts([{ keys: "escape", run: onClose }]);
  async function save() {
    if (!text.trim() || saving) return;
    setSaving(true);
    setFailed("");
    const why = await teach(text, project?.name ?? "", () => here.current);
    if (!here.current) return;
    setSaving(false);
    setFailed(why ?? "");
  }
  const title = t("knows.teach");
  return (
    <aside aria-label={title} className={cn("flex min-w-0 flex-col bg-app-bg text-app-fg", aside(phone, false), "text-app")} data-panel="teach" onKeyDown={leaveField}>
      <header className={cn("flex shrink-0 items-center", phone ? "h-app-top-phone px-1" : "h-app-top gap-0.5 ps-5 pe-2.5")}>
        {phone && (
          <button aria-label={t("common.back")} className={cn(touchButton, focus)} onClick={onClose} type="button">
            <ChevronLeft />
          </button>
        )}
        <h2 className="min-w-0 flex-1 truncate font-medium text-app-mut phone:text-sm">{title}</h2>
        {!phone && (
          <button aria-label={t("common.close")} className={cn(iconButton, focus)} onClick={onClose} title={t("common.close") + "  Esc"} type="button">
            <X />
          </button>
        )}
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto px-5 pt-1.5 pb-2.5 phone:px-4 phone:pb-6.5">
        <p className="text-app-fg2 leading-[1.55] phone:text-app-touch">{t("knows.teach.how")}</p>
        <textarea
          aria-label={title}
          className={cn(field, "mt-3")}
          data-teach-text=""
          onChange={(e) => {
            setFailed("");
            setDraft(teachKey, e.target.value);
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void save();
          }}
          placeholder={t("knows.teach.hint")}
          readOnly={saving}
          ref={box}
          rows={5}
          value={text}
        />
        {failed && (
          <p className="mt-2 text-app-red wrap-anywhere" role="alert">
            {failed}
          </p>
        )}
        <Choices label={t("knows.teach.about")}>
          <Choice on={!project} onClick={() => setDraft(teachProject, aboutMe)} phone={phone}>
            <span aria-hidden="true" className="grid size-4 place-items-center rounded-app-mark bg-app-gray-soft text-app-fg2">
              <User className="size-2.75" />
            </span>
            {t("knows.me")}
          </Choice>
          {own.map((p) => (
            <Choice key={p.name} on={p === project} onClick={() => setDraft(teachProject, p.name)} phone={phone}>
              <ProjectMark at={projects.indexOf(p)} name={p.name} />
              <span className="truncate">{p.name}</span>
            </Choice>
          ))}
        </Choices>
      </div>
      <footer className="flex shrink-0 gap-2 border-app-line border-t px-5 py-2.75 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))]">
        <button className={cn(mainButton, "flex-1", focus)} data-teach-save="" disabled={!text.trim() || saving} onClick={() => void save()} type="button">
          {t("knows.teach.save")}
        </button>
      </footer>
    </aside>
  );
}
