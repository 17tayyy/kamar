import { Trash2 } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Markdown } from "~/components/work/Markdown";
import { gateOf, specOf, type ProposedNow, type RepoNow } from "~/data/projectSettings";
import { t } from "~/i18n";
import { cn } from "~/lib/utils";
import { whyText } from "~/work/format";
import { splitPaths } from "~/work/gate";
import { focus, iconButton, mainButton, plainButton } from "./look";
import { Typed } from "./ProjectForm";
import { acceptProposal, askProposal, dismissProposal, refused } from "./projectSave";
import { h3, Note } from "./SettingsRow";

interface Draft {
  setup: string;
  verify: string;
  gates: { name: string; command: string; paths: string; why?: string }[];
}

const draftOf = (p: ProposedNow): Draft => ({
  setup: p.setup,
  verify: p.verify,
  gates: p.gates.map((g) => ({ name: g.name, command: g.command, paths: (g.paths ?? []).join(", "), why: g.why })),
});

// Proposal is where what an agent proposes for a repository stands, over all of its settings: while it reads it, why it
// could not, or what it proposes beside what there is.
export function Proposal({ r }: { r: RepoNow }) {
  if (r.proposal === "ready" && r.proposed) return <Ready key={r.proposed.at} p={r.proposed} r={r} />;
  if (!r.proposal) return null;
  if (r.proposal !== "failed")
    return (
      <Note name="proposal" quiet>
        {t("set.p.proposalReading", { repo: r.name })}
      </Note>
    );
  return (
    <div className="mb-5" data-note="proposal">
      <Note name="proposal-failed">
        {t("set.p.proposalFailed", { repo: r.name })}
        {r.proposed?.error && ": " + whyText(r.proposed.error)}
      </Note>
      <div className="flex flex-wrap gap-2">
        <button className={cn(plainButton, focus)} data-deed="propose" onClick={() => void askProposal(r.source, r.name)} type="button">
          {t("suggest.again")}
        </button>
        {r.proposed?.blocked && (
          <button className={cn(plainButton, focus)} data-deed="dismiss" onClick={() => void dismissProposal(r.source, r.name)} type="button">
            {t("suggest.dismiss")}
          </button>
        )}
      </div>
    </div>
  );
}

const code = "whitespace-pre-wrap wrap-anywhere font-mono text-app-sm";
const None = () => <span className="text-app-mut text-app-sm">{t("set.p.pNone")}</span>;

// Both is a part of what there is beside what is proposed for it, or one under the other on a phone.
const Both = ({ name, title, now, next }: { name: string; title: string; now: ReactNode; next: ReactNode }) => (
  <div className="border-app-line border-t py-3" data-part={name}>
    <div className="mb-1.5 font-medium phone:text-app-touch">{title}</div>
    <div className="grid grid-cols-2 gap-x-5 gap-y-3 phone:grid-cols-1">
      <div className="min-w-0" data-side="now">
        <div className="mb-1 text-app-mut text-app-sm">{t("set.p.pNow")}</div>
        {now}
      </div>
      <div className="min-w-0" data-side="next">
        <div className="mb-1 text-app-mut text-app-sm">{t("set.p.pNext")}</div>
        {next}
      </div>
    </div>
  </div>
);

