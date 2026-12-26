import type { TFunction } from 'i18next';
import { ApiError } from '@/lib/http';
import type { ThemeProblem } from './api';

/** Why the server refused a file, a color or a name, in the words of the person. */
export function problemOf(error: unknown, t: TFunction): string {
  if (!(error instanceof ApiError)) return t('errors:http.unexpected');
  const details = error.details ?? {};
  if (typeof details.reason === 'string') {
    return t(`brand:files.refused.${details.reason}`, {
      defaultValue: t('brand:files.refused.broken'),
    });
  }
  if (Array.isArray(details.file)) return t('brand:files.refused.size');
  if (Array.isArray(details.name)) return t('brand:themes.nameTaken');
  if (Array.isArray(details.problems) && details.problems.length > 0) {
    return (details.problems as ThemeProblem[]).map((one) => tellProblem(one, t)).join(' ');
  }
  return t(`errors:${error.code}`, { defaultValue: t('errors:http.unexpected') });
}

export function tellProblem({ mode, what, on, ratio, needs }: ThemeProblem, t: TFunction): string {
  return t('brand:problem', {
    what: t(`brand:what.${what}`),
    on: t(`brand:on.${on}`),
    mode: t(`brand:mode.${mode}`),
    ratio,
    needs,
  });
}
