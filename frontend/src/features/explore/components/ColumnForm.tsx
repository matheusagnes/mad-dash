/** A column written for this question: a name for people, a type and the expression. */
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FIELD_TYPES, type CalculatedField, type FieldType } from '@/features/datasets/types';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { freeName } from '../lib/stages';

export function ColumnForm({
  value,
  catalog,
  onSubmit,
}: {
  value?: CalculatedField;
  catalog: CatalogItem[];
  onSubmit: (column: CalculatedField) => void;
}) {
  const { t } = useTranslation('explore');
  const { t: tm } = useTranslation('models');
  const [label, setLabel] = useState(value?.label ?? '');
  const [type, setType] = useState<FieldType>(value?.type ?? 'number');
  const [expression, setExpression] = useState(value?.expression ?? '');
  const editor = useRef<HTMLTextAreaElement>(null);
  const fields = catalog.filter((item) => item.kind === 'field' && item.name !== value?.name);
  const complete = label.trim() !== '' && expression.trim() !== '';

  const insert = (name: string) => {
    const { selectionStart: from, selectionEnd: to } = editor.current ?? {
      selectionStart: expression.length,
      selectionEnd: expression.length,
    };
    setExpression(expression.slice(0, from) + name + expression.slice(to));
    editor.current?.focus();
  };

  return (
    <form
      className="flex flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (!complete) return;
        onSubmit({
          // What the later steps call it stays when only its label changes.
          name: value?.name ?? freeName(label, catalog),
          label: label.trim(),
          type,
          expression: expression.trim(),
        });
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="explore-column-label">{t('column.label')}</Label>
        <Input
          id="explore-column-label"
          value={label}
          onChange={(event) => setLabel(event.target.value)}
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label>{t('column.type')}</Label>
        <Select value={type} onValueChange={(next) => setType(next as FieldType)}>
          <SelectTrigger aria-label={t('column.type')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {FIELD_TYPES.map((option) => (
              <SelectItem key={option} value={option}>
                {tm(`types.${option}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="explore-column-expression">{t('column.expression')}</Label>
        <textarea
          id="explore-column-expression"
          ref={editor}
          rows={3}
          value={expression}
          onChange={(event) => setExpression(event.target.value)}
          placeholder={t('column.placeholder')}
          spellCheck={false}
          className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        />
      </div>
      <div
        role="group"
        aria-label={t('column.fields')}
        className="flex max-h-24 flex-wrap gap-1 overflow-y-auto"
      >
        {fields.map((item) => (
          <button
            key={item.name}
            type="button"
            title={item.name}
            onClick={() => insert(item.name)}
            className="rounded border border-border px-1.5 py-0.5 text-xs hover:bg-muted"
          >
            {item.label}
          </button>
        ))}
      </div>
      <Button type="submit" size="sm" disabled={!complete}>
        {t('steps.apply')}
      </Button>
    </form>
  );
}
