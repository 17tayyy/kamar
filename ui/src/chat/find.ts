// messageHash is the part of a conversation's address that points at the event seq of it.
export const messageHash = (seq: number) => "#m" + seq;

// seqOf reads the event an address points at, 0 when none.
export function seqOf(hash: string): number {
  return Number(/^#m(\d+)$/.exec(hash)?.[1] || 0);
}

// findMessage is the message of the thread that has the event seq: one of the user's, or the turn of Claude's it is in.
export function findMessage(thread: ParentNode | null | undefined, seq: number): HTMLElement | null {
  if (!thread || !seq) return null;
  const said = thread.querySelector<HTMLElement>(`[data-seq="${seq}"]`);
  if (said) return said;
  for (const turn of thread.querySelectorAll<HTMLElement>("[data-seq-to]")) {
    if (Number(turn.dataset.seqFrom) <= seq && seq <= Number(turn.dataset.seqTo)) return turn;
  }
  return null;
}
