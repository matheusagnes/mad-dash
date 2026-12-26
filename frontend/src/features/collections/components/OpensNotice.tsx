import { Users } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import type { Opening } from '../types';

/** Who else would see something where it goes, when the server asks for a yes. */
export function openingOf(error: unknown): Opening | null {
  return error instanceof ApiError && error.code === 'access.opens'
    ? (error.details as unknown as Opening)
    : null;
}

export function OpensNotice({ opens }: { opens: Opening }) {
  const { t } = useTranslation('common');
  const sources = [
    ...new Set((opens.shared ?? []).map(({ dataSource }) => dataSource.name).filter(Boolean)),
  ];
  const says = [
    opens.everybody
      ? t('collections.opens.everybody')
      : opens.people > 0 && t('collections.opens.people', { count: opens.people }),
    ...(opens.customers ?? []).map(({ name, people }) =>
      name
        ? t('collections.opens.customer', { count: people, name })
        : t('collections.opens.customers', { count: people }),
    ),
    sources.length > 0
      ? t('collections.opens.shared', { sources: sources.join(', ') })
      : opens.shared && t('collections.opens.sharedUnknown'),
  ].filter((text): text is string => typeof text === 'string');

  return (
    <div
      role="alert"
      className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm"
    >
      <Users aria-hidden className="mt-0.5 h-4 w-4 shrink-0" />
      <div className="space-y-1">
        {says.map((text) => (
          <p key={text}>{text}</p>
        ))}
      </div>
    </div>
  );
}
