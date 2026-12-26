import { useTranslation } from 'react-i18next';
import { ApiError, errorKey } from '@/lib/http';

/** What to tell of an error, in the words of the studio. */
export function useMessage() {
  const { t } = useTranslation('exports');
  return (error: unknown) =>
    error instanceof ApiError
      ? t(`errors:${errorKey(error)}`, { ...error.details, defaultValue: t('failed') })
      : t('failed');
}
