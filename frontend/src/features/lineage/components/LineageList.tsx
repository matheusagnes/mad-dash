import { createElement } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { iconFor, LAYER_CLASSES, typeLabelKey } from '../lib/visuals';
import { RowToggle, useRowName, type LineageViewProps } from './LineageMap';

/**
 * What is on the map, as lists: for a screen reader, for the keyboard and for a phone. With an
 * object chosen it has only the ones on its path.
 */
export function LineageList({ view, chosen, onChoose, onToggle }: LineageViewProps) {
  const { t } = useTranslation('lineage');
  const nameOf = useRowName();
  return (
    <div className="flex flex-col gap-5">
      {view.columns.map(({ layer, rows }) => {
        const shown = view.lit ? rows.filter((row) => view.lit!.has(row.id)) : rows;
        if (shown.length === 0) return null;
        return (
          <section key={layer} aria-labelledby={`lineage-${layer}`}>
            <h3
              id={`lineage-${layer}`}
              className={cn('mb-2 text-sm font-semibold', LAYER_CLASSES[layer])}
            >
              {t(`layers.${layer}`)}
            </h3>
            <ul className="divide-y divide-border rounded-md border border-border bg-card">
              {shown.map((row) => {
                const name = nameOf(row);
                return (
                  <li
                    key={row.id}
                    className="flex min-h-11 items-stretch"
                    style={{ paddingLeft: row.depth * 20 }}
                  >
                    <RowToggle row={row} name={name} onToggle={onToggle} />
                    <button
                      type="button"
                      disabled={row.node === null}
                      aria-pressed={row.id === chosen}
                      onClick={() => onChoose(row.id === chosen ? null : row.id)}
                      className={cn(
                        'flex min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring enabled:hover:bg-accent',
                        row.id === chosen && 'bg-accent font-medium',
                      )}
                    >
                      {createElement(iconFor(row.node?.type ?? 'widget'), {
                        'aria-hidden': true,
                        className: 'h-4 w-4 shrink-0 text-muted-foreground',
                      })}
                      <span className="min-w-0 break-words">{name}</span>
                      {row.node && (
                        <span className="ml-auto shrink-0 text-xs text-muted-foreground">
                          {t(typeLabelKey(row.node.type))}
                        </span>
                      )}
                    </button>
                  </li>
                );
              })}
            </ul>
          </section>
        );
      })}
    </div>
  );
}