function Ready({ r, p }: { r: RepoNow; p: ProposedNow }) {
  const [draft, setDraft] = useState(() => draftOf(p));
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const set = (change: Partial<Draft>) => setDraft((d) => ({ ...d, ...change }));
  const setGate = (at: number, change: Partial<Draft["gates"][number]>) => set({ gates: draft.gates.map((g, i) => (i === at ? { ...g, ...change } : g)) });
  const gates = draft.gates.filter((g) => g.command.trim());
  // As kamar will read each, which gives a name to one that has none.
  const read = gates.map((g) => gateOf(specOf({ ...g, paths: splitPaths(g.paths) })));
  // A check there is stays when the proposal has it too, with the same command.
  const isLost = (g: RepoNow["gates"][number]) => !read.some((x) => x.name === g.name && x.command === g.command && x.paths.join() === g.paths.join());
  const lost = r.gates.filter(isLost);
  const accept = async () => {
    // A name with spaces would be read as part of the command.
    if (gates.some((g, i) => read[i].command !== g.command.trim() || (g.name.trim() && read[i].name !== g.name.trim()))) return refused(t("set.p.no.gate_name"), r.name);
    setBusy(true);
    if (!(await acceptProposal(r.source, { setup: draft.setup.trim(), verify: draft.verify.trim(), gates: read.map((g) => g.spec) }, r.name))) setBusy(false);
  };
  const written = (label: string, value: string, change: (text: string) => void, mono: boolean) =>
    editing ? (
      <Typed label={label} lines={3} set={change} value={value} />
    ) : value ? (
      <div className={mono ? code : "whitespace-pre-wrap wrap-anywhere text-app-sm"}>{value}</div>
    ) : (
      <None />
    );
  return (
    <section aria-label={t("suggest.tag")} className="mb-6 rounded-app-card border border-app-line bg-app-soft px-4 pt-3.5 pb-4" data-note="proposal" data-row="proposal">
      <h3 className={h3}>{t("suggest.title", { repo: r.name })}</h3>
      {p.notes && (
        <div className="mb-2.5 wrap-anywhere text-app-mut text-app-sm phone:text-app">
          <Markdown className="text-[length:inherit]" text={p.notes} />
        </div>
      )}
      <Both
        name="setup"
        next={written(t("set.p.setup"), draft.setup, (setup) => set({ setup }), true)}
        now={r.setup ? <div className={code}>{r.setup}</div> : <None />}
        title={t("set.p.setup")}
      />
      <Both
        name="verify"
        next={written(t("set.p.verify"), draft.verify, (verify) => set({ verify }), false)}
        now={r.verify ? <div className="whitespace-pre-wrap wrap-anywhere text-app-sm">{r.verify}</div> : <None />}
        title={t("set.p.verify")}
      />
      <Both
        name="gates"
        next={
          editing ? (
            <div className="flex flex-col gap-3">
              {draft.gates.map((g, i) => (
                <div className="grid grid-cols-[1fr_auto] gap-1.5" data-draft-gate="" key={i}>
                  <Typed label={t("set.p.gateName")} placeholder={t("set.p.gateName")} set={(name) => setGate(i, { name })} value={g.name} />
                  <button
                    aria-label={t("common.remove") + " " + g.name}
                    className={cn(iconButton, "phone:size-app-touch", focus)}
                    data-deed="drop-gate"
                    onClick={() => set({ gates: draft.gates.filter((_, x) => x !== i) })}
                    type="button"
                  >
                    <Trash2 />
                  </button>
                  <div className="col-span-full grid gap-1.5">
                    <Typed label={t("set.p.gateCommand")} placeholder={t("set.p.gateCommand")} set={(command) => setGate(i, { command })} value={g.command} />
                    <Typed label={t("set.p.gatePaths")} placeholder={t("set.p.gatePaths")} set={(paths) => setGate(i, { paths })} value={g.paths} />
                  </div>
                </div>
              ))}
              <button
                className={cn(plainButton, "w-fit phone:w-full", focus)}
                data-deed="more-gates"
                onClick={() => set({ gates: [...draft.gates, { name: "", command: "", paths: "" }] })}
                type="button"
              >
                {t("set.p.pMore")}
              </button>
            </div>
          ) : gates.length ? (
            <ul className="flex flex-col gap-2">
              {gates.map((g, i) => (
                <li key={i}>
                  <span className="font-medium">{g.name || read[i].name}</span>
                  {g.paths && <span className="text-app-mut text-app-sm"> · {t("set.p.in", { paths: g.paths })}</span>}
                  <div className={code}>{g.command}</div>
                  {g.why && <div className="wrap-anywhere text-app-mut text-app-sm">{g.why}</div>}
                </li>
              ))}
            </ul>
          ) : (
            <None />
          )
        }
        now={
          r.gates.length ? (
            <ul className="flex flex-col gap-2">
              {r.gates.map((g) => (
                <li data-lost={isLost(g) ? g.name : undefined} key={g.spec}>
                  <span className="font-medium">{g.name}</span>
                  {isLost(g) && <span className="text-app-amber text-app-sm"> · {t("set.p.pLost")}</span>}
                  {!!g.paths.length && <span className="text-app-mut text-app-sm"> · {t("set.p.in", { paths: g.paths.join(", ") })}</span>}
                  <div className={code}>{g.command}</div>
                </li>
              ))}
            </ul>
          ) : (
            <None />
          )
        }
        title={t("set.p.gates")}
      />
      <p className="border-app-line border-t pt-3 pb-3 wrap-anywhere text-app-fg2 text-app-sm phone:text-app" data-replaces="">
        {t("set.p.pReplaces")} {lost.length ? <span className="text-app-amber">{t("set.p.pLoses", { names: lost.map((g) => g.name).join(", ") })}</span> : t("set.p.pLosesNone")}
      </p>
      <div className="flex flex-wrap gap-2 phone:[&>button]:flex-[1_0_auto]">
        <button className={cn(mainButton, focus)} data-deed="accept" disabled={busy} onClick={() => void accept()} type="button">
          {t("suggest.accept")}
        </button>
        <button className={cn(plainButton, focus)} data-deed="edit-proposal" disabled={busy} onClick={() => setEditing(!editing)} type="button">
          {t(editing ? "set.p.pSee" : "set.p.pEdit")}
        </button>
        <button className={cn(plainButton, focus)} data-deed="dismiss" disabled={busy} onClick={() => void dismissProposal(r.source, r.name)} type="button">
          {t("suggest.dismiss")}
        </button>
      </div>
    </section>
  );
}
