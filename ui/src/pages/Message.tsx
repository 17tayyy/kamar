import { FileQuestion, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "~/components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "~/components/ui/empty";
import { t } from "~/i18n";
import { newAppKey, useStored } from "~/lib/stored";
import { link } from "~/router";

// Message is a whole page that only says something, with what the user can do about it.
export function Message({ icon: Icon, title, text, children }: { icon: LucideIcon; title: string; text: string; children?: ReactNode }) {
  return (
    <Empty className="h-full">
      <EmptyHeader>
        <EmptyMedia>
          <Icon />
        </EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        <EmptyDescription>{text}</EmptyDescription>
      </EmptyHeader>
      {children && <EmptyContent>{children}</EmptyContent>}
    </Empty>
  );
}

export function NotFound() {
  const isNew = useStored(newAppKey) === "on";
  return (
    <Message icon={FileQuestion} text={t("page.notFoundText")} title={t("page.notFound")}>
      <Button render={<a {...link("/")} />} variant="outline">
        {t(isNew ? "page.board" : "page.home")}
      </Button>
    </Message>
  );
}
