import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';

/** What went wrong, in the words of the person. */
export function useProblem() {
  const { t } = useTranslation('errors');
  return (error: unknown) => {
    if (!(error instanceof ApiError)) return t('http.unexpected');
    if (error.code === 'data_test.invalid') {
      return t(`data_test.reasons.${String(error.details?.reason)}`, {
        defaultValue: t('data_test.invalid'),
      });
    }
    if (error.details?.reason === 'row_scope_not_copied') return t('data_test.rules');
    return t(error.code, { defaultValue: t('http.unexpected') });
  };
}
