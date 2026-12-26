/**
 * Calculated-field modal — name/label/type + a monospace expression
 * textarea. The client can only gate the basics (identifier, non-empty,
 * duplicate names); the expression grammar is parsed server-side, so the
 * inline feedback area below the textarea renders the last
 * dataset.invalid_expression 422 details ({line, col}) from a preview run.
 */
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FormulaEditor } from '@/features/formulas/FormulaEditor';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogForm,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { useModelStore } from '../model-store';
import { calculatedFieldSchema } from '../schemas';
import { FIELD_TYPES, type CalculatedField, type FieldType } from '../types';
import { DescriptionField } from './DescriptionField';
import { NativeSelect } from './NativeSelect';

/** Server-reported expression problem (dataset.invalid_expression details). */
export interface ExpressionIssue {
  message: string;
  line?: number;
  col?: number;
  field?: string;
}

interface CalculatedFieldModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** null → create; a field → edit (renames cascade into metrics). */
  initial: CalculatedField | null;
  serverIssue: ExpressionIssue | null;
}

interface FormErrors {
  name?: string;
  label?: string;
  expression?: string;
}

export function CalculatedFieldModal({
  open,
  onOpenChange,
  initial,
  serverIssue,
}: CalculatedFieldModalProps) {
  const { t } = useTranslation('models');
  const fields = useModelStore((state) => state.definition.fields);
  const addField = useModelStore((state) => state.addField);
  const updateField = useModelStore((state) => state.updateField);

  const [name, setName] = useState('');
  const [label, setLabel] = useState('');
  const [description, setDescription] = useState('');
  const [type, setType] = useState<FieldType>('number');
  /** Whether somebody chose the type. Until then the formula tells it. */
  const [typed, setTyped] = useState(false);
  const [expression, setExpression] = useState('');
  const names = useMemo(
    () =>
      fields
        .filter((field) => field.name !== initial?.name)
        .map(({ name: called, label: said, type: kind }) => ({
          name: called,
          label: said,
          type: kind,
        })),
    [fields, initial?.name],
  );
  const [errors, setErrors] = useState<FormErrors>({});

  // Derived-state reset on open (render-time adjustment, not an effect).
  const [prevOpen, setPrevOpen] = useState(false);
  if (open !== prevOpen) {
    setPrevOpen(open);
    if (open) {
      setName(initial?.name ?? '');
      setLabel(initial?.label ?? '');
      setDescription(initial?.description ?? '');
      setType(initial?.type ?? 'number');
      setTyped(initial !== null);
      setExpression(initial?.expression ?? '');
      setErrors({});
    }
  }

  const submit = () => {
    const candidate: CalculatedField = {
      name: name.trim(),
      label: label.trim(),
      ...(description.trim() ? { description: description.trim() } : {}),
      type,
      expression: expression.trim(),
    };
    const parsed = calculatedFieldSchema(t).safeParse(candidate);
    const next: FormErrors = {};
    if (!parsed.success) {
      for (const issue of parsed.error.issues) {
        const key = issue.path[0];
        if (key === 'name' || key === 'label' || key === 'expression') next[key] ??= issue.message;
      }
    }
    const taken = fields.some(
      (field) => field.name === candidate.name && field.name !== initial?.name,
    );
    if (!next.name && taken) {
      next.name = t('validation.duplicateField', { name: candidate.name });
    }
    setErrors(next);
    if (Object.keys(next).length > 0) return;
    if (initial) updateField(initial.name, candidate);
    else addField(candidate);
    onOpenChange(false);
  };

  const issueVisible =
    serverIssue !== null &&
    (serverIssue.field === undefined || serverIssue.field === initial?.name);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{initial ? t('calc.editTitle') : t('calc.createTitle')}</DialogTitle>
          <DialogDescription>{t('calc.description')}</DialogDescription>
        </DialogHeader>

        <DialogForm onSubmit={submit}>
          <div className="flex flex-col gap-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="calc-name">{t('fields.name')}</Label>
                <Input
                  id="calc-name"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  className="font-mono"
                />
                {errors.name && (
                  <p role="alert" className="text-xs text-destructive">
                    {errors.name}
                  </p>
                )}
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="calc-label">{t('fields.label')}</Label>
                <Input
                  id="calc-label"
                  value={label}
                  onChange={(event) => setLabel(event.target.value)}
                />
                {errors.label && (
                  <p role="alert" className="text-xs text-destructive">
                    {errors.label}
                  </p>
                )}
              </div>
            </div>

            <DescriptionField id="calc-description" value={description} onChange={setDescription} />

            <div className="flex flex-col gap-1.5">
              <Label htmlFor="calc-type">{t('fields.type')}</Label>
              <NativeSelect
                id="calc-type"
                value={type}
                onChange={(event) => {
                  setType(event.target.value as FieldType);
                  setTyped(true);
                }}
              >
                {FIELD_TYPES.map((option) => (
                  <option key={option} value={option}>
                    {t(`types.${option}`)}
                  </option>
                ))}
              </NativeSelect>
            </div>

            <div className="flex flex-col gap-1.5">
              <FormulaEditor
                label={t('fields.expression')}
                kind="field"
                names={names}
                value={expression}
                onChange={setExpression}
                onChecked={(checked) => {
                  if (checked?.type && !typed) setType(checked.type);
                }}
                placeholder={t('calc.expressionPlaceholder')}
              />
              <p className="text-xs text-muted-foreground">{t('calc.expressionHint')}</p>
              {(errors.expression || issueVisible) && (
                <div
                  role="alert"
                  className="rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-xs text-destructive"
                >
                  {errors.expression ??
                    (serverIssue && (
                      <>
                        {serverIssue.line !== undefined && (
                          <span className="font-mono">
                            {t('calc.issueAt', {
                              line: serverIssue.line,
                              col: serverIssue.col ?? 1,
                            })}{' '}
                          </span>
                        )}
                        {serverIssue.message}
                      </>
                    ))}
                </div>
              )}
            </div>
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t('common:cancel')}
            </Button>
            <Button type="submit">{initial ? t('calc.submitSave') : t('calc.submitCreate')}</Button>
          </DialogFooter>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}
