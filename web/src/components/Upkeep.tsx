import { Clock3, RefreshCw, TriangleAlert, Wrench } from "lucide-react";
import { useState } from "react";
import { api, changed, useData, type Settings as SettingsData, type Upkeep, type UpkeepNote } from "../api";
import { ago } from "../format";
import { t } from "../i18n";
import { link } from "../router";
import { toast } from "./Toast";

function memoryLink(n: UpkeepNote) {
  const shelf = n.shelf === "me" ? "me" : n.shelf;
  return "/memory?shelf=" + encodeURIComponent(shelf) + "&note=" + encodeURIComponent(n.path);
}

// skippedText says in the user's language what the check could not look at, when it knows how.
function skippedText(s: string): string {
  if (s.startsWith("Linear issues:")) return t("upkeep.noLinear");
  const m = /^projects\/([^:]+): no repository/.exec(s);
  if (m) return t("upkeep.noRepo", { shelf: m[1] });
  return s;
}

// findingText says what the check found in the user's language, for the findings it knows; the rest as it wrote them.
export function findingText(m: string): string {
  let x: RegExpExecArray | null;
  if (m === "links to a note that does not exist") return t("upkeep.m.link");
  if (m === "not found in the project's repos") return t("upkeep.m.notFound");
  if (m === "not found in Linear") return t("upkeep.m.noIssue");
  if (m.startsWith("commit is on no remote branch")) return t("upkeep.m.unpushed");
  if ((x = /^deleted or moved in (\S+) on (\S+), after the note was last updated on (\S+)$/.exec(m))) return t("upkeep.m.deleted", { commit: x[1], when: x[2], asOf: x[3] });
  if ((x = /^(.+) since (\S+), but the note says "(.*)"$/.exec(m))) return t("upkeep.m.closedSays", { state: x[1], when: x[2], word: x[3] });
  if ((x = /^(.+) on (\d{4}-\d\d-\d\d), after the note was last updated on (\S+)$/.exec(m))) return t("upkeep.m.closedAfter", { state: x[1], when: x[2], asOf: x[3] });
  if ((x = /^a spelling of the tag (\S+), which (\d+) notes use: use that one$/.exec(m))) return t("upkeep.m.tag", { tag: x[1], n: x[2] });
  if ((x = /^the note does not parse: (.*)$/.exec(m))) return t("upkeep.m.parse", { why: x[1] });
  if ((x = /^a task of kamar's said this note confused it(?:: (.*))?$/.exec(m))) return x[1] ? t("upkeep.m.confusedWhy", { why: x[1] }) : t("upkeep.m.confused");
  return m;
}

function fixLine(n: UpkeepNote): string | undefined {
  if (n.waiting) return t("upkeep.waiting");
  const f = n.fix;
  if (!f) return undefined;
  switch (f.outcome) {
    case "proposed":
      return t("upkeep.proposed", { when: ago(f.at) });
    case "holds":
      return t("upkeep.holds", { when: ago(f.at) });
    case "unclear":
      return t("upkeep.unclear", { why: f.why || "" });
    case "failed":
      return t("upkeep.failed", { why: f.why || "" });
  }
}

// useFix has an agent look at one note now.
export function useFix() {
  const [fixing, setFixing] = useState<string>();
  async function fix(n: UpkeepNote) {
    setFixing(n.path);
    try {
      const out = await api<{ proposal?: string; fix?: UpkeepNote["fix"] }>("/brain/fix", { path: n.path });
      changed();
      const f = out.fix;
      if (f?.outcome === "proposed") toast(t("upkeep.sentFix"), { sub: n.name });
      else if (f?.outcome === "holds") toast(t("upkeep.sentHolds"), { sub: n.name });
      else if (f) toast(f.outcome === "unclear" ? t("upkeep.unclear", { why: f.why || "" }) : t("upkeep.failed", { why: f.why || "" }), { sub: n.name, kind: "info" });
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setFixing(undefined);
    }
  }
  return { fixing, fix };
}

function Findings({ n }: { n: UpkeepNote }) {
  return (
    <ul className="upkeep-findings">
      {n.findings.map((f, i) => (
        <li key={i}>
          <span className="mono">{f.ref}</span> {f.deploy ? t("upkeep.deploy") : findingText(f.message)}
        </li>
      ))}
    </ul>
  );
}

function canFix(n: UpkeepNote) {
  return !n.waiting && n.findings.some((f) => !f.deploy);
}

// UpkeepPanel is what kamar found when it last checked the brain, what came of the fixes, and how it keeps the brain.
export function UpkeepPanel() {
  const { data: u } = useData<Upkeep>("/brain/upkeep");
  const { data: s } = useData<SettingsData>("/settings");
  const [checking, setChecking] = useState(false);
  const { fixing, fix } = useFix();
  const [perDay, setPerDay] = useState<string>();
  const [indexKB, setIndexKB] = useState<string>();
  const [mostRead, setMostRead] = useState<string>();

  async function check() {
    setChecking(true);
    try {
      await api("/brain/check", {});
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    } finally {
      setChecking(false);
    }
  }
  async function save(brain: SettingsData["brain"]) {
    try {
      await api("/settings", { brain });
      changed();
    } catch (e) {
      toast((e as Error).message, { kind: "error" });
    }
  }
  if (!u) return null;
  const brain = s?.brain;
  return (
    <section className="upkeep">
      <div className="section-head">
        {t("upkeep.title")} <span className="n">{u.items.length || ""}</span>
        <span className="right faint upkeep-when">
          {u.at ? t("upkeep.checked", { when: ago(u.at) }) : t("upkeep.never")}
          <button className="btn quiet" disabled={checking} onClick={check}>
            <RefreshCw size={13} className={checking ? "spin" : ""} /> {checking ? t("upkeep.checking") : t("upkeep.check")}
          </button>
        </span>
      </div>
      <p className="upkeep-lead faint">{u.off ? t("upkeep.off") : t("upkeep.lead")}</p>
      <div className="boxed">
        {u.items.length === 0 ? (
          <div className="calm faint">{t("upkeep.calm")}</div>
        ) : (
          u.items.map((n) => (
            <div className="upkeep-note" key={n.path}>
              {n.stale ? <TriangleAlert size={14} color="var(--orange)" /> : <Clock3 size={14} color="var(--yellow)" />}
              <div className="lines">
                <a className="title" {...link(memoryLink(n))}>
                  {n.name} <span className="faint">· {n.shelf === "me" ? t("memory.me") : n.shelf}</span>
                </a>
                <Findings n={n} />
                {fixLine(n) && <div className={"upkeep-fix" + (n.waiting ? " waiting" : "")}>{n.waiting ? <a {...link("/")}>{fixLine(n)}</a> : fixLine(n)}</div>}
              </div>
              {canFix(n) && (
                <button className="btn quiet" disabled={!!fixing} onClick={() => fix(n)}>
                  <Wrench size={13} /> {fixing === n.path ? t("upkeep.fixing") : t("upkeep.fix")}
                </button>
              )}
            </div>
          ))
        )}
      </div>
      {brain && (
        <div className="upkeep-foot faint">
          <label className="inline">
            <input type="checkbox" className="check" checked={brain.on} onChange={(e) => save({ ...brain, on: e.target.checked })} /> {t("upkeep.on")}
          </label>
          {brain.on && (
            <label className="inline">
              <input
                className="input upkeep-per-day"
                type="number"
                min={1}
                max={50}
                value={perDay ?? String(brain.fixes_per_day)}
                onChange={(e) => setPerDay(e.target.value)}
                onBlur={() => {
                  const n = Math.min(Math.max(parseInt(perDay ?? "", 10) || brain.fixes_per_day, 1), 50);
                  setPerDay(undefined);
                  if (n !== brain.fixes_per_day) save({ ...brain, fixes_per_day: n });
                }}
              />
              {t("upkeep.perDay")} · {t("upkeep.left", { n: String(u.fixes_left) })}
            </label>
          )}
          <label className="inline" title={t("upkeep.indexKBTitle")}>
            <input
              className="input upkeep-per-day"
              type="number"
              min={2}
              max={24}
              value={indexKB ?? String(brain.index_kb)}
              onChange={(e) => setIndexKB(e.target.value)}
              onBlur={() => {
                const n = Math.min(Math.max(parseInt(indexKB ?? "", 10) || brain.index_kb, 2), 24);
                setIndexKB(undefined);
                if (n !== brain.index_kb) save({ ...brain, index_kb: n });
              }}
            />
            {t("upkeep.indexKB")}
          </label>
          <label className="inline" title={t("upkeep.mostReadTitle")}>
            <input
              className="input upkeep-per-day"
              type="number"
              min={1}
              max={100}
              value={mostRead ?? String(brain.most_read)}
              onChange={(e) => setMostRead(e.target.value)}
              onBlur={() => {
                const n = Math.min(Math.max(parseInt(mostRead ?? "", 10) || brain.most_read, 1), 100);
                setMostRead(undefined);
                if (n !== brain.most_read) save({ ...brain, most_read: n });
              }}
            />
            {t("upkeep.mostRead")}
          </label>
        </div>
      )}
      {u.skipped && u.skipped.length > 0 && (
        <p className="upkeep-skipped faint">
          {t("upkeep.skipped")}: {u.skipped.map(skippedText).join(" · ")}
        </p>
      )}
    </section>
  );
}

// NoteFindings is what kamar found in one note, at the top of the note, with a way to have it fixed.
export function NoteFindings({ path }: { path: string }) {
  const { data: u } = useData<Upkeep>("/brain/upkeep");
  const { fixing, fix } = useFix();
  const n = u?.items.find((x) => x.path === path);
  if (!n) return null;
  return (
    <div className="note-findings">
      <div className="label">
        {n.stale ? <TriangleAlert size={13} color="var(--orange)" /> : <Clock3 size={13} color="var(--yellow)" />} {t("upkeep.here")}
      </div>
      <Findings n={n} />
      {fixLine(n) && <div className="upkeep-fix">{fixLine(n)}</div>}
      {canFix(n) && (
        <button className="btn quiet" disabled={!!fixing} onClick={() => fix(n)}>
          <Wrench size={13} /> {fixing ? t("upkeep.fixing") : t("upkeep.fix")}
        </button>
      )}
    </div>
  );
}

// useFlagged are the notes the last check found something in, stale or to review, by path.
export function useFlagged(): Map<string, boolean> {
  const { data: u } = useData<Upkeep>("/brain/upkeep");
  return new Map((u?.items || []).map((n) => [n.path, n.stale]));
}
