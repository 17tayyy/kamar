import { ChevronLeft, Search } from "lucide-react";
import { Fragment, type ReactNode } from "react";
import { link } from "../router";

// Topbar is the bar on top of a page: where it is, as links back up, and what can be done there.
// Tabs, when the page has them, go beside where it is.
export function Topbar({ crumbs, back, tabs, children }: { crumbs: (string | { to: string; label: string })[]; back?: string; tabs?: ReactNode; children?: ReactNode }) {
  return (
    <div className={"topbar" + (tabs ? " with-tabs" : "")}>
      {back && (
        <a className="icon-btn mobile-only" {...link(back)}>
          <ChevronLeft size={18} />
        </a>
      )}
      <div className="crumbs">
        {crumbs.map((c, i) => (
          <Fragment key={i}>
            {i > 0 && <span className="sep">›</span>}
            {typeof c === "string" ? <span className="here">{c}</span> : <a {...link(c.to)}>{c.label}</a>}
          </Fragment>
        ))}
      </div>
      {tabs}
      <div className="right">
        {children}
        <button className="icon-btn mobile-only" onClick={() => window.dispatchEvent(new Event("kamar:palette"))} aria-label="Search">
          <Search size={17} />
        </button>
      </div>
    </div>
  );
}
