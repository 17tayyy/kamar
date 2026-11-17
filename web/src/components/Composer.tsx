import { ArrowUp } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { t } from "../i18n";

// Composer is where the user writes to a task's agent: a box that grows with the text, sent with Enter, and what they
// were writing kept under storeKey until they send it.
export function Composer({
  onSend,
  storeKey,
  autoFocus = true,
  placeholder,
}: {
  onSend: (text: string) => void;
  storeKey?: string;
  autoFocus?: boolean;
  placeholder?: string;
}) {
  const [text, setText] = useState(() => {
    if (!storeKey) return "";
    try {
      return localStorage.getItem("kamar:draft:" + storeKey) || "";
    } catch {
      return "";
    }
  });
  useEffect(() => {
    if (!storeKey) return;
    try {
      if (text) localStorage.setItem("kamar:draft:" + storeKey, text);
      else localStorage.removeItem("kamar:draft:" + storeKey);
    } catch {
      /* the draft just does not stay */
    }
  }, [text, storeKey]);
  const ref = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = Math.min(el.scrollHeight, 220) + "px";
  }, [text]);
  useEffect(() => {
    if (autoFocus) ref.current?.focus();
  }, [autoFocus]);

  function send() {
    if (!text.trim()) return;
    onSend(text.trim());
    setText("");
  }
  return (
    <div className="composer">
      <div className="composer-box">
        <textarea
          ref={ref}
          rows={1}
          value={text}
          enterKeyHint="send"
          placeholder={placeholder}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault();
              send();
            }
          }}
        />
        <div className="composer-foot">
          <span className="desktop-only hint">{t("composer.keys")}</span>
          <button className="send" disabled={!text.trim()} onClick={send} aria-label={t("composer.send")}>
            <ArrowUp size={15} />
          </button>
        </div>
      </div>
    </div>
  );
}
