import i18n from 'i18next';
import { ApiError, errorKey } from './http';

/**
 * What to tell a person about an error, in their language. The message of the server is in
 * English, for who writes programs: it never goes to the screen.
 */
export function errorText(error: unknown, fallback?: string): string {
  const known =
    error instanceof ApiError
      ? i18n.t(`errors:${errorKey(error)}`, { ...error.details, defaultValue: '' })
      : '';
  return known || fallback || i18n.t('errors:http.unexpected');
}
