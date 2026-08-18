import { ChevronRight, Minus, Plus } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { edgePath, layout, matches, NODE_HEIGHT, NODE_WIDTH } from '../lib/graph';
import { LAYER_CLASSES } from '../lib/visuals';
import { LINEAGE_LAYERS, type LineageEdge, type LineageLayer, type LineageNode } from '../types';

const ZOOMS = [0.6, 0.8, 1, 1.25, 1.5];

/**
 * The whole workspace as one readable picture — hand-rolled SVG, no graph
 * library.
 *
 * Why not a library: the shape of this data is a FLOW with four known bands
 * (source → model → visual → distribution), and a layered layout of that is
 * ~40 lines of arithmetic (see lib/graph.ts). A force-directed engine would
 * add a dependency, animate on every refetch and still need the columns
 * pinned to be legible. The trade is deliberate — no pan-by-drag, no
 * clustering physics; scroll, zoom, collapse and search instead.
 *
 * Everything that makes it usable at scale is here: layers collapse to a
 * single chip, search dims what does not match, and only edges whose BOTH
 * ends are visible are drawn (a dangling line to a hidden node reads as a bug).
 */
export function LineageGraphView({
  nodes,
  edges,
  term = '',
  focus = null,
}: {
  nodes: LineageNode[];
  edges: LineageEdge[];
  /** Search term from the page's own input. */
  term?: string;
  /** Node id to highlight, e.g. the one the panel linked from. */
  focus?: string | null;
}) {
  const { t } = useTranslation('lineage');
  const navigate = useNavigate();
  const [collapsed, setCollapsed] = useState<LineageLayer[]>([]);
  const [zoom, setZoom] = useState(1);

  const visible = useMemo(
    () => nodes.filter((node) => !collapsed.includes(node.layer) && matches(node, term)),
    [nodes, collapsed, term],
  );

  const placement = useMemo(() => layout(visible), [visible]);

  const drawnEdges = useMemo(
    () =>
      edges
        .map((edge) => ({
          edge,
          from: placement.positions.get(edge.from),
          to: placement.positions.get(edge.to),
        }))
        .filter((entry) => entry.from !== undefined && entry.to !== undefined),
    [edges, placement],
  );

  const toggleLayer = (layer: LineageLayer) =>
    setCollapsed((current) =>
      current.includes(layer) ? current.filter((entry) => entry !== layer) : [...current, layer],
    );

  const counts = useMemo(() => {
    const totals = new Map<LineageLayer, number>();
    for (const node of nodes) totals.set(node.layer, (totals.get(node.layer) ?? 0) + 1);
    return totals;
  }, [nodes]);

  const zoomBy = (step: number) => {
    const index = ZOOMS.indexOf(zoom);
    setZoom(ZOOMS[Math.min(ZOOMS.length - 1, Math.max(0, index + step))]);
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        {LINEAGE_LAYERS.filter((layer) => (counts.get(layer) ?? 0) > 0).map((layer) => (
          <button
            key={layer}
            type="button"
            onClick={() => toggleLayer(layer)}
            aria-pressed={!collapsed.includes(layer)}
            className={cn(
              'inline-flex items-center gap-1.5 rounded-md border border-border px-2 py-1 text-xs font-medium',
              'transition-colors hover:bg-accent',
              collapsed.includes(layer) ? 'text-muted-foreground' : LAYER_CLASSES[layer],
            )}
          >
            <ChevronRight
              aria-hidden
              className={cn('h-3 w-3 transition-transform', !collapsed.includes(layer) && 'rotate-90')}
            />
            {t(`layers.${layer}`)}
            <span className="tabular-nums text-muted-foreground">{counts.get(layer)}</span>
          </button>
        ))}

        <span className="ml-auto flex items-center gap-1">
          <Button
            variant="outline"
            size="sm"
            aria-label={t('graph.zoomOut')}
            onClick={() => zoomBy(-1)}
            disabled={zoom === ZOOMS[0]}
          >
            <Minus aria-hidden className="h-3.5 w-3.5" />
          </Button>
          <Button
            variant="outline"
            size="sm"
            aria-label={t('graph.zoomIn')}
            onClick={() => zoomBy(1)}
            disabled={zoom === ZOOMS[ZOOMS.length - 1]}
          >
            <Plus aria-hidden className="h-3.5 w-3.5" />
          </Button>
        </span>
      </div>

      {visible.length === 0 ? (
        <p className="rounded-md border border-dashed border-border p-8 text-center text-sm text-muted-foreground">
          {t('graph.noMatches')}
        </p>
      ) : (
        <div className="overflow-auto rounded-lg border border-border bg-card p-2">
          <svg
            role="img"
            aria-label={t('graph.ariaLabel', { count: visible.length })}
            width={placement.width * zoom}
            height={placement.height * zoom}
            viewBox={`0 0 ${placement.width} ${placement.height}`}
          >
            <g>
              {drawnEdges.map(({ edge, from, to }) => (
                <path
                  key={`${edge.from}>${edge.to}>${edge.kind}>${edge.origin ?? '-'}`}
                  d={edgePath(from!, to!)}
                  fill="none"
                  className="stroke-border"
                  strokeWidth={1}
                  strokeDasharray={edge.confidence === 'inferred' ? '4 3' : undefined}
                />
              ))}
            </g>

            {placement.columns.flatMap((column) =>
              column.nodes.map(({ node, x, y }) => (
                <g
                  key={node.id}
                  role={node.href ? 'link' : 'presentation'}
                  tabIndex={node.href ? 0 : undefined}
                  aria-label={node.href ? node.name : undefined}
                  onClick={() => node.href && void navigate(node.href)}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter' && node.href) void navigate(node.href);
                  }}
                  className={cn(node.href && 'cursor-pointer')}
                >
                  <rect
                    x={x}
                    y={y}
                    width={NODE_WIDTH}
                    height={NODE_HEIGHT}
                    rx={6}
                    className={cn('fill-background stroke-border', node.id === focus && 'stroke-primary')}
                    strokeWidth={node.id === focus ? 2 : 1}
                  />
                  <text
                    x={x + 10}
                    y={y + NODE_HEIGHT / 2 + 4}
                    className="fill-foreground text-[11px]"
                  >
                    {node.name.length > 22 ? `${node.name.slice(0, 21)}…` : node.name}
                  </text>
                  <title>{`${t(`types.${node.type}_one`)} · ${node.name}`}</title>
                </g>
              )),
            )}
          </svg>
        </div>
      )}
    </div>
  );
}
