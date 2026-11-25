import type { ReactNode } from "react";

// Section is a block of the settings: its title, what it is for, and an action on its right.
export function Section({ title, desc, action, children }: { title: string; desc?: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="set-section">
      <div className="set-head">
        <div>
          <h2>{title}</h2>
          {desc && <p>{desc}</p>}
        </div>
        {action}
      </div>
      {children}
    </section>
  );
}

// Field is one setting: its name and what it does on the left, and how to change it on the right.
export function Field({ label, desc, children, wide }: { label: string; desc?: string; children: ReactNode; wide?: boolean }) {
  return (
    <div className={"set-field" + (wide ? " wide" : "")}>
      <div className="set-label">
        <div>{label}</div>
        {desc && <div className="faint">{desc}</div>}
      </div>
      <div className="set-control">{children}</div>
    </div>
  );
}
