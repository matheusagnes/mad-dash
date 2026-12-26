import type { TFunction } from 'i18next';
import { ApiError, errorKey } from '@/lib/http';
import type { PlanNotice } from './api';

/** Why something of this page failed, in words. */
export function problemOf(error: unknown, t: TFunction): string {
  if (!(error instanceof ApiError)) return t('errors:http.unexpected');
  const reason = error.details?.reason;
  if (typeof reason === 'string') {
    const known = t(`contentCode:reasons.${reason}`, { defaultValue: '' });
    if (known !== '') return known;
  }
  const field = error.details?.field;
  if (error.code === 'repository.invalid' && typeof field === 'string') {
    return t(`contentCode:invalid.${field}`, { defaultValue: error.message });
  }
  return t(`errors:${errorKey(error)}`, { defaultValue: error.message });
}

/** What is wrong in one file. Only the server knows the details of a rare one, in English. */
export function noticeText(notice: PlanNotice, t: TFunction): string {
  const { reason = notice.code, field = '', value = '' } = notice.details ?? {};
  return t([`contentCode:reasons.${reason}`, `contentCode:reasons.${notice.code}`], {
    field,
    value,
    defaultValue: notice.message,
  });
}
