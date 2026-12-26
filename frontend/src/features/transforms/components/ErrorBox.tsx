import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';

/** What went wrong, in the words of the person. What a choice has wrong comes from the server. */
export function useProblem() {
  const { t } = useTranslation('errors');
  return (error: unknown) => {
    if (!(error instanceof ApiError)) return t('http.unexpected');
    const { reason, label } = error.details ?? {};
    if (error.code === 'transform.invalid') {
      return t(`transform.reasons.${String(reason)}`, { defaultValue: t('transform.invalid') });
    }
    return t(error.code, { label, defaultValue: t('http.unexpected') });
  };
}

export function ErrorBox({ error, retry }: { error: unknown; retry?: () => unknown }) {
  const { t } = useTranslation('common');
  const problem = useProblem();
  return (
    <div className="flex flex-col items-start gap-3 rounded-lg border border-border p-4">
      <p role="alert" className="text-sm font-medium text-destructive">
        {problem(error)}
      </p>
      {retry && (
        <Button variant="outline" size="sm" onClick={() => void retry()}>
          {t('retry')}
        </Button>
      )}
    </div>
  );
}
