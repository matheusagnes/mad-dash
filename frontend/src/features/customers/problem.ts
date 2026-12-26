import type { TFunction } from 'i18next';
import { problemOf as brandProblem } from '@/features/brand/problem';
import { brokenRule } from './api';

/** Why the server refused something about a customer, in the words of the person. */
export function problemOf(error: unknown, t: TFunction): string {
  if (brokenRule(error, 'name')) return t('customers:refused.name');
  if (brokenRule(error, 'code')) return t('customers:codeTaken');
  for (const field of ['email', 'userIds', 'chosen']) {
    const rule = brokenRule(error, field);
    if (rule) {
      return t(`customers:refused.${field}.${rule}`, {
        defaultValue: t('errors:validation.failed'),
      });
    }
  }
  return brandProblem(error, t);
}
