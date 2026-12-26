import { useDeferredValue, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PHONE, useMediaQuery } from '@/lib/use-media-query';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { around, nest, seen } from '../lib/fold';
import type { LineageEdge, LineageNode } from '../types';
import { LineageList } from './LineageList';
import { LineageMap } from './LineageMap';

/** The whole workspace, from the data to who receives it: a map, or the same as lists. */
export function LineageGraphView({
  nodes,
  edges,
  term = '',
  chosen,
  onChoose,
}: {
  nodes: LineageNode[];
  edges: LineageEdge[];
  term?: string;
  /** The object whose path is shown. */
  chosen: string | null;
  onChoose: (id: string | null) => void;
}) {
  const { t } = useTranslation('lineage');
  const isPhone = useMediaQuery(PHONE);
  const [picked, setPicked] = useState<'map' | 'list' | null>(null);
  const as = picked ?? (isPhone ? 'list' : 'map');
  // What the person opened or closed. The rest is closed, except around the chosen object.
  const [changed, setChanged] = useState<Map<string, boolean>>(new Map());
  const wanted = useDeferredValue(term.trim());

  const lineage = useMemo(() => nest(nodes, edges), [nodes, edges]);
  const open = useMemo(() => {
    const all = new Set(chosen === null ? [] : around(lineage, chosen));
    for (const [id, isOpen] of changed) {
      if (isOpen) all.add(id);
      else all.delete(id);
    }
    return all;
  }, [lineage, chosen, changed]);
  const view = useMemo(
    () => seen(lineage, { open, term: wanted, chosen }),
    [lineage, open, wanted, chosen],
  );

  const toggle = (id: string) => setChanged((all) => new Map(all).set(id, !open.has(id)));
  const choose = (id: string | null) => {
    // An object that somebody closed opens again when what is inside of it is chosen.
    if (id !== null)
      setChanged((all) => {
        const next = new Map(all);
        for (const holder of around(lineage, id)) next.delete(holder);
        return next;
      });
    onChoose(id);
  };
  const View = as === 'map' ? LineageMap : LineageList;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <div
          role="group"
          aria-label={t('graph.as')}
          className="flex rounded-md border border-border p-0.5"
        >
          {(['map', 'list'] as const).map((one) => (
            <button
              key={one}
              type="button"
              aria-pressed={as === one}
              onClick={() => setPicked(one)}
              className={cn(
                'rounded px-3 py-1.5 text-xs font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                as === one
                  ? 'bg-accent text-accent-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {t(`graph.${one}`)}
            </button>
          ))}
        </div>
        {chosen !== null && (
          <Button variant="outline" size="sm" onClick={() => onChoose(null)}>
            {t('graph.showAll')}
          </Button>
        )}
        {open.size > 0 && chosen === null && (
          <Button variant="outline" size="sm" onClick={() => setChanged(new Map())}>
            {t('graph.closeAll')}
          </Button>
        )}
        {chosen === null && (
          <p className="text-xs text-muted-foreground">
            {t('graph.total', { count: nodes.length })}
          </p>
        )}
      </div>

      {view.columns.length === 0 ? (
        <p className="rounded-md border border-dashed border-border p-8 text-center text-sm text-muted-foreground">
          {t('graph.noMatches')}
        </p>
      ) : (
        <View view={view} chosen={chosen} onChoose={choose} onToggle={toggle} />
      )}
    </div>
  );
}
