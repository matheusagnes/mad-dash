/**
 * Fields tab (tables mode) — the chosen tables' columns with include toggles
 * (a checked column = a column field in the definition; adding a table
 * pre-includes everything), editable labels (coalesced undo) and a semantic
 * type badge; plus the calculated-field section (shared with the sql-mode
 * fields tab) feeding CalculatedFieldModal. Server expression 422s from
 * preview runs surface inside the modal.
 */
import { Pencil, Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { SchemaColumn, SchemaTable } from '@/features/datasources/types';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Input } from '@/shared/ui/input';
import { fieldsForTable, guessFieldType } from '../lib/definition';
import { useModelStore } from '../model-store';
import { DESCRIPTION_CAP } from '../schemas';
import {
  CURRENCIES,
  TIME_UNITS,
  isCalculatedField,
  isNumericSemanticType,
  semanticTypesFor,
  type CalculatedField,
  type ColumnField,
  type Currency,
  type DatasetField,
  type FieldType,
  type FormatOptions,
  type SemanticType,
  type TimeUnit,
} from '../types';
import { CalculatedFieldModal, type ExpressionIssue } from './CalculatedFieldModal';
import { NativeSelect } from './NativeSelect';
import { FieldTypeSelect } from './ReadingControls';

interface FieldListProps {
  schemaTables: SchemaTable[] | undefined;
  expressionIssue: ExpressionIssue | null;
}

/**
 * Semantic-type (+ currency) pickers for one field — shared by the tables and
 * sql fields tabs. The offered options are filtered by the field's STORAGE
 * type, mirroring the backend pairing rules (numeric semantics only on
 * `number`, textual ones only on `string`), so an invalid pair can never be
 * built here. Clearing DELETES both keys instead of setting undefined: the
 * wire definition must omit them entirely (no nulls, no empty objects).
 */
export function SemanticTypeControls({ field }: { field: DatasetField }) {
  const { t } = useTranslation('models');
  const updateField = useModelStore((state) => state.updateField);
  const options = semanticTypesFor(field.type);

  // date/datetime/boolean carry no semantics in the backend contract.
  if (options.length === 0) return null;

  const chooseSemanticType = (value: string) => {
    const next: DatasetField = { ...field };
    if (value === '') {
      delete next.semanticType;
      delete next.formatOptions;
      updateField(field.name, next);
      return;
    }
    const semanticType = value as SemanticType;
    next.semanticType = semanticType;
    if (semanticType === 'currency') {
      next.formatOptions = {
        ...next.formatOptions,
        currency: next.formatOptions?.currency ?? CURRENCIES[0],
      };
    } else {
      // `currency` and `unit` are legal only under their own semantics, and textual
      // semantics take no formatOptions at all — an empty object would 422
      // just like a stray currency, so the key goes away entirely.
      const kept: FormatOptions = { ...next.formatOptions };
      delete kept.currency;
      delete kept.unit;
      if (semanticType === 'duration') kept.unit = 'seconds';
      if (isNumericSemanticType(semanticType) && Object.keys(kept).length > 0) {
        next.formatOptions = kept;
      } else {
        delete next.formatOptions;
      }
    }
    updateField(field.name, next);
  };

  return (
    <>
      <NativeSelect
        className="h-8 w-40"
        value={field.semanticType ?? ''}
        title={t('fields.semanticType')}
        aria-label={t('fieldList.semanticTypeFor', { name: field.name })}
        onChange={(event) => chooseSemanticType(event.target.value)}
      >
        <option value="">{t('fieldList.semanticTypeNone')}</option>
        {options.map((option) => (
          <option key={option} value={option}>
            {t(`semanticTypes.${option}`)}
          </option>
        ))}
      </NativeSelect>
      {field.semanticType === 'currency' && (
        <NativeSelect
          className="h-8 w-24"
          value={field.formatOptions?.currency ?? CURRENCIES[0]}
          title={t('fields.currency')}
          aria-label={t('fieldList.currencyFor', { name: field.name })}
          onChange={(event) =>
            updateField(field.name, {
              ...field,
              formatOptions: {
                ...field.formatOptions,
                currency: event.target.value as Currency,
              },
            })
          }
        >
          {CURRENCIES.map((currency) => (
            <option key={currency} value={currency}>
              {currency}
            </option>
          ))}
        </NativeSelect>
      )}
      {field.semanticType === 'duration' && (
        <NativeSelect
          className="h-8 w-36"
          value={field.formatOptions?.unit ?? 'seconds'}
          title={t('builder:format.unit')}
          aria-label={t('fieldList.unitFor', { name: field.name })}
          onChange={(event) =>
            updateField(field.name, {
              ...field,
              formatOptions: { ...field.formatOptions, unit: event.target.value as TimeUnit },
            })
          }
        >
          {TIME_UNITS.map((unit) => (
            <option key={unit} value={unit}>
              {t(`builder:format.units.${unit}`)}
            </option>
          ))}
        </NativeSelect>
      )}
    </>
  );
}

