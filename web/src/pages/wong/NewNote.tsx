import { useState } from "react";
import { Topbar } from "../../components/Topbar";
import { toast } from "../../components/Toast";
import { t } from "../../i18n";
import { navigate, query } from "../../router";
import { kindName, kinds, noteOp, notePath, shelfName, type Library } from "./shared";

// NewNote writes a note by hand on a shelf, with the fields every note of the brain has.
export function NewNote({ lib }: { lib?: Library }) {
  const shelves = [...new Set(["me", ...(lib?.notes || []).map((n) => n.shelf)])];
  const [shelf, setShelf] = useState(query("shelf") || "me");
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [kind, setKind] = useState<string>("reference");
  const [tags, setTags] = useState("");
  const [body, setBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [newShelf, setNewShelf] = useState(false);

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      const out = await noteOp<{ path: string }>("new", {
        shelf,
        name,
        description,
        kind,
        tags: tags.split(",").map((x) => x.trim()).filter(Boolean),
        body,
      });
      toast(t("wong.created"), { sub: name });
      navigate(notePath(out.path), true);
    } catch (err) {
      toast((err as Error).message, { kind: "error" });
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: "/memory", label: "Wong" }, t("wong.new")]} back="/memory" />
      <div className="scroll">
        <form className="wong-page wong-new" onSubmit={create}>
          <h1 className="memory-title">{t("wong.new")}</h1>
          <p className="memory-lead">{t("wong.newDesc")}</p>
          <label className="field">
            <span className="label">{t("wong.shelf")}</span>
            {newShelf ? (
              <input className="input" value={shelf} onChange={(e) => setShelf(e.target.value.toLowerCase())} placeholder="acme" autoFocus />
            ) : (
              <select
                className="input"
                value={shelf}
                onChange={(e) => {
                  if (e.target.value === "\u0000") {
                    setNewShelf(true);
                    setShelf("");
                  } else setShelf(e.target.value);
                }}
              >
                {shelves.map((s) => (
                  <option key={s} value={s}>
                    {shelfName(s)}
                  </option>
                ))}
                <option value={"\u0000"}>{t("wong.otherProject")}</option>
              </select>
            )}
          </label>
          <label className="field">
            <span className="label">{t("wong.col.name")}</span>
            <input className="input" required value={name} onChange={(e) => setName(e.target.value)} placeholder="move-billing-to-stripe" />
          </label>
          <label className="field">
            <span className="label">{t("wong.description")}</span>
            <input className="input" required value={description} onChange={(e) => setDescription(e.target.value)} placeholder={t("wong.descriptionHint")} />
          </label>
          <div className="wong-new-row">
            <label className="field">
              <span className="label">{t("wong.kind")}</span>
              <select className="input" value={kind} onChange={(e) => setKind(e.target.value)}>
                {kinds.map((k) => (
                  <option key={k} value={k}>
                    {kindName(k)}
                  </option>
                ))}
              </select>
            </label>
            <label className="field">
              <span className="label">{t("wong.tags")}</span>
              <input className="input" list="wong-new-tags" value={tags} onChange={(e) => setTags(e.target.value)} placeholder="deploy, billing" />
              <datalist id="wong-new-tags">
                {(lib?.tags || []).map((x) => (
                  <option key={x.tag} value={x.tag} />
                ))}
              </datalist>
            </label>
          </div>
          <label className="field">
            <span className="label">{t("wong.body")}</span>
            <textarea className="input mono" rows={12} value={body} onChange={(e) => setBody(e.target.value)} placeholder={t("wong.bodyHint")} />
          </label>
          <div className="wong-new-foot">
            <button type="button" className="btn quiet" onClick={() => history.back()}>
              {t("common.cancel")}
            </button>
            <button className="btn primary" disabled={busy || !name.trim() || !description.trim() || !shelf}>
              {t("wong.create")}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
