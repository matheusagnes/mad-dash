import type { TFunction } from 'i18next';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import type { PlanNotice } from './api';

/** Why something of this page failed, in words. */
export function problemOf(error: unknown, t: TFunction): string {
  if (!(error instanceof ApiError)) return errorText(error);
  const reason = error.details?.reason;
  if (typeof reason === 'string') {
    const known = t(`contentCode:reasons.${reason}`, { defaultValue: '' });
    if (known !== '') return known;
  }
  const field = error.details?.field;
  if (error.code === 'repository.invalid' && typeof field === 'string') {
    return t(`contentCode:invalid.${field}`, { defaultValue: errorText(error) });
  }
  return errorText(error);
}

/** What is wrong in one file. The words of the server about a rare one are for who writes it. */
export function noticeText(notice: PlanNotice, t: TFunction): string {
  const { reason = notice.code, field = '', value = '', file = '' } = notice.details ?? {};
  return t([`contentCode:reasons.${reason}`, `contentCode:reasons.${notice.code}`], {
    field,
    value,
    file,
    defaultValue: t('contentCode:reasons.other', { message: notice.message }),
  });
}
