import { ArrowUpRight, type LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "~/components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "~/components/ui/empty";
import { t } from "~/i18n";

// Soon is a page that is not made yet: what will be there, and the page of the web at / that does its work meanwhile.
export function Soon({ icon: Icon, title, text, today, children }: { icon: LucideIcon; title: string; text: string; today?: string; children?: ReactNode }) {
  return (
    <Empty>
      <EmptyHeader className="max-w-md">
        <EmptyMedia variant="icon">
          <Icon />
        </EmptyMedia>
        <EmptyTitle className="text-balance">{title}</EmptyTitle>
        <EmptyDescription>{text}</EmptyDescription>
      </EmptyHeader>
      {(children || today) && (
        <EmptyContent>
          {children}
          {today && (
            <Button render={<a href={today} />} variant="outline">
              {t("soon.today")}
              <ArrowUpRight />
            </Button>
          )}
        </EmptyContent>
      )}
    </Empty>
  );
}
