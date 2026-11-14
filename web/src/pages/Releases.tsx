import { Rocket } from "lucide-react";
import { useData, type Release } from "../api";
import { Topbar } from "../components/Topbar";
import { at } from "../format";
import { t } from "../i18n";
import { link } from "../router";

export function Releases() {
  const { data, error } = useData<Release[]>("/releases?limit=50");
  return (
    <>
      <Topbar crumbs={[t("nav.releases")]} />
      <div className="scroll">
        {error && <div className="error" style={{ margin: 14 }}>{t("common.error", { why: error })}</div>}
        {data?.length === 0 && (
          <div className="blank">
            <Rocket size={22} />
            <b>{t("releases.empty")}</b>
            <span>{t("releases.none")}</span>
          </div>
        )}
        {data?.map((r) => (
          <div key={r.repo + r.name}>
            <div className="group">
              <Rocket size={14} color="var(--purple)" />
              <span className="mono" style={{ fontSize: 12.5 }}>
                {r.name}
              </span>
              <span className="n">{r.repo}</span>
              <span className="right">{at(r.at)}</span>
            </div>
            {r.pulls.length === 0 && <div className="empty-row">{t("releases.noPulls")}</div>}
            {r.pulls.map((p) => (
              <a className="row tall" key={p.number} {...link(`/pulls/${r.repo}/${p.number}`)}>
                <span className="id" style={{ marginTop: 1 }}>
                  #{p.number}
                </span>
                <div className="lines">
                  <div className="title">{p.title}</div>
                  {(p.why || p.summary) && <div className="sub" style={{ whiteSpace: "normal" }}>{p.why || p.summary}</div>}
                </div>
                <div className="end">
                  <span className="label desktop-only">{p.author}</span>
                </div>
              </a>
            ))}
          </div>
        ))}
      </div>
    </>
  );
}
