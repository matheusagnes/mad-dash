/** The small controls that the preferences are made of, each with its label. */
import { useId, useState, type ReactNode } from 'react';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Switch } from '@/shared/ui/switch';

interface FieldProps<T> {
  label: string;
  value: T;
  onChange: (value: T) => void;
  hint?: string;
}

function Field({
  id,
  label,
  hint,
  children,
}: Pick<FieldProps<unknown>, 'label' | 'hint'> & { id: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint && (
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {hint}
        </p>
      )}
    </div>
  );
}

export function NumberField({
  label,
  value,
  onChange,
  onBlur,
  hint,
  ...input
}: FieldProps<number | undefined> &
  Pick<React.ComponentProps<'input'>, 'min' | 'max' | 'step' | 'placeholder' | 'onBlur'>) {
  const id = useId();
  return (
    <Field id={id} label={label} hint={hint}>
      <Input
        id={id}
        type="number"
        step="any"
        {...input}
        aria-describedby={hint && `${id}-hint`}
        value={value ?? ''}
        onChange={(e) => onChange(e.target.value === '' ? undefined : Number(e.target.value))}
        onBlur={onBlur}
      />
    </Field>
  );
}

export function TextField({
  label,
  value,
  onChange,
  onBlur,
  hint,
  ...input
}: FieldProps<string | undefined> &
  Pick<React.ComponentProps<'input'>, 'maxLength' | 'placeholder' | 'onBlur'>) {
  const id = useId();
  return (
    <Field id={id} label={label} hint={hint}>
      <Input
        id={id}
        {...input}
        aria-describedby={hint && `${id}-hint`}
        value={value ?? ''}
        onChange={(e) => onChange(e.target.value || undefined)}
        onBlur={onBlur}
      />
    </Field>
  );
}

export function ChoiceField<T extends string>({
  label,
  value,
  onChange,
  options,
  hint,
}: FieldProps<T> & { options: Array<{ value: T; label: string }> }) {
  const id = useId();
  return (
    <Field id={id} label={label} hint={hint}>
      <NativeSelect
        id={id}
        className="w-full"
        aria-describedby={hint && `${id}-hint`}
        value={value}
        onChange={(e) => onChange(e.target.value as T)}
      >
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </NativeSelect>
    </Field>
  );
}

export function SwitchField({ label, value, onChange, hint }: FieldProps<boolean>) {
  const id = useId();
  return (
    <div className="flex items-center justify-between gap-2">
      <div className="flex flex-col">
        <Label htmlFor={id}>{label}</Label>
        {hint && (
          <span id={`${id}-hint`} className="text-xs text-muted-foreground">
            {hint}
          </span>
        )}
      </div>
      <Switch
        id={id}
        checked={value}
        aria-describedby={hint && `${id}-hint`}
        onCheckedChange={onChange}
      />
    </div>
  );
}

/** A part of the preferences that stays closed until it is needed, or while it is in use. */
export function Section({
  title,
  isUsed = false,
  children,
}: {
  title: string;
  isUsed?: boolean;
  children: ReactNode;
}) {
  // Only how it begins: closing it again is up to the person.
  const [begins] = useState(isUsed);
  return (
    <details className="rounded-md border border-border p-3" open={begins}>
      <summary className="cursor-pointer rounded text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
        {title}
      </summary>
      <div className="mt-3 flex flex-col gap-3">{children}</div>
    </details>
  );
}
