import { deriveMap } from '@/features/widgets/lib/spec-map';
import type { SqlWidgetSpec } from '@/features/widgets/types';
import type { WrittenSql } from '../api';
import type { ExploreQuestion } from '../types';

/** The most that a card can have. */
export const MAX_SQL_PARAMS = 20;

/** The analysis that asks in SQL what the question asked, drawn the same way. */
export function sqlFromQuestion(written: WrittenSql, { viz }: ExploreQuestion): SqlWidgetSpec {
  const groups = written.columns.filter(({ key }) => key.startsWith('d')).map(({ key }) => key);
  const numbers = written.columns.filter(({ key }) => !key.startsWith('d')).map(({ key }) => key);
  const type = viz === 'pivot' ? 'table' : viz;
  const map = deriveMap(
    type,
    { labelCol: groups[0] ?? null, groupCols: groups.slice(1), valueCols: numbers },
    Object.fromEntries(written.columns.map(({ key, label }) => [key, label])),
  );
  return {
    sql: written.sql,
    params: written.params.map((param) => ({ ...param, kind: 'search' })),
    columns: written.columns.map((column) => ({ name: column.key, type: column.type })),
    display: { type, style: {} },
    ...(map ? { map } : {}),
  };
}
