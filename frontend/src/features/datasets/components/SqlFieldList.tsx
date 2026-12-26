/**
 * Fields tab (sql mode) — the fields scaffolded from the last probe run:
 * source column name (mono, replaces the tables-mode table column), editable
 * label (coalesced undo), semantic type badge and a remove action. Fields
 * whose source column no longer exists in the last probe result are flagged
 * inline (kept, never auto-dropped — see mergeSqlFields) with a remove
 * action. Calculated fields reuse the shared section + modal.
 */
import { Trash2, TriangleAlert } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { useModelStore } from '../model-store';
import { isCalculatedField, type ColumnField } from '../types';
import {
  CalculatedFieldsSection,
  FieldDescription,
  FieldsInside,
  FieldTypeBadge,
  SemanticTypeControls,
} from './FieldList';
import type { ExpressionIssue } from './CalculatedFieldModal';

/** The result of a SELECT has no more than the types of its fields. */
const nativeOf = ({ read, type }: ColumnField) =>
  read === undefined ? type : read === 'epoch' || read === 'epoch_ms' ? 'number' : 'string';

export function SqlFieldList({ expressionIssue }: { expressionIssue: ExpressionIssue | null }) {
  const { t } = useTranslation('models');
  const fields = useModelStore((state) => state.definition.fields);
  const probeColumns = useModelStore((state) => state.probeColumns);
  const updateField = useModelStore((state) => state.updateField);
  const removeField = useModelStore((state) => state.removeField);
  const endCoalesce = useModelStore((state) => state.endCoalesce);

  const columnFields = fields.filter(
    (field): field is ColumnField => !isCalculatedField(field) && !field.path,
  );

  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-2">
        <h3 className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
          {t('sqlFields.columnsTitle')}
        </h3>
        {columnFields.length === 0 && (
          <p className="text-sm text-muted-foreground">{t('sqlFields.empty')}</p>
        )}
        <ul className="flex flex-col gap-1">
          {columnFields.map((field) => {
            const removed = probeColumns !== null && !probeColumns.includes(field.column);
            return (
              <li
                key={field.name}
                className={cn(
                  'flex flex-col gap-2 rounded-md border border-border px-3 py-2',
                  removed && 'border-destructive/60',
                )}
              >
                <div className="flex flex-wrap items-center gap-3">
                  <span className="min-w-32 font-mono text-xs text-foreground">{field.column}</span>
                  <Input
                    value={field.label}
                    aria-label={t('fieldList.labelFor', { name: field.name })}
                    onChange={(event) =>
                      updateField(
                        field.name,
                        { ...field, label: event.target.value },
                        { coalesce: `label.${field.name}` },
                      )
                    }
                    onBlur={endCoalesce}
                    className="h-8 w-48"
                  />
                  <FieldTypeBadge field={field} native={nativeOf(field)} />
                  <SemanticTypeControls field={field} />
                  <FieldDescription field={field} />
                  <Button
                    variant="ghost"
                    size="sm"
                    className="ml-auto"
                    aria-label={t('fieldList.remove', { name: field.name })}
                    onClick={() => removeField(field.name)}
                  >
                    <Trash2 aria-hidden className="h-4 w-4" />
                  </Button>
                </div>
                {removed && (
                  <p role="alert" className="flex items-center gap-1 text-xs text-destructive">
                    <TriangleAlert aria-hidden className="h-3 w-3" />
                    {t('sqlFields.columnRemoved', { column: field.column })}
                  </p>
                )}
              </li>
            );
          })}
        </ul>
        <FieldsInside alias="" />
      </section>

      <CalculatedFieldsSection expressionIssue={expressionIssue} />
    </div>
  );
}
