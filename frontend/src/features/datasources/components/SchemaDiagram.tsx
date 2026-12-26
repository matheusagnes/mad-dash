import { KeyRound, Link2 } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { tableLabel } from '@/features/metadata/lib/labels';
import { useMetadataMap } from '@/features/metadata/queries';
import { ApiError, errorKey } from '@/lib/http';
import { cn } from '@/lib/cn';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { around, BOX_WIDTH, draw, HEADER, related, ROW } from '../lib/diagram';
import { useDatasourceSchema } from '../queries';

/** More than this is a knot, so only one table and the ones beside it are drawn. */
const MOST = 40;

/** The tables of a connection and how the database itself says that they relate. */
export function SchemaDiagram({ ulid }: { ulid: string }) {
  const { t } = useTranslation('connections');
  const { t: tErrors } = useTranslation('errors');
  const query = useDatasourceSchema(ulid);
  const metadata = useMetadataMap(ulid).data?.map;
  const [chosen, setChosen] = useState<string | null>(null);
  const [marked, setMarked] = useState<string | null>(null);

  const tables = useMemo(() => related(query.data?.schema.tables ?? []), [query.data]);
  const only = chosen ?? (tables.length > MOST ? tables[0].name : '');
  const diagram = useMemo(() => draw(only ? around(tables, only) : tables), [tables, only]);

  if (query.isError)
    return (
      <p role="alert" className="text-sm text-destructive">
        {query.error instanceof ApiError
          ? tErrors(errorKey(query.error), { defaultValue: tErrors('http.unexpected') })
          : tErrors('http.unexpected')}
      </p>
    );
  if (query.isPending) return <Skeleton className="h-80 w-full" />;
  if (tables.length === 0)
    return <EmptyState title={t('diagram.empty')} description={t('diagram.emptyHelp')} />;

  return (
    <section aria-label={t('diagram.title')} className="flex flex-col gap-3">
      <p className="max-w-3xl text-sm text-muted-foreground">{t('diagram.help')}</p>
      <label className="flex max-w-sm flex-col gap-1 text-sm font-medium">
        {t('diagram.around')}
        <select
          className="h-9 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          value={only}
          onChange={(event) => setChosen(event.target.value)}
        >
          {tables.length <= MOST && <option value="">{t('diagram.all')}</option>}
          {tables.map((table) => (
            <option key={table.name} value={table.name}>
              {tableLabel(metadata, table.name)}
            </option>
          ))}
        </select>
      </label>
      <div className="max-h-[70vh] overflow-auto rounded-lg border border-border bg-card">
        <div className="relative" style={{ width: diagram.width, height: diagram.height }}>
          <svg
            aria-hidden
            width={diagram.width}
            height={diagram.height}
            className="pointer-events-none absolute inset-0"
          >
            {diagram.lines.map((line) => {
              const on = marked !== null && (line.from === marked || line.to === marked);
              return (
                <path
                  key={line.key}
                  d={line.path}
                  fill="none"
                  strokeWidth={on ? 2 : 1.25}
                  className={on ? 'stroke-primary' : 'stroke-muted-foreground/50'}
                />
              );
            })}
          </svg>
          <ul>
            {diagram.boxes.map((box) => (
              <li
                key={box.table.name}
                className={cn(
                  'absolute overflow-hidden rounded-md border bg-background text-xs',
                  marked === box.table.name ? 'border-primary' : 'border-border',
                )}
                style={{ left: box.x, top: box.y, width: BOX_WIDTH, height: box.height }}
              >
                <button
                  type="button"
                  aria-pressed={marked === box.table.name}
                  title={box.table.name}
                  className="block w-full truncate border-b border-border bg-muted px-2 text-left font-semibold hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
                  style={{ height: HEADER }}
                  onClick={() => setMarked(marked === box.table.name ? null : box.table.name)}
                >
                  {tableLabel(metadata, box.table.name)}
                </button>
                <ul>
                  {box.rows.map((column) => (
                    <li
                      key={column.name}
                      className="flex items-center gap-1.5 px-2"
                      style={{ height: ROW }}
                    >
                      {column.isPrimary ? (
                        <KeyRound aria-hidden className="h-3 w-3 shrink-0 text-amber-500" />
                      ) : column.references ? (
                        <Link2 aria-hidden className="h-3 w-3 shrink-0 text-sky-500" />
                      ) : (
                        <span aria-hidden className="w-3 shrink-0" />
                      )}
                      <span className="truncate font-mono text-[11px]">{column.name}</span>
                      {column.references && (
                        <span className="sr-only">
                          {t('diagram.pointsTo', {
                            table: column.references.table,
                            column: column.references.column,
                          })}
                        </span>
                      )}
                    </li>
                  ))}
                  {box.hidden > 0 && (
                    <li
                      className="flex items-center px-2 pl-6 text-[11px] text-muted-foreground"
                      style={{ height: ROW }}
                    >
                      {t('diagram.more', { count: box.hidden })}
                    </li>
                  )}
                </ul>
              </li>
            ))}
          </ul>
        </div>
      </div>
    </section>
  );
}
