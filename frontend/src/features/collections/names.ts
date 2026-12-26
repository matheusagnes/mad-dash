import type { TFunction } from 'i18next';
import type { Collection } from './types';

/** The folder of a person has no name of its own. */
export function nameOf(
  { name, person }: Pick<Collection, 'name' | 'person'>,
  t: TFunction<'common'>,
): string {
  if (!person) return name;
  return person.you ? t('collections.mine') : t('collections.of', { name: person.name });
}
