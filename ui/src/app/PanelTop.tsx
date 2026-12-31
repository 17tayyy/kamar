import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp, Ellipsis, Maximize2, Minimize2, X } from "lucide-react";
import { useEffect, type KeyboardEvent, type ReactNode } from "react";
import { closeMenu, openMenu } from "~/components/work/ContextMenu";
import { GitHubMark } from "~/components/work/RepoChooser";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import type { Action } from "./boardActions";
import { BoardMenu } from "./BoardMenu";
import { focus, iconButton, roomyFoot, smallButton, touchButton } from "./look";
import { pageIcons, type PageName } from "./pageIcons";
import { StateIcon, type Standing } from "./StateIcon";

// useFocusBack gives the focus back to what had it, once what is open closes. What was only covered does not move for it.
export function useFocusBack() {
  useEffect(() => {
    const from = document.activeElement;
    return () => {
      if (from instanceof HTMLElement && document.activeElement === document.body) from.focus({ preventScroll: !!from.closest("[data-over]") });
    };
  }, []);
}

// leaveField has the first Escape leave the field, where the keys of the panel do nothing.
export function leaveField(e: KeyboardEvent) {
  if (e.key !== "Escape" || !(e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement)) return;
  e.preventDefault();
  e.target.blur();
}

interface Props {
  page: PageName;
  // where says what it is or how it stands. On all of the page its title goes there instead, with its reference.
  where: ReactNode;
  title?: { ref?: string; is: string };
  // with goes after either, in gray.
  with?: ReactNode;
  standing?: Standing;
  // github is where it is on GitHub.
  github?: string;
  // at is the place of what is open among the n next to it, -1 when it is not one of them.
  at: number;
  n: number;
  step: (by: number) => void;
  actions: Action[];
  close: () => void;
  phone: boolean;
  wide: boolean;
  setWide: (wide: boolean) => void;
  // split says it is at the side of a list, with all the room there is, and stays that it is what is there with nothing
  // else open: it does not close.
  split?: boolean;
  stays?: boolean;
}

// PanelTop heads what is open beside a page: where it is, what is next to it and what can be done with it.
export function PanelTop({ page, where, title, with: after, github, standing, at, n, step, actions, close, phone, wide, setWide, split, stays }: Props) {
  const full = wide && !phone;
  const button = cn(phone ? touchButton : iconButton, "disabled:cursor-default disabled:opacity-35", focus);
  const Page = pageIcons[page];
  return (
    <header className={cn("flex shrink-0 items-center", phone ? "h-app-top px-1" : cn("h-app-top gap-1 ps-5 pe-3", split && "ps-8 pe-4", full && "border-app-line border-b"))}>
      {phone && (
        <button aria-label={t("common.back")} className={button} onClick={close} type="button">
          <ChevronLeft />
        </button>
      )}
      <span className="me-2 flex min-w-0 flex-1 items-center gap-2 overflow-hidden whitespace-nowrap font-medium">
        {full && (
          <>
            <button
              className={cn("flex shrink-0 cursor-pointer items-center gap-2 font-normal text-app-mut hover:text-app-fg [&>svg]:size-4", focus)}
              onClick={() => setWide(false)}
              type="button"
            >
              <Page />
              {t(`frame.${page}`)}
            </button>
            <ChevronRight className="size-3.5 shrink-0 text-app-mut" />
          </>
        )}
        {standing && <StateIcon standing={standing} />}
        {full && title?.is ? (
          <span className="min-w-0 truncate" data-crumb="" title={title.is}>
            {title.ref && <span className="me-1.5 tabular-nums">{title.ref}</span>}
            {title.is}
          </span>
        ) : typeof where === "string" ? (
          <span className="min-w-0 truncate">{where}</span>
        ) : (
          where
        )}
        {after && <span className="shrink-0 font-normal text-app-md text-app-mut">· {after}</span>}
      </span>
      {github && !phone && <OnGitHubLink to={github} />}
      {at >= 0 && n > 1 && (
        <>
          <span className="mx-1 shrink-0 text-app-mut text-app-sm tabular-nums" data-at="">
            {t("detail.at", { n: at + 1, of: n })}
          </span>
          <button aria-label={t("detail.previous")} className={button} disabled={at === 0} onClick={() => step(-1)} title={t("detail.previous") + "  K"} type="button">
            <ChevronUp />
          </button>
          <button aria-label={t("detail.next")} className={button} disabled={at === n - 1} onClick={() => step(1)} title={t("detail.next") + "  J"} type="button">
            <ChevronDown />
          </button>
        </>
      )}
      {actions.length > 0 && (
        <button
          aria-haspopup="menu"
          aria-label={t("board.more")}
          className={button}
          onClick={(e) => openMenu(e.currentTarget, () => <BoardMenu actions={actions} close={closeMenu} />)}
          title={t("board.more")}
          type="button"
        >
          <Ellipsis />
        </button>
      )}
      {!phone && !split && (
        <button
          aria-label={t(full ? "detail.narrow" : "detail.wide")}
          className={button}
          onClick={() => setWide(!wide)}
          title={t(full ? "detail.narrow" : "detail.wide") + "  F"}
          type="button"
        >
          {full ? <Minimize2 /> : <Maximize2 />}
        </button>
      )}
      {!phone && !stays && (
        <button aria-label={t("common.close")} className={button} onClick={close} title={t("common.close") + "  Esc"} type="button">
          <X />
        </button>
      )}
    </header>
  );
}

// OnGitHubLink opens on GitHub what is open. On a phone what is beside it needs the room.
export const OnGitHubLink = ({ to, short }: { to: string; short?: boolean }) => (
  <a aria-label={t("prs.github")} className={cn(smallButton, "shrink-0", focus)} data-on-github="" href={to} rel="noreferrer" target="_blank">
    <GitHubMark />
    {short ? "GitHub" : t("prs.github")}
  </a>
);

// PanelFoot is what can be done with what is open, always in sight under its text, which goes out of it little by little.
// full gives it the column of the text, and side says that the data go on beside it.
export function PanelFoot({ full, side, children }: { full: boolean; side?: boolean; children: ReactNode }) {
  return (
    <footer className="flex shrink-0 phone:border-app-line phone:border-t" data-foot="">
      <div className="relative min-w-0 flex-1 before:pointer-events-none before:absolute before:inset-x-0 before:bottom-full before:h-6 before:bg-linear-to-t before:from-app-bg before:to-transparent phone:before:hidden">
        <div
          className={cn(
            "pt-1.5 pb-4 phone:px-4 phone:pt-2.5 phone:pb-[calc(12px+env(safe-area-inset-bottom))]",
            full ? roomyFoot : "px-5 [[data-vault]_&]:mx-auto [[data-vault]_&]:max-w-app-text [[data-vault]_&]:px-7",
          )}
        >
          {children}
        </div>
      </div>
      {full && side && <div className="w-app-rail shrink-0 border-app-line border-s @max-[860px]:hidden" />}
      {/* As much room as the bar of the scroll takes over it. */}
      {full && side && <div aria-hidden="true" className="h-0 shrink-0 overflow-hidden [scrollbar-gutter:stable]" />}
    </footer>
  );
}

// footRow are the buttons of a foot: each as wide as its words, and on a phone all of its width between them.
export const footRow = "flex items-center gap-2 phone:[&>*]:flex-1";
