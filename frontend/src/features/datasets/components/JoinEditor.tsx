/**
 * Joins tab — editable join rows over the chosen tables plus one-click FK
 * suggestions ("orders.customer_id → customers.id") derived from schema
 * columns with isForeign + references pointing at another chosen table.
 * Changing a join's side resets its column conditions (columns belong to
 * the previous table). Connectivity itself is validated on save.
 *
 * CARDINALITY is the fan-out declaration: how many rows of the right table
 * exist per row of the left one. It is pre-selected from introspection (a
 * right-side match covering a primary key or a unique index means 'one') but
 * never stored without the user's confirmation — picking a value writes it,
 * and a join left undecided keeps the server's historical behaviour. A
 * to-many join over a table with no key is called out inline, because that is
 * exactly the shape whose sums would double count.
 */
import { AlertTriangle, Link2, Plus, Trash2, X } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { HelpHint } from '@/features/help/components/HelpHint';
import type { SchemaTable } from '@/features/datasources/types';
import { Button } from '@/shared/ui/button';
import { fanoutRisks, joinSuggestions, suggestCardinality } from '../lib/definition';
import { useModelStore } from '../model-store';
import {
  JOIN_CARDINALITIES,
  JOIN_TYPES,
  type DatasetJoin,
  type JoinCardinality,
  type JoinCondition,
} from '../types';
import { NativeSelect } from './NativeSelect';

interface JoinEditorProps {
  schemaTables: SchemaTable[] | undefined;
}

