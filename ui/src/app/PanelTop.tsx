import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp, Ellipsis, Maximize2, Minimize2, X } from "lucide-react";
import { useEffect, type KeyboardEvent, type ReactNode } from "react";
import { closeMenu, openMenu } from "~/components/work/ContextMenu";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import type { Action } from "./boardActions";
import { BoardMenu } from "./BoardMenu";
import { focus, iconButton, touchButton } from "./look";
import type { AppPage } from "./pages";
import { StateIcon, type Standing } from "./StateIcon";

// useFocusBack gives the focus back to what had it, once what is open closes.
export function useFocusBack() {
  useEffect(() => {
    const from = document.activeElement;
    return () => {
      if (from instanceof HTMLElement && document.activeElement === document.body) from.focus();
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
  page: AppPage["name"];
  where: ReactNode;
  standing?: Standing;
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
export function PanelTop({ page, where, standing, at, n, step, actions, close, phone, wide, setWide, split, stays }: Props) {
  const full = wide && !phone;
  const button = cn(phone ? touchButton : iconButton, "disabled:cursor-default disabled:opacity-35", focus);
  return (
    <header
      className={cn(
        "flex shrink-0 items-center",
        phone ? "h-app-top-phone px-1" : cn("h-app-top gap-0.5 ps-5 pe-2.5", split && "ps-9 pe-4 pt-1", full && "border-app-line border-b"),
      )}
    >
      {phone && (
        <button aria-label={t("common.back")} className={button} onClick={close} type="button">
          <ChevronLeft />
        </button>
      )}
      <span className="me-2 flex min-w-0 flex-1 items-center gap-1.75 overflow-hidden whitespace-nowrap font-medium text-app-mut">
        {full && (
          <>
            <button className={cn("cursor-pointer hover:text-app-fg", focus)} onClick={() => setWide(false)} type="button">
              {t(`frame.${page}`)}
            </button>
            <ChevronRight className="size-3 shrink-0" />
          </>
        )}
        {standing && <StateIcon standing={standing} />}
        {typeof where === "string" ? <span className="min-w-0 truncate">{where}</span> : where}
      </span>
      {at >= 0 && n > 1 && (
        <>
          <span className="me-0.5 shrink-0 text-app-mut text-app-xs tabular-nums" data-at="">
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
