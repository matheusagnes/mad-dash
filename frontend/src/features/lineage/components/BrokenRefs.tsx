import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { LineageRef } from '../types';

/** A part of a model that something uses and that goes away, or a segment of other rows. */
export interface BrokenRef {
  kind: 'field' | 'metric' | 'segment';
  name: string;
  change: 'removed' | 'changed';
  usedBy: LineageRef[];
}

export function BrokenRefs({ broken }: { broken: BrokenRef[] }) {
  const { t } = useTranslation('lineage');
  return (
    <ul className="flex max-h-64 flex-col gap-2 overflow-y-auto text-sm">
      {broken.map(({ kind, name, change, usedBy }) => (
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
          </p>
        </li>
      ))}
    </ul>
  );
}
