import type { TFunction } from 'i18next';
import type { Problem, Rules, Snippet } from './api';

/** How long a text is for a network. The server counts it in the same way. */
export function lengthOf(text: string, unit: Rules['unit']): number {
  if (unit === 'utf16') return text.length;
  if (unit === 'bytes') return new TextEncoder().encode(text).length;
  let total = 0;
  for (const letter of text) {
    const code = letter.codePointAt(0) ?? 0;
    const isEmoji = code >= 0x1f000 || (code >= 0x2600 && code < 0x27c0);
    total += unit === 'emojis' && isEmoji ? new TextEncoder().encode(letter).length : 1;
  }
  return total;
}

const variable = /\{\{\s*([^{}\n]{1,60}?)\s*\}\}/g;

/** The words of a customer in the place of the variables, before the ones of the organization. */
export function filled(text: string, snippets: Snippet[], customer: string): string {
  const words = new Map<string, string>();
  for (const own of [false, true]) {
    for (const one of snippets) {
      const isOwn = one.customer !== null;
      if (one.kind !== 'variable' || isOwn !== own || (isOwn && one.customer?.ulid !== customer)) {
        continue;
      }
      words.set(one.name.toLowerCase(), one.text);
    }
  }
  return text
    .replace(variable, (found, name: string) => words.get(name.toLowerCase()) ?? found)
    .trim();
}

/** The snippets that go in a post of a customer. */
export const usable = (snippets: Snippet[], customer: string) =>
  snippets.filter((one) => one.customer === null || one.customer.ulid === customer);

export const megabytes = (bytes: number) => Math.round((bytes / 1024 / 1024) * 10) / 10;

/** What is wrong, in the words of the person. */
export function sayProblem({ code, limit, field, file }: Problem, t: TFunction): string {
  let shown: number | string | undefined;
  if (Array.isArray(limit)) shown = limit.join(' × ');
  else if (code === 'heavy') shown = megabytes(Number(limit));
  else if (code === 'narrow' || code === 'wide') shown = Math.round(Number(limit) * 100) / 100;
  else shown = limit;
  const text = t(`posts:problems.${code}`, {
    limit: shown,
    field: t(`posts:fields.${field}`, { defaultValue: field }),
    defaultValue: t('posts:problems.other'),
  });
  return file ? t('posts:problemOfFile', { number: file, text }) : text;
}

/** Why a post did not go out. The network has no words here, only codes. */
export const sayReason = (error: string, t: TFunction) =>
  t(`posts:reasons.${error}`, { defaultValue: t('posts:reasons.other') });
