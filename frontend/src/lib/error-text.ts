import { useTranslation } from 'react-i18next';
import { ApiError, errorKey } from './http';

/** What went wrong, in the language of the reader. */
export function useErrorText(): (error: unknown) => string {
  const { t } = useTranslation('errors');
  return (error) =>
    error instanceof ApiError
      ? t(errorKey(error), { defaultValue: error.message })
      : t('http.unexpected');
}
