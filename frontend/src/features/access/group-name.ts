import i18n from '@/app/i18n';

/** The two groups of a customer have a name of the server, that nobody chose. */
export function groupName(group: { name: string; part?: 'team' | 'people' }): string {
  if (!group.part) return group.name;
  return i18n.t(`customers:part.${group.part}`, {
    name: group.name.replace(/ · (team|people)$/, ''),
    interpolation: { escapeValue: false },
  });
}