/** What a field means, written in its row. */
export function FieldDescription({ field }: { field: DatasetField }) {
  const { t } = useTranslation('models');
  const updateField = useModelStore((state) => state.updateField);
  const endCoalesce = useModelStore((state) => state.endCoalesce);
  return (
    <Input
      value={field.description ?? ''}
      maxLength={DESCRIPTION_CAP}
      placeholder={t('meaning.placeholder')}
      aria-label={t('meaning.descriptionFor', { name: field.name })}
      onChange={(event) =>
        updateField(
          field.name,
          { ...field, description: event.target.value || undefined },
          { coalesce: `description.${field.name}` },
        )
      }
      onBlur={endCoalesce}
      className="h-8 min-w-48 flex-1"
    />
  );
}

/** Calculated-field list + modal — identical in both builder modes. */
export function CalculatedFieldsSection({
  expressionIssue,
}: {
  expressionIssue: ExpressionIssue | null;
}) {
  const { t } = useTranslation('models');
  const fields = useModelStore((state) => state.definition.fields);
  const removeField = useModelStore((state) => state.removeField);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<CalculatedField | null>(null);

  const calculated = fields.filter(isCalculatedField);

  return (
    <section className="flex flex-col gap-2">
      <h3 className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
        {t('fieldList.calculatedTitle')}
      </h3>
      {calculated.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('fieldList.calculatedEmpty')}</p>
      )}
      <ul className="flex flex-col gap-1">
        {calculated.map((field) => (
          <li
            key={field.name}
            className="flex flex-wrap items-center gap-3 rounded-md border border-border px-3 py-2"
          >
            <Badge variant="outline" className="font-mono">
              fx
            </Badge>
            <span className="font-mono text-xs text-foreground">{field.name}</span>
            <span className="text-sm text-muted-foreground">{field.label}</span>
            <Badge variant="secondary">{t(`types.${field.type}`)}</Badge>
            <code className="max-w-64 truncate text-xs text-muted-foreground">
              {field.expression}
            </code>
            <span className="ml-auto flex items-center gap-1">
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('fieldList.edit', { name: field.name })}
                onClick={() => {
                  setEditing(field);
                  setModalOpen(true);
                }}
              >
                <Pencil aria-hidden className="h-4 w-4" />
              </Button>
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('fieldList.remove', { name: field.name })}
                onClick={() => removeField(field.name)}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
            </span>
          </li>
        ))}
      </ul>
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        onClick={() => {
          setEditing(null);
          setModalOpen(true);
        }}
      >
        <Plus aria-hidden className="h-4 w-4" />
        {t('calculatedField')}
      </Button>

      <CalculatedFieldModal
        open={modalOpen}
        onOpenChange={setModalOpen}
        initial={editing}
        serverIssue={expressionIssue}
      />
    </section>
  );
}

