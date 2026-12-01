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

// Field is one setting: its name, what it does and, as note, its default on the left, and how to change it on the
// right.
export function Field({ label, desc, note, children, wide, id }: { label: string; desc?: string; note?: string; children: ReactNode; wide?: boolean; id?: string }) {
  return (
    <div className={"set-field" + (wide ? " wide" : "")} id={id}>
      <div className="set-label">
        <div>{label}</div>
        {desc && <div className="faint">{desc}</div>}
        {note && <div className="set-default">{note}</div>}
      </div>
      <div className="set-control">{children}</div>
    </div>
  );
}
