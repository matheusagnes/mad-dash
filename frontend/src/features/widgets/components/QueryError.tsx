import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';

/**
 * Why a query gave no result, for who is writing it. Below our words come the ones of the
 * database, with the column or the line that it did not take. The server decides who gets
 * them, as they can hold values.
 */
export function QueryError({ error, className = '' }: { error: unknown; className?: string }) {
  const { t } = useTranslation('errors');
  const { hint, driverMessage } = (error instanceof ApiError && error.details) || {};
  const reason = typeof hint === 'string' ? t(`hints.${hint}`, { defaultValue: '' }) : '';
  return (
    <div
      role="alert"
      className={`rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm ${className}`}
    >
      <p className="font-medium text-destructive">{errorText(error)}</p>
      {reason && <p className="mt-1 text-xs text-muted-foreground">{reason}</p>}
      {typeof driverMessage === 'string' && (
        <p className="mt-1 whitespace-pre-wrap break-words font-mono text-xs text-muted-foreground">
          {driverMessage}
        </p>
      )}
    </div>
  );
}