/** The type, or what to read the column as when that may be another one. */
export function FieldTypeBadge({ field, native }: { field: ColumnField; native: FieldType }) {
  const { t } = useTranslation('models');
  if (native !== 'string' && native !== 'number') {
    return <Badge variant="secondary">{t(`types.${field.type}`)}</Badge>;
  }
  return <FieldTypeSelect field={field} native={native} />;
}

/** The fields that come from the inside of a JSON column. */
export function FieldsInside({ alias }: { alias: string }) {
  const { t } = useTranslation('models');
  const fields = useModelStore((state) => state.definition.fields);
  const updateField = useModelStore((state) => state.updateField);
  const removeField = useModelStore((state) => state.removeField);
  const endCoalesce = useModelStore((state) => state.endCoalesce);
  const inside = fields.filter(
    (field): field is ColumnField =>
      !isCalculatedField(field) && Boolean(field.path) && field.table === alias,
  );
  if (inside.length === 0) return null;

  return (
    <ul aria-label={t('documents.fields')} className="flex flex-col gap-1">
      {inside.map((field) => (
        <li
          key={field.name}
          className="flex flex-wrap items-center gap-3 rounded-md border border-dashed border-border px-3 py-2"
        >
          <span className="min-w-32 break-all font-mono text-xs text-foreground">
            {field.column} › {field.path}
          </span>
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
          <Badge variant="secondary">{t(`types.${field.type}`)}</Badge>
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
        </li>
      ))}
    </ul>
  );
}

export function FieldList({ schemaTables, expressionIssue }: FieldListProps) {
  const { t } = useTranslation('models');
  const definition = useModelStore((state) => state.definition);
  const addField = useModelStore((state) => state.addField);
  const updateField = useModelStore((state) => state.updateField);
  const removeField = useModelStore((state) => state.removeField);
  const endCoalesce = useModelStore((state) => state.endCoalesce);

  const columnFieldFor = (alias: string, column: string): ColumnField | undefined =>
    definition.fields.find(
      (field): field is ColumnField =>
        !isCalculatedField(field) &&
        !field.path &&
        field.table === alias &&
        field.column === column,
    );

  const toggleColumn = (alias: string, column: SchemaColumn) => {
    const existing = columnFieldFor(alias, column.name);
    if (existing) {
      removeField(existing.name);
      return;
    }
    const [field] = fieldsForTable(
      alias,
      [column],
      definition.fields.map((entry) => entry.name),
    );
    if (field) addField(field);
  };

  if (definition.tables.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('fieldList.empty')}</p>;
  }

  return (
    <div className="flex flex-col gap-6">
      {definition.tables.map((table) => {
        const schema = schemaTables?.find((entry) => entry.name === table.name);
        return (
          <section key={table.alias} className="flex flex-col gap-2">
            <h3 className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
              {table.alias}
              {table.alias !== table.name && (
                <span className="ml-1 normal-case">· {table.name}</span>
              )}
            </h3>
            <ul className="flex flex-col gap-1">
              {(schema?.columns ?? []).map((column) => {
                const field = columnFieldFor(table.alias, column.name);
                return (
                  <li
                    key={column.name}
                    className="flex flex-wrap items-center gap-3 rounded-md border border-border px-3 py-2"
                  >
                    <Checkbox
                      checked={Boolean(field)}
                      onCheckedChange={() => toggleColumn(table.alias, column)}
                      aria-label={t('fieldList.include', { name: column.name })}
                    />
                    <span className="min-w-32 font-mono text-xs text-foreground">
                      {column.name}
                    </span>
                    {field ? (
                      <>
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
                        <FieldTypeBadge field={field} native={guessFieldType(column.type)} />
                        <SemanticTypeControls field={field} />
                        <FieldDescription field={field} />
                      </>
                    ) : (
                      <span className="text-xs text-muted-foreground">{column.type}</span>
                    )}
                  </li>
                );
              })}
            </ul>
            <FieldsInside alias={table.alias} />
          </section>
        );
      })}

      <CalculatedFieldsSection expressionIssue={expressionIssue} />
    </div>
  );
}
