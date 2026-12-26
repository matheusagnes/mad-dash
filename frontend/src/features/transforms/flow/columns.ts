/** What each block gives, as far as it can be told without asking the lake. */
import { adhocFieldType } from '@/features/explore/lib/catalog';
import type { SchemaTable } from '@/features/datasources/types';
import { find, same, type Block, type Flow, type Value } from './flow';

export interface Known {
  name: string;
  /** Empty when it is not known. */
  type: string;
}

export type Tables = Pick<SchemaTable, 'name' | 'columns'>[];

const typeOf = (columns: Known[] | null, name: string) =>
  columns?.find((column) => same(column.name, name))?.type ?? '';

/** The columns of a block, or null when only the lake knows, as with SQL that nobody ran yet. */
export function columnsOf(
  flow: Flow,
  id: string,
  tables: Tables,
  seen: (id: string) => Known[] | null = () => null,
): Known[] | null {
  const path = new Set<string>();
  const of = (at: string | undefined): Known[] | null => {
    const block = at === undefined ? undefined : find(flow, at);
    if (!block || path.has(block.id.toLowerCase())) return null;
    path.add(block.id.toLowerCase());
    const columns = given(block);
    path.delete(block.id.toLowerCase());
    return columns;
  };
  const given = (block: Block): Known[] | null => {
    if (block.kind === 'table') {
      const table = tables.find(({ name }) => same(name, block.id));
      return table?.columns.map(({ name, type }) => ({ name, type: adhocFieldType(type) })) ?? null;
    }
    if (block.kind === 'sql') return seen(block.id);
    const before = of(block.from[0]);
    const chosen = (from: Known[] | null) =>
      (block.columns ?? []).map(({ name, as }) => ({ name: as, type: typeOf(from, name) }));
    switch (block.kind) {
      case 'filter':
        return before;
      case 'columns':
        return chosen(before);
      case 'calculate':
        return (
          before && [
            ...before,
            ...(block.calculations ?? []).map(({ as }) => ({ name: as, type: '' })),
          ]
        );
      case 'join':
        return before && [...before, ...chosen(of(block.from[1]))];
      case 'group':
        return [
          ...(block.by ?? []).map(({ column, unit, as }) => ({
            name: as,
            type: unit ? 'date' : typeOf(before, column),
          })),
          ...(block.summaries ?? []).map(({ function: how, column, as }) => ({
            name: as,
            type: how === 'min' || how === 'max' ? typeOf(before, column ?? '') : 'number',
          })),
        ];
    }
  };
  return of(id);
}

/** A value as the query writes it: the lake reads a text as a number or a date where it needs one. */
export function valueOf(text: string, type: string): Value {
  if (type === 'number' && /^-?\d+(\.\d+)?$/.test(text)) return { type: 'number', text };
  if (type === 'boolean' && (text === 'true' || text === 'false')) return { type: 'boolean', text };
  return { type: 'text', text };
}
