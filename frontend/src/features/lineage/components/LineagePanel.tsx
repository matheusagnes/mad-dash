import { Network, TriangleAlert } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Badge } from '@/shared/ui/badge';
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { groupForImpact, reachable } from '../lib/graph';
import { useLineageGraph } from '../queries';
import type { LineageNode } from '../types';
import { LineageNodeGroup } from './LineageNodeList';

/**
 * "Uso e dependências" — the panel every dataset, connection and dashboard
 * detail screen mounts.
 *
 * ONE request answers both halves: the graph endpoint returns the whole
 * neighbourhood and the two directions are separated here by walking the
 * edges. Downstream ("usado por") comes first because that is the question
 * that stops someone breaking something.
 *
 * Self-contained on purpose — the pages that show it only import this
 * component, so the panel can grow without any of them changing.
 */
export function LineagePanel({
  node,
  className,
  enabled = true,
  isOnMap = false,
}: {
  /** Graph node id, e.g. `dataset:01J…`. */
  node: string;
  className?: string;
  enabled?: boolean;
  /** It is beside the map, and needs no link to it. */
  isOnMap?: boolean;
}) {
  const { t } = useTranslation('lineage');
  const query = useLineageGraph(node, 'both', enabled);

  const split = useMemo(() => {
    const graph = query.data;
    if (!graph) return null;

    const byId = new Map(graph.nodes.map((entry) => [entry.id, entry]));
    const pick = (ids: Set<string>) =>
      [...ids]
        .map((id) => byId.get(id))
        .filter((entry): entry is LineageNode => entry !== undefined);

    return {
      downstream: groupForImpact(pick(reachable(graph, node, 'downstream'))),
      // Upstream keeps tables and fields: "depende de" is exactly that list.
      upstream: groupForImpact(pick(reachable(graph, node, 'upstream')), { structural: true }),
      inferred: graph.edges.some((edge) => edge.confidence === 'inferred'),
      truncated: graph.truncated,
      total: graph.counts.downstream,
    };
  }, [query.data, node]);

  return (
    <Card className={className} data-testid="lineage-panel">
      <CardHeader className="flex-row items-center justify-between gap-2 space-y-0 p-4">
        <CardTitle className="flex items-center gap-2 text-base">
          <Network aria-hidden className="h-4 w-4 text-muted-foreground" />
          {t('panel.title')}
        </CardTitle>
        {!isOnMap && (
          <Link
            to={`/linhagem?node=${encodeURIComponent(node)}`}
            className="text-xs font-medium text-primary hover:underline"
          >
            {t('panel.openGraph')}
          </Link>
        )}
      </CardHeader>

      <CardContent className="flex flex-col gap-4 p-4 pt-0">
        {query.isPending && (
          <div className="flex flex-col gap-2" aria-hidden>
            <Skeleton className="h-9" />
            <Skeleton className="h-9" />
          </div>
        )}

        {query.isError && (
          <p role="alert" className="text-sm text-destructive">
            {t('panel.error')}
          </p>
        )}

        {split && (
          <>
            <section className="flex flex-col gap-2">
              <h4 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                {t('panel.downstream')}
              </h4>
              {split.downstream.length === 0 ? (
                <EmptyState
                  className="px-4 py-6"
                  title={t('panel.emptyDownstream')}
                  description={t('panel.emptyDownstreamHint')}
                />
              ) : (
                split.downstream.map((group) => (
                  <LineageNodeGroup key={group.type} type={group.type} items={group.items} />
                ))
              )}
            </section>

            {split.upstream.length > 0 && (
              <section className="flex flex-col gap-2">
                <h4 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                  {t('panel.upstream')}
                </h4>
                {split.upstream.map((group) => (
                  <LineageNodeGroup
                    key={group.type}
                    type={group.type}
                    items={group.items}
                    defaultOpen={false}
                  />
                ))}
              </section>
            )}

            {split.inferred && (
              <p className="flex items-start gap-2 text-xs text-muted-foreground">
                <TriangleAlert aria-hidden className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                {t('inferredNote')}
              </p>
            )}

            {split.truncated && (
              <Badge variant="outline" className="w-fit gap-1 text-amber-600 dark:text-amber-400">
                <TriangleAlert aria-hidden className="h-3 w-3" />
                {t('truncated')}
              </Badge>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
