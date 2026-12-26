import { useTranslation } from 'react-i18next';
import type { ReactNode } from 'react';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';

/** What went wrong, in the words of the person. What is wrong with a choice comes from the server. */
export function useProblem() {
  const { t } = useTranslation('errors');
  return (error: unknown) => {
    if (!(error instanceof ApiError)) return t('http.unexpected');
    const field = error.details?.field;
    if (error.code === 'lake.invalid') {
      return t(`lake.fields.${String(field)}`, { defaultValue: t('lake.invalid') });
    }
    return t(error.code, { defaultValue: t('http.unexpected') });
  };
}

export function ErrorBox({
  error,
  retry,
  children,
}: {
  error: unknown;
  retry?: () => unknown;
  children?: ReactNode;
}) {
  const { t } = useTranslation('common');
  const problem = useProblem();
  return (
    <div className="flex flex-col items-start gap-3 rounded-lg border border-border p-4">
      <p role="alert" className="text-sm font-medium text-destructive">
        {problem(error)}
      </p>
      {(retry || children) && (
        <div className="flex flex-wrap gap-2">
          {retry && (
            <Button variant="outline" size="sm" onClick={() => void retry()}>
              {t('retry')}
            </Button>
          )}
          {children}
        </div>
      )}
    </div>
  );
}
