import {
  ArrowUpToLine,
  Check,
  CircleDot,
  CircleSlash,
  Copy,
  ExternalLink,
  FileText,
  GitMerge,
  GitPullRequest,
  GitPullRequestClosed,
  Link2,
  Monitor,
  Play,
  Power,
  PowerOff,
  RotateCcw,
  Square,
  Trash2,
  Undo2,
  type LucideIcon,
} from "lucide-react";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import type { Action, Does } from "./boardActions";

const icons: Record<Does, LucideIcon> = {
  open: ExternalLink,
  page: FileText,
  issue: CircleDot,
  start: Play,
  first: ArrowUpToLine,
  again: RotateCcw,
  anew: RotateCcw,
  publish: GitPullRequest,
  leave: Check,
  move: Monitor,
  merge: GitMerge,
  hold: CircleSlash,
  github: ExternalLink,
  link: Link2,
  close: GitPullRequestClosed,
  reopen: GitPullRequest,
  revert: Undo2,
  stop: Square,
  duplicate: Copy,
  delete: Trash2,
  drop: Trash2,
  on: Power,
  off: PowerOff,
};

// BoardMenu is what can be done with a card or a row, and nothing else.
export function BoardMenu({ actions, close }: { actions: Action[]; close: () => void }) {
  return actions.map((a) => {
    const Icon = icons[a.does];
    return (
      <button
        className={cn("whitespace-nowrap", ["stop", "delete", "drop"].includes(a.does) && "text-app-red [&_svg]:text-app-red!")}
        data-does={a.does}
        key={a.does}
        onClick={() => {
          close();
          void a.run();
        }}
        role="menuitem"
        type="button"
      >
        <Icon size={14} /> {t(a.label)}
      </button>
    );
  });
}
