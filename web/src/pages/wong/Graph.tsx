import { Search } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useData } from "../../api";
import { drawGraph, type Filter, type Graph, type GraphData, type LegendEntry } from "../../components/graph";
import { Skeleton } from "../../components/Skeleton";
import { Topbar } from "../../components/Topbar";
import { t } from "../../i18n";
import { navigate } from "../../router";
import { kindName, notePath, Select, shelfName } from "./shared";

function open(path: string, newTab: boolean) {
  if (newTab) window.open(notePath(path), "_blank", "noopener");
  else navigate(notePath(path));
}

const labels = () => ({ other: t("wong.g.other"), otherProjects: t("wong.g.otherProjects"), me: t("memory.me"), noKind: t("wong.g.noKind") });

// GraphPage is the brain as a graph: notes coloured by shelf, kind or tag, links between them, and the notes the last
// check found wrong ringed in red or yellow.
export function GraphPage() {
  const { data, error } = useData<GraphData>("/wong/graph");
  const canvas = useRef<HTMLCanvasElement>(null);
  const graph = useRef<Graph | null>(null);
  const [by, setBy] = useState<Filter>({ orphans: true, tags: false });
  const [color, setColor] = useState<"shelf" | "kind" | "tag">("shelf");
  const [legend, setLegend] = useState<LegendEntry[]>([]);
  const [count, setCount] = useState<[number, number]>([0, 0]);
  const [find, setFind] = useState("");
  const [, repaint] = useState(0);

  useEffect(() => {
    if (!data || !canvas.current) return;
    const g = drawGraph(canvas.current, data, { onOpen: open, onTag: (tag) => setBy((b) => ({ ...b, t: tag })), onRepaint: () => repaint((n) => n + 1) });
    graph.current = g;
    return () => g.destroy();
  }, [data]);
  useEffect(() => {
    const g = graph.current;
    if (!g) return;
    setCount(g.filter(by));
    g.find(find);
    setLegend(g.color(color, labels()));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [by, data]);
  useEffect(() => {
    if (graph.current) setLegend(graph.current.color(color, labels()));
  }, [color, data]);
  useEffect(() => {
    graph.current?.find(find);
  }, [find]);

  const shelves = [...new Set((data?.nodes || []).map((n) => n.s))];
  const kinds = [...new Set((data?.nodes || []).map((n) => n.k).filter(Boolean) as string[])].sort();
  const tags = [...new Set((data?.nodes || []).flatMap((n) => (n.t || []).map((x) => x.toLowerCase())))].sort();
  const target = color === "shelf" ? "s" : color === "kind" ? "k" : "t";

  return (
    <div className="memory-view">
      <Topbar crumbs={[{ to: "/memory", label: t("nav.memory") }, t("wong.graph")]} back="/memory" />
      <div className="wong-graph-bar">
        <label className="wong-graph-find">
          <Search size={13} className="faint" />
          <input
            type="search"
            placeholder={t("wong.g.find")}
            value={find}
            onChange={(e) => setFind(e.target.value)}
            onKeyDown={(e) => {
              if (e.key !== "Enter") return;
              const [first] = graph.current?.find(find) || [];
              if (first) graph.current?.center(first);
            }}
          />
        </label>
        <Select
          label={t("wong.shelves")}
          value={by.s || ""}
          onChange={(v) => setBy({ ...by, s: v })}
          options={[{ value: "", label: t("wong.g.allShelves") }, ...shelves.map((s) => ({ value: s, label: shelfName(s) }))]}
        />
        <Select
          label={t("wong.kind")}
          value={by.k || ""}
          onChange={(v) => setBy({ ...by, k: v })}
          options={[{ value: "", label: t("wong.allKinds") }, ...kinds.map((k) => ({ value: k, label: kindName(k) }))]}
        />
        {tags.length > 0 && (
          <Select
            label={t("wong.tag")}
            value={by.t || ""}
            onChange={(v) => setBy({ ...by, t: v })}
            options={[{ value: "", label: t("wong.allTags") }, ...tags.map((x) => ({ value: x, label: "#" + x }))]}
          />
        )}
        <Select
          label={t("wong.g.colorBy")}
          value={color}
          onChange={(v) => setColor(v as typeof color)}
          options={[
            { value: "shelf", label: t("wong.g.byShelf") },
            { value: "kind", label: t("wong.g.byKind") },
            ...(tags.length ? [{ value: "tag", label: t("wong.g.byTag") }] : []),
          ]}
        />
        <label className="wong-toggle">
          <input type="checkbox" className="check" checked={by.orphans} onChange={(e) => setBy({ ...by, orphans: e.target.checked })} /> {t("wong.g.orphans")}
        </label>
        {tags.length > 0 && (
          <label className="wong-toggle">
            <input type="checkbox" className="check" checked={by.tags} onChange={(e) => setBy({ ...by, tags: e.target.checked })} /> {t("wong.tags")}
          </label>
        )}
        <span className="wong-graph-count faint">{t("wong.g.count", { n: count[0], m: count[1] })}</span>
      </div>
      <div className="wong-legend">
        {legend.map((l) => {
          const active = l.value !== undefined && (by as unknown as Record<string, string>)[target] === l.value;
          return (
            <button
              key={l.label}
              disabled={l.value === undefined}
              aria-pressed={active}
              className={active ? "on" : ""}
              onClick={() => setBy({ ...by, [target]: active ? "" : l.value })}
            >
              <span className="swatch" style={{ background: l.color }} />
              {l.label}
            </button>
          );
        })}
      </div>
      <div className="wong-graph">
        {error && (
          <div className="error" style={{ margin: 16 }}>
            {t("common.error", { why: error })}
          </div>
        )}
        {!data && !error && <Skeleton rows={6} />}
        <canvas ref={canvas} tabIndex={0} role="img" aria-label={t("wong.g.aria", { n: data?.nodes.length || 0 })} />
      </div>
    </div>
  );
}

// LocalGraph is one note and the notes it links to or that link to it.
export function LocalGraph({ data, focus }: { data: GraphData; focus: string }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    if (!canvas.current) return;
    const g = drawGraph(canvas.current, data, { local: true, focus, onOpen: open });
    g.filter({ orphans: true, tags: false });
    return () => g.destroy();
  }, [data, focus]);
  return <canvas ref={canvas} className="wong-local-graph" role="img" aria-label={t("wong.localGraph")} />;
}
