import { ChevronLeft, Search } from "lucide-react";
import { Fragment, type ReactNode } from "react";
import { link } from "../router";

// Topbar is the bar on top of a page: where it is, as links back up, what the page is, what it shows beside that, such
// as tabs, and what can be done there.
export function Topbar({
  crumbs,
  back,
  sub,
  after,
  children,
}: {
  crumbs: (string | { to: string; label: string })[];
  back?: string;
  sub?: string;
  after?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className="topbar">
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
        {sub && <span className="crumbs-sub">{sub}</span>}
      </div>
      {after}
      <div className="right">
        {children}
        <button className="icon-btn mobile-only" onClick={() => window.dispatchEvent(new Event("kamar:palette"))} aria-label="Search">
          <Search size={17} />
        </button>
      </div>
    </div>
  );
}
