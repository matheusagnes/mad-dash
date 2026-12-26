import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { ApiError } from '@/lib/http';
import type { LineageRef } from '../types';

/**
 * A part of a model that widgets use, and that goes away or gives other numbers. The server
 * decides which ones, for saving and for going back alike. A `dataset` is what all of it reads.
 */
export interface BrokenRef {
  kind: 'field' | 'metric' | 'segment' | 'dataset';
  name: string;
  change: 'removed' | 'changed';
  usedBy: LineageRef[];
  /** How many widgets use it that the person may not know of. */
  hidden: number;
}

/** What the server answers when it wants to be told "anyway". */
export function brokenRefsOf(error: unknown): BrokenRef[] | null {
  return error instanceof ApiError && error.code === 'version.breaks'
    ? (error.details?.consequences as BrokenRef[])
    : null;
}

export function BrokenRefs({ broken }: { broken: BrokenRef[] }) {
  const { t } = useTranslation('lineage');
  return (
    <ul className="flex max-h-64 flex-col gap-2 overflow-y-auto text-sm">
      {broken.map(({ kind, name, change, usedBy, hidden }) => (
        <li key={`${kind}:${name}`} className="rounded-md border border-border p-2">
          <p className="font-medium text-foreground">
            {t(`saveGuard.${kind}`, { name })}
            {change === 'changed' && ` — ${t('saveGuard.changed')}`}
          </p>
          <p className="text-xs text-muted-foreground">
            {usedBy.map((widget, index) => (
              <span key={widget.id}>
                {index > 0 && ', '}
                {widget.href ? (
                  <Link to={widget.href} className="hover:underline">
                    {widget.name}
                  </Link>
                ) : (
                  widget.name
                )}
              </span>
            ))}
            {hidden > 0 && (
              <span>
                {usedBy.length > 0 && ', '}
                {t('saveGuard.hidden', { count: hidden })}
              </span>
            )}
          </p>
        </li>
      ))}
    </ul>
  );
}
