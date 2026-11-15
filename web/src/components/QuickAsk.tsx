import { X } from "lucide-react";
import { useEffect, useState } from "react";
import { api, useData, type Attached, type ConversationLine } from "../api";
import { t } from "../i18n";
import { currentProject } from "../project";
import { navigate } from "../router";
import { Composer } from "./Composer";
import { StrangeMark } from "./Orbit";

type Me = { strange?: { model: string; effort: string } };

// The page the user is on says what it is about, such as a pull request, so that asking Strange from anywhere starts
// with it attached.
let pageItems: Attached[] = [];

export function usePageContext(items: Attached[]) {
  const key = JSON.stringify(items);
  useEffect(() => {
    pageItems = JSON.parse(key);
    return () => {
      pageItems = [];
    };
  }, [key]);
}

// startConversation opens a conversation with Strange with a first message and what it is about, and goes to it.
export async function startConversation(text: string, attached: Attached[], model = { model: "", effort: "" }) {
  const c = await api<ConversationLine>("/conversations", {
    text,
    model: model.model,
    effort: model.effort,
    context: attached.map((a) => ({ kind: a.kind, ref: a.ref })),
    project: currentProject(),
  });
  navigate("/strange/" + c.id);
}

// QuickAsk asks Strange from anywhere, Ctrl+J, with what the page is about attached.
export function QuickAsk({ onClose }: { onClose: () => void }) {
  const { data: me } = useData<Me>("/me");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const [model, setModel] = useState({ model: "", effort: "" });
  const [initial] = useState(() => pageItems);
  async function send(text: string, attached: Attached[]) {
    setBusy(true);
    try {
      await startConversation(text, attached, model);
      onClose();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()} onKeyDown={(e) => e.key === "Escape" && !busy && onClose()}>
      <div className="dialog quick-ask" role="dialog" aria-label={t("strange.ask")}>
        <div className="dialog-head">
          <StrangeMark size={18} state={busy ? "thinking" : "idle"} />
          <span style={{ color: "var(--text)" }}>{t("strange.ask")}</span>
          <button className="icon-btn close" onClick={onClose} aria-label={t("common.close")}>
            <X size={15} />
          </button>
        </div>
        <Composer
          busy={busy}
          onSend={send}
          initial={initial}
          below
          className="in-dialog"
          model={model.model}
          effort={model.effort}
          fallback={me?.strange?.model}
          onModel={(m, e) => setModel({ model: m, effort: e })}
        />
        {error && (
          <div style={{ padding: "0 16px 14px" }}>
            <div className="error">{error}</div>
          </div>
        )}
      </div>
    </div>
  );
}
