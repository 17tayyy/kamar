import { ago, short } from "../format";

// Ago is how long ago something happened, in words, and in a few characters on a phone where a list is narrow.
export function Ago({ at, className = "" }: { at?: string; className?: string }) {
  return (
    <span className={"date " + className} title={at ? new Date(at).toLocaleString() : undefined}>
      <span className="ago-long">{ago(at)}</span>
      <span className="ago-short">{short(at)}</span>
    </span>
  );
}
