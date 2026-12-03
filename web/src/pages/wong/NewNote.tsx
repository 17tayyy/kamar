import { useState } from "react";
import { Select } from "../../components/Select";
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
  const [sources, setSources] = useState("");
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
        tags: tags
          .split(",")
          .map((x) => x.trim())
          .filter(Boolean),
        sources: sources
          .split(/[\n,]/)
          .map((x) => x.trim())
          .filter(Boolean),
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
      <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }, t("wong.new")]} back="/memory" />
      <div className="scroll">
        <form className="wong-page wong-new" onSubmit={create}>
          <h1 className="memory-title">{t("wong.new")}</h1>
          <p className="memory-lead">{t("wong.newDesc")}</p>
          <label className="field">
            <span className="label">{t("wong.shelf")}</span>
            {newShelf ? (
              <input className="input" value={shelf} onChange={(e) => setShelf(e.target.value.toLowerCase())} placeholder="acme" autoFocus />
            ) : (
              <Select
                className="input"
                value={shelf}
                label={t("wong.shelf")}
                onChange={(v) => {
                  if (v === "\u0000") {
                    setNewShelf(true);
                    setShelf("");
                  } else setShelf(v);
                }}
                options={[...shelves.map((x) => ({ value: x, label: shelfName(x) })), { value: "\u0000", label: t("wong.otherProject") }]}
              />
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
              <Select className="input" value={kind} onChange={setKind} label={t("wong.kind")} options={kinds.map((k) => ({ value: k, label: kindName(k) }))} />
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
            <span className="label">{t("wong.sources")}</span>
            <input className="input mono" value={sources} onChange={(e) => setSources(e.target.value)} placeholder={t("wong.sourcesHint")} />
          </label>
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
