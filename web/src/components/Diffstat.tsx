// Diffstat says how big a change is: lines added and removed, and five blocks on a log scale, split by both.
export function Diffstat({ add, del, bar = true }: { add: number; del: number; bar?: boolean }) {
  const total = add + del;
  const filled = total === 0 ? 0 : Math.max(1, Math.min(5, Math.round(Math.log10(total) * 1.67)));
  const adds = total === 0 ? 0 : Math.round((filled * add) / total);
  return (
    <span className="diffstat" title={`+${add} −${del}`}>
      <span className="add">+{add}</span>
      <span className="del">−{del}</span>
      {bar && (
        <span className="bar">
          {Array.from({ length: 5 }, (_, i) => (
            <i key={i} className={i < adds ? "a" : i < filled ? "d" : ""} />
          ))}
        </span>
      )}
    </span>
  );
}