export function JoinEditor({ schemaTables }: JoinEditorProps) {
  const { t } = useTranslation('models');
  const definition = useModelStore((state) => state.definition);
  const addJoin = useModelStore((state) => state.addJoin);
  const updateJoin = useModelStore((state) => state.updateJoin);
  const removeJoin = useModelStore((state) => state.removeJoin);

  const columnsFor = (alias: string): string[] => {
    const table = definition.tables.find((entry) => entry.alias === alias);
    const schema = schemaTables?.find((entry) => entry.name === table?.name);
    return schema?.columns.map((column) => column.name) ?? [];
  };

  const suggestions = useMemo(
    () => (schemaTables ? joinSuggestions(definition, schemaTables) : []),
    [definition, schemaTables],
  );

  // Aliases a to-many join repeats that declare no key — the server refuses
  // to aggregate over these (semantic.fanout_key_missing).
  const risky = useMemo(() => fanoutRisks(definition), [definition]);

  if (definition.tables.length < 2) {
    return <p className="text-sm text-muted-foreground">{t('joins.needTables')}</p>;
  }

  const blankJoin = (): DatasetJoin => {
    const right = definition.tables.find((table) => table.alias !== definition.primary);
    return {
      left: definition.primary,
      right: right?.alias ?? definition.primary,
      type: 'left',
      on: [{ left: '', right: '' }],
    };
  };

  const setCondition = (joinIndex: number, index: number, patch: Partial<JoinCondition>) => {
    const join = definition.joins[joinIndex];
    if (!join) return;
    updateJoin(joinIndex, {
      on: join.on.map((row, i) => (i === index ? { ...row, ...patch } : row)),
    });
  };

  return (
    <div className="flex flex-col gap-4">
      {suggestions.length > 0 && (
        <section className="flex flex-col gap-2">
          <h3 className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
            {t('joins.suggestedTitle')}
          </h3>
          <div className="flex flex-wrap gap-2">
            {suggestions.map((sug) => (
              <button
                key={`${sug.leftAlias}.${sug.leftColumn}->${sug.rightAlias}.${sug.rightColumn}`}
                type="button"
                onClick={() => {
                  const on = [{ left: sug.leftColumn, right: sug.rightColumn }];
                  addJoin({
                    left: sug.leftAlias,
                    right: sug.rightAlias,
                    type: 'left',
                    // An FK suggestion points at the referenced key, so the
                    // introspected answer is almost always 'one' — shown
                    // pre-selected, and editable on the row.
                    cardinality: suggestCardinality(
                      { right: sug.rightAlias, on },
                      definition.tables,
                      schemaTables,
                    ),
                    on,
                  });
                }}
                className="inline-flex items-center gap-1.5 rounded-full border border-border px-3 py-1 text-xs text-foreground transition-colors hover:bg-accent hover:text-accent-foreground"
              >
                <Link2 aria-hidden className="h-3 w-3" />
                {`${sug.leftAlias}.${sug.leftColumn} → ${sug.rightAlias}.${sug.rightColumn}`}
              </button>
            ))}
          </div>
        </section>
      )}

      {definition.joins.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('joins.empty')}</p>
      )}

      {risky.length > 0 && (
        <div
          role="status"
          className="flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/5 p-3 text-sm"
        >
          <AlertTriangle aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-amber-600" />
          <div className="flex flex-col gap-1">
            <p className="font-medium text-foreground">{t('joins.fanoutTitle')}</p>
            <p className="text-xs text-muted-foreground">
              {t('joins.fanoutBody', { aliases: risky.join(', ') })}
            </p>
          </div>
        </div>
      )}

      <ul className="flex flex-col gap-3">
        {definition.joins.map((join, index) => (
          <li key={index} className="flex flex-col gap-3 rounded-lg border border-border p-4">
            <div className="flex flex-wrap items-end gap-2">
              <label className="flex flex-col gap-1 text-xs text-muted-foreground">
                {t('joins.leftTable')}
                <NativeSelect
                  value={join.left}
                  onChange={(event) =>
                    updateJoin(index, { left: event.target.value, on: [{ left: '', right: '' }] })
                  }
                >
                  {definition.tables.map((table) => (
                    <option key={table.alias} value={table.alias}>
                      {table.alias}
                    </option>
                  ))}
                </NativeSelect>
              </label>
              <label className="flex flex-col gap-1 text-xs text-muted-foreground">
                {t('joins.type')}
                <NativeSelect
                  value={join.type}
                  onChange={(event) =>
                    updateJoin(index, { type: event.target.value as DatasetJoin['type'] })
                  }
                >
                  {JOIN_TYPES.map((type) => (
                    <option key={type} value={type}>
                      {t(`joins.types.${type}`)}
                    </option>
                  ))}
                </NativeSelect>
              </label>
              {/* The help affordance sits BESIDE the label, never inside it:
                  a button nested in a <label> steals the click meant for the
                  field and pollutes the field's accessible name. The select
                  therefore names itself. */}
              <div className="flex flex-col gap-1 text-xs text-muted-foreground">
                <span className="flex items-center gap-1">
                  {t('joins.cardinality')}
                  {/* The one field whose wrong answer silently inflates every
                      number built on this model. */}
                  <HelpHint concept="fanoutCardinality" />
                </span>
                <NativeSelect
                  aria-label={t('joins.cardinality')}
                  value={join.cardinality ?? suggestCardinality(join, definition.tables, schemaTables)}
                  onChange={(event) =>
                    updateJoin(index, { cardinality: event.target.value as JoinCardinality })
                  }
                >
                  {JOIN_CARDINALITIES.map((cardinality) => (
                    <option key={cardinality} value={cardinality}>
                      {t(`joins.cardinalities.${cardinality}`, {
                        left: join.left,
                        right: join.right,
                      })}
                    </option>
                  ))}
                </NativeSelect>
              </div>
              <label className="flex flex-col gap-1 text-xs text-muted-foreground">
                {t('joins.rightTable')}
                <NativeSelect
                  value={join.right}
                  onChange={(event) =>
                    updateJoin(index, { right: event.target.value, on: [{ left: '', right: '' }] })
                  }
                >
                  {definition.tables.map((table) => (
                    <option key={table.alias} value={table.alias}>
                      {table.alias}
                    </option>
                  ))}
                </NativeSelect>
              </label>
              <Button
                variant="ghost"
                size="sm"
                className="ml-auto"
                aria-label={t('joins.remove')}
                onClick={() => removeJoin(index)}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
            </div>

            <div className="flex flex-col gap-2">
              {join.on.map((condition, conditionIndex) => (
                <div key={conditionIndex} className="flex flex-wrap items-center gap-2">
                  <NativeSelect
                    aria-label={t('joins.leftColumn')}
                    value={condition.left}
                    onChange={(event) =>
                      setCondition(index, conditionIndex, { left: event.target.value })
                    }
                  >
                    <option value="">{t('joins.pickColumn')}</option>
                    {columnsFor(join.left).map((column) => (
                      <option key={column} value={column}>
                        {column}
                      </option>
                    ))}
                  </NativeSelect>
                  <span aria-hidden className="text-sm text-muted-foreground">
                    =
                  </span>
                  <NativeSelect
                    aria-label={t('joins.rightColumn')}
                    value={condition.right}
                    onChange={(event) =>
                      setCondition(index, conditionIndex, { right: event.target.value })
                    }
                  >
                    <option value="">{t('joins.pickColumn')}</option>
                    {columnsFor(join.right).map((column) => (
                      <option key={column} value={column}>
                        {column}
                      </option>
                    ))}
                  </NativeSelect>
                  {join.on.length > 1 && (
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={t('joins.removeCondition')}
                      onClick={() =>
                        updateJoin(index, { on: join.on.filter((_, i) => i !== conditionIndex) })
                      }
                    >
                      <X aria-hidden className="h-4 w-4" />
                    </Button>
                  )}
                </div>
              ))}
              <Button
                variant="ghost"
                size="sm"
                className="self-start"
                onClick={() => updateJoin(index, { on: [...join.on, { left: '', right: '' }] })}
              >
                <Plus aria-hidden className="h-4 w-4" />
                {t('joins.addCondition')}
              </Button>
            </div>

            <p className="text-xs text-muted-foreground">
              {t(
                `joins.cardinalityHelp.${
                  join.cardinality ?? suggestCardinality(join, definition.tables, schemaTables)
                }`,
                { left: join.left, right: join.right },
              )}
              {join.cardinality === undefined && ` ${t('joins.cardinalitySuggested')}`}
            </p>
          </li>
        ))}
      </ul>

      <Button variant="outline" size="sm" className="self-start" onClick={() => addJoin(blankJoin())}>
        <Plus aria-hidden className="h-4 w-4" />
        {t('addJoin')}
      </Button>
    </div>
  );
}
