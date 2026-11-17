import { X } from "lucide-react";
import { t } from "../i18n";
import { Keys } from "./Keys";

// Shortcuts lists the keyboard shortcuts, opened with ?.
export function Shortcuts({ onClose }: { onClose: () => void }) {
  const groups: { title: string; items: [string[], string][] }[] = [
    {
      title: t("keys.anywhere"),
      items: [
        [["Mod", "K"], t("keys.palette")],
        [["Mod", "J"], t("keys.ask")],
        [["C"], t("keys.newTask")],
        [["/"], t("keys.search")],
        [["?"], t("keys.help")],
        [["Mod", ","], t("keys.settings")],
      ],
    },
    {
      title: t("keys.goTo"),
      items: [
        [["G", "N"], t("nav.now")],
        [["G", "S"], t("nav.strange")],
        [["G", "X"], t("nav.sessions")],
        [["G", "T"], t("nav.tasks")],
        [["G", "P"], t("nav.pulls")],
        [["G", "R"], t("nav.releases")],
        [["G", "M"], t("nav.memory")],
      ],
    },
    {
      title: t("keys.lists"),
      items: [
        [["J"], t("keys.next")],
        [["K"], t("keys.previous")],
        [["↵"], t("keys.open")],
        [["Esc"], t("keys.close")],
      ],
    },
  ];
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()} onKeyDown={(e) => e.key === "Escape" && onClose()}>
      <div className="dialog shortcuts" role="dialog" aria-label={t("keys.title")}>
        <div className="dialog-head">
          <span style={{ color: "var(--text)" }}>{t("keys.title")}</span>
          <button className="icon-btn close" onClick={onClose} aria-label={t("common.close")} autoFocus>
            <X size={15} />
          </button>
        </div>
        <div className="dialog-body shortcuts-body">
          {groups.map((g) => (
            <section key={g.title}>
              <h3>{g.title}</h3>
              {g.items.map(([k, what]) => (
                <div className="shortcut" key={what}>
                  <span>{what}</span>
                  <Keys k={k} />
                </div>
              ))}
            </section>
          ))}
        </div>
      </div>
    </div>
  );
}

// moveInList moves the focus to the next or the previous item of the list on the page, for j and k.
export function moveInList(step: 1 | -1): boolean {
  const items = [...document.querySelectorAll<HTMLElement>(".panel a.row, .panel a.conv, .panel a.tcard, .panel .wong-db tbody a")].filter(
    (el) => el.offsetParent !== null,
  );
  if (!items.length) return false;
  const at = items.indexOf(document.activeElement as HTMLElement);
  const next = items[at < 0 ? (step > 0 ? 0 : items.length - 1) : Math.min(items.length - 1, Math.max(0, at + step))];
  next.focus();
  next.scrollIntoView({ block: "nearest" });
  return true;
}
