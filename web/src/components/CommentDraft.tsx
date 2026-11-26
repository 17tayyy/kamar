import { ArrowUpRight, Trash2 } from "lucide-react";
import { useState } from "react";
import { api, changed, useData } from "../api";
import { short } from "../format";
import { t } from "../i18n";
import { toast } from "./Toast";

// Drafts are the comments the user drafted on someone else's pull requests, kept by kamar by pull request
// (owner/name#number) and published on GitHub only when the user says so.
export type Drafts = Record<string, { body: string; at: string }>;

export function useDrafts() {
  return useData<Drafts>("/drafts");
}

function pullPath(pull: string): string {
  return "/pulls/" + pull.replace("#", "/");
}

// keepDraft keeps a pull request's draft on kamar's server, and drops it when body is empty.
export async function keepDraft(pull: string, body: string) {
  await api(pullPath(pull) + "/draft", { body });
  changed();
}

// CommentDraft is a pull request's draft, wherever it shows: what it says, and Publish, which asks for the changes
// on GitHub, or Discard. onPublished hears of it once published.
export function CommentDraft({ pull, draft, title, onPublished }: { pull: string; draft: { body: string; at: string }; title?: string; onPublished?: () => void }) {
  const [busy, setBusy] = useState(false);
  const act = async (publish: boolean) => {
    setBusy(true);
    try {
      if (publish) await api(pullPath(pull) + "/act", { action: "request_changes", body: draft.body });
      await keepDraft(pull, "");
      toast(publish ? t("inboxReview.published") : t("inboxReview.discarded"), { sub: pull });
      if (publish) onPublished?.();
    } catch (e) {
      toast((e as Error).message, { kind: "error", sub: pull });
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="rv-draft">
      <div className="rv-draft-head">
        <b>{t("inboxReview.draft")}</b> <span className="faint mono">#{pull.split("#")[1]}</span>
        {title && <span className="faint"> {title}</span>}
        <span className="faint"> · {short(draft.at)}</span>
      </div>
      <p className="rv-draft-text">{draft.body}</p>
      <p className="faint">{t("inboxReview.draftNote")}</p>
      <div className="rv-draft-buttons">
        <button className="btn" disabled={busy} onClick={() => act(true)}>
          <ArrowUpRight size={14} /> {t("inboxReview.publish")}
        </button>
        <button className="btn quiet" disabled={busy} onClick={() => act(false)}>
          <Trash2 size={14} /> {t("inboxReview.discard")}
        </button>
      </div>
    </div>
  );
}
