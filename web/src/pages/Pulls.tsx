import { useState } from "react";
import { useData, type PullLine } from "../api";
import { BriefLabel, Label, PullIcon } from "../components/Status";
import { Topbar } from "../components/Topbar";
import { ago } from "../format";
import { t, tn } from "../i18n";
import { link, navigate, query } from "../router";

const tabs = ["open", "merged", "closed", "all"] as const;

function Row({ p }: { p: PullLine }) {
  return (
    <a className="row tall" {...link("/pulls/" + p.pull.replace("#", "/"))}>
      <span style={{ marginTop: 1 }}>
        <PullIcon state={p.state} size={14} />
      </span>
      <span className="id">#{p.pull.split("#")[1]}</span>
      <div className="lines">
        <div className="title">{p.title}</div>
        <div className="sub">{p.brief?.summary || t("pull.by", { author: p.author })}</div>
      </div>
      <div className="end">
        {p.brief?.high_risks?.length ? <Label color="red">{tn("pulls.highRisks", p.brief.high_risks.length)}</Label> : null}
        {p.overlaps_with?.length ? <Label color="orange">{t("pulls.overlaps", { list: p.overlaps_with.join(", #") })}</Label> : null}
        <BriefLabel status={p.brief_status} />
        <span className="label desktop-only">{p.author}</span>
        <span className="date">{ago(p.merged || p.created)}</span>
      </div>
    </a>
  );
}

export function Pulls() {
  const [state, setState] = useState<(typeof tabs)[number]>((query("state") as any) || "open");
  const { data, error } = useData<PullLine[]>("/pulls?limit=200&state=" + state);
  const repos = Array.from(new Set((data || []).map((p) => p.pull.split("#")[0])));
  return (
    <>
      <Topbar crumbs={[t("nav.pulls")]}>
        <div className="seg">
          {tabs.map((s) => (
            <button
              key={s}
              className={s === state ? "on" : ""}
              onClick={() => {
                setState(s);
                navigate("/pulls?state=" + s, true);
              }}
            >
              {t(("pulls." + s) as any)}
            </button>
          ))}
        </div>
      </Topbar>
      <div className="scroll">
        {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
        {data?.length === 0 && (
          <div className="blank">
            <b>{t("pulls.none")}</b>
            <span>{t("pulls.noneHint")}</span>
          </div>
        )}
        {repos.map((r) => {
          const in_ = (data || []).filter((p) => p.pull.startsWith(r + "#"));
          return (
            <div key={r}>
              <div className="group">
                {r} <span className="n">{in_.length}</span>
              </div>
              {in_.map((p) => (
                <Row key={p.pull} p={p} />
              ))}
            </div>
          );
        })}
      </div>
    </>
  );
}
