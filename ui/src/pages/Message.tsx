import { FileQuestion, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { focus, plainButton } from "~/app/look";
import { t } from "~/i18n";
import { newAppKey, useStored } from "~/lib/stored";
import { cn } from "~/lib/utils";
import { link } from "~/router";

// Message is a whole page that only says something, with what the user can do about it.
export function Message({ icon: Icon, title, text, children }: { icon: LucideIcon; title: string; text: string; children?: ReactNode }) {
  return (
    <div className="flex h-full min-w-0 flex-1 flex-col items-center justify-center gap-5 p-6 text-balance text-center text-app text-app-fg" data-slot="empty">
      <Icon aria-hidden="true" className="size-6 text-app-mut" />
      <div className="max-w-sm">
        <p className="font-semibold text-lg">{title}</p>
        <p className="mt-1 wrap-anywhere text-app-mut">{text}</p>
      </div>
      {children && <div className="flex max-w-sm flex-wrap justify-center gap-2">{children}</div>}
    </div>
  );
}

export function NotFound() {
  const isNew = useStored(newAppKey) === "on";
  return (
    <Message icon={FileQuestion} text={t("page.notFoundText")} title={t("page.notFound")}>
      <a className={cn(plainButton, focus)} {...link("/")}>
        {t(isNew ? "page.board" : "page.home")}
      </a>
    </Message>
  );
}
