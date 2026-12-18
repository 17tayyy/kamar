import { ChevronLeft, ChevronRight } from "lucide-react";
import { Fragment, type ReactNode } from "react";
import { Button } from "~/components/ui/button";
import { t } from "~/i18n";
import { link } from "~/router";

export type Crumb = string | { to: string; label: string };

// Topbar is the row over a page: where it is, what it can show and what it can do.
export function Topbar({ crumbs, back, after, children }: { crumbs: Crumb[]; back?: string; after?: ReactNode; children?: ReactNode }) {
  return (
    <header className="flex min-h-12 shrink-0 flex-wrap items-center gap-x-4 gap-y-1 border-b px-4 py-1.5 max-md:px-3">
      <nav className="flex min-w-0 items-center gap-1.5 text-sm">
        {back && (
          <Button aria-label={t("common.back")} className="md:hidden" render={<a {...link(back)} />} size="icon-sm" variant="ghost-muted">
            <ChevronLeft />
          </Button>
        )}
        {crumbs.map((c, i) => (
          <Fragment key={i}>
            {i > 0 && <ChevronRight className="size-3.5 shrink-0 text-muted-foreground/60" />}
            {typeof c === "string" ? (
              <span className={i === crumbs.length - 1 ? "truncate font-medium" : "truncate text-muted-foreground"}>{c}</span>
            ) : (
              <a className="truncate text-muted-foreground hover:text-foreground" {...link(c.to)}>
                {c.label}
              </a>
            )}
          </Fragment>
        ))}
      </nav>
      {after}
      {children && <div className="ms-auto flex items-center gap-2">{children}</div>}
    </header>
  );
}
