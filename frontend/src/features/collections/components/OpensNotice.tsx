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
  return (
    <p
      role="alert"
      className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm"
    >
      <Users aria-hidden className="mt-0.5 h-4 w-4 shrink-0" />
      <span>
        {opens.everybody
          ? t('collections.opens.everybody')
          : t('collections.opens.people', { count: opens.people })}
      </span>
    </p>
  );
}
