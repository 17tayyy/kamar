import type { Attached } from "../api";
import { t } from "../i18n";
import { navigate } from "../router";
import { Orbit } from "./Orbit";
import { usePageContext } from "./QuickAsk";

// AskStrange opens a new conversation with Strange about what the user is looking at, attached already.
export function AskStrange({ items }: { items: Attached[] }) {
  usePageContext(items);
  return (
    <button className="btn" onClick={() => navigate("/strange/new?ctx=" + encodeURIComponent(JSON.stringify(items)))}>
      <Orbit size={14} /> <span className="desktop-only">{t("strange.ask")}</span>
    </button>
  );
}
