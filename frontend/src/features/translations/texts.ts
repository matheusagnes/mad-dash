/** What there is to say in another language, and what comes from a spreadsheet. */
import { isTextItem, normalizeDoc } from '@/features/dashboards/lib/layout';
import type { Dashboard } from '@/features/dashboards/types';
import type { Translation } from './api';

/** The server takes no longer ones. */
export const LONGEST = 2000;

/** Everything that somebody wrote in a dashboard, once each, in the order of the screen. */
export function textsOf(
  dashboard: Pick<Dashboard, 'name' | 'layout' | 'filters'>,
  cards: Array<{ name: string }>,
): string[] {
  const { tabs, items } = normalizeDoc(dashboard.layout);
  const all = [
    dashboard.name,
    ...tabs.map(({ title }) => title),
    ...dashboard.filters.flatMap(({ label, options }) => [
      label,
      ...(options ?? []).map((option) => option.label),
    ]),
    ...cards.map(({ name }) => name),
    ...items.filter(isTextItem).flatMap(({ title, text }) => [title ?? '', text]),
  ];
  return [...new Set(all.map((text) => text.trim()))].filter(
    (text) => text !== '' && text.length <= LONGEST,
  );
}

/** Two columns that were copied from a spreadsheet: the text, and how it is said. */
export function pasted(text: string): Translation[] {
  return text
    .split(/\r?\n/)
    .map((line) => line.split('\t').map((cell) => cell.trim()))
    .filter(([source]) => source)
    .map(([source, said = '']) => ({ source, text: said }));
}

/** The rows with these over them. What has nothing written does not erase what was there. */
export function joined(rows: Translation[], more: Translation[]): Translation[] {
  const all = new Map(rows.map(({ source, text }) => [source, text]));
  for (const { source, text } of more) all.set(source, text || (all.get(source) ?? ''));
  return [...all].map(([source, text]) => ({ source, text }));
}
