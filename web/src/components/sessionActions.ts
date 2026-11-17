import { api, changed, type ConversationLine } from "../api";
import { t } from "../i18n";
import { navigate } from "../router";
import { later, toast } from "./Toast";

// toTask makes a task in the backlog from what the user asked in a session.
export async function sessionToTask(c: ConversationLine) {
  try {
    const out = await api<{ id: string }>(`/sessions/${c.id}/task`, {});
    changed();
    toast(t("sessions.madeTask"), { open: () => navigate("/tasks/" + out.id) });
  } catch (e) {
    toast((e as Error).message, { kind: "error" });
  }
}

// discardSession removes a session's worktree and branch, after a moment the user can take it back in.
export function discardSession(c: ConversationLine, current?: string) {
  later(t("sessions.discarding"), async () => {
    await api(`/sessions/${c.id}/discard`, {});
    changed();
    if (current === c.id) navigate("/sessions", true);
  });
}
