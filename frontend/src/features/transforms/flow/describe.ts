/** Each block in a sentence, which the drawing, the list and the reader of a screen say alike. */
import type { TFunction } from 'i18next';
import { Braces, Calculator, Combine, Filter, Sigma, Table2, TableProperties } from 'lucide-react';
import type { Block, Condition } from './flow';

export const ICONS = {
  table: Table2,
  filter: Filter,
  columns: TableProperties,
  calculate: Calculator,
  join: Combine,
  group: Sigma,
  sql: Braces,
};

type Say = TFunction<'transforms'>;

export function conditionText({ column, op, values, expression }: Condition, t: Say): string {
  if (expression !== undefined) return expression;
  const said = (values ?? [])
    .map(({ text }) => text)
    .join(op === 'between' ? ` ${t('flow.and')} ` : ', ');
  return [column || '…', t(`flow.ops.${op ?? '='}`), said].filter(Boolean).join(' ');
}

const list = (names: (string | undefined)[]) => names.map((name) => name || '…').join(', ');

export function sentence(block: Block, t: Say): string {
  if (block.says !== undefined) return block.says;
  switch (block.kind) {
    case 'table':
      return t('flow.says.table');
    case 'filter':
      return t('flow.says.filter', {
        what: (block.conditions ?? [])
          .map((condition) => conditionText(condition, t))
          .join(` ${t(block.any ? 'flow.or' : 'flow.and')} `),
      });
    case 'columns':
      return t('flow.says.columns', { what: list((block.columns ?? []).map(({ as }) => as)) });
    case 'calculate':
      return t('flow.says.calculate', {
        what: list((block.calculations ?? []).map(({ as }) => as)),
      });
    case 'join':
      return t(`flow.says.${block.join === 'inner' ? 'inner' : 'left'}`, {
        what: block.from[1] || '…',
        by: list(
          (block.on ?? []).map(({ left, right }) =>
            left === right ? left : `${left || '…'} = ${right || '…'}`,
          ),
        ),
      });
    case 'group':
      return (block.by ?? []).length === 0
        ? t('flow.says.total', { what: list((block.summaries ?? []).map(({ as }) => as)) })
        : t('flow.says.group', {
            by: list((block.by ?? []).map(({ as }) => as)),
            what: list((block.summaries ?? []).map(({ as }) => as)),
          });
    case 'sql':
      return t('flow.says.sql', { what: list(block.from) });
  }
}
