/**
 * shadcn-style react-hook-form wrappers: Form (FormProvider), FormField
 * (Controller + field context), FormItem/FormLabel/FormControl/
 * FormDescription/FormMessage and the useFormField hook wiring ids and
 * aria attributes.
 */
import { Slot } from '@radix-ui/react-slot';
import * as React from 'react';
import {
  Controller,
  FormProvider,
  useFormContext,
  useFormState,
  type ControllerProps,
  type FieldPath,
  type FieldValues,
} from 'react-hook-form';
import { cn } from '@/lib/cn';
import { Label } from '@/shared/ui/label';

export const Form = FormProvider;

type FormFieldContextValue<
  TFieldValues extends FieldValues = FieldValues,
  TName extends FieldPath<TFieldValues> = FieldPath<TFieldValues>,
> = {
  name: TName;
};

const FormFieldContext = React.createContext<FormFieldContextValue | null>(null);

export function FormField<
  TFieldValues extends FieldValues = FieldValues,
  TName extends FieldPath<TFieldValues> = FieldPath<TFieldValues>,
>(props: ControllerProps<TFieldValues, TName>) {
  return (
    <FormFieldContext.Provider value={{ name: props.name }}>
      <Controller {...props} />
    </FormFieldContext.Provider>
  );
}

type FormItemContextValue = {
  id: string;
  descriptions: { description: string | null; message: string | null };
  registerDescription: (kind: 'description' | 'message', id: string | null) => void;
};

const FormItemContext = React.createContext<FormItemContextValue | null>(null);

export function useFormField() {
  const fieldContext = React.useContext(FormFieldContext);
  const itemContext = React.useContext(FormItemContext);
  const { getFieldState } = useFormContext();
  const formState = useFormState({ name: fieldContext?.name });

  if (!fieldContext) {
    throw new Error('useFormField should be used within <FormField>');
  }
  if (!itemContext) {
    throw new Error('useFormField should be used within <FormItem>');
  }

  const fieldState = getFieldState(fieldContext.name, formState);
  const { id } = itemContext;

  return {
    id,
    name: fieldContext.name,
    formItemId: `${id}-form-item`,
    formDescriptionId: `${id}-form-item-description`,
    formMessageId: `${id}-form-item-message`,
    descriptions: itemContext.descriptions,
    registerDescription: itemContext.registerDescription,
    ...fieldState,
  };
}

export const FormItem = React.forwardRef<HTMLDivElement, React.HTMLAttributes<HTMLDivElement>>(
  ({ className, ...props }, ref) => {
    const id = React.useId();
    const [descriptions, setDescriptions] = React.useState<FormItemContextValue['descriptions']>({
      description: null,
      message: null,
    });
    const registerDescription = React.useCallback<FormItemContextValue['registerDescription']>(
      (kind, value) => {
        setDescriptions((current) =>
          current[kind] === value ? current : { ...current, [kind]: value },
        );
      },
      [],
    );
    return (
      <FormItemContext.Provider value={{ id, descriptions, registerDescription }}>
        <div ref={ref} className={cn('flex flex-col gap-1.5', className)} {...props} />
      </FormItemContext.Provider>
    );
  },
);
FormItem.displayName = 'FormItem';

export const FormLabel = React.forwardRef<
  React.ComponentRef<typeof Label>,
  React.ComponentPropsWithoutRef<typeof Label>
>(({ className, ...props }, ref) => {
  const { error, formItemId } = useFormField();
  return (
    <Label
      ref={ref}
      className={cn(error && 'text-destructive', className)}
      htmlFor={formItemId}
      {...props}
    />
  );
});
FormLabel.displayName = 'FormLabel';

export const FormControl = React.forwardRef<
  React.ComponentRef<typeof Slot>,
  React.ComponentPropsWithoutRef<typeof Slot>
>(({ 'aria-describedby': extraDescription, ...props }, ref) => {
  const { error, formItemId, descriptions } = useFormField();
  const describedBy =
    [
      ...new Set(
        [extraDescription, descriptions.description, descriptions.message]
          .filter(Boolean)
          .join(' ')
          .split(/\s+/)
          .filter(Boolean),
      ),
    ].join(' ') || undefined;
  return (
    <Slot
      ref={ref}
      id={formItemId}
      aria-describedby={describedBy}
      aria-invalid={!!error}
      {...props}
    />
  );
});
FormControl.displayName = 'FormControl';

export const FormDescription = React.forwardRef<
  HTMLParagraphElement,
  React.HTMLAttributes<HTMLParagraphElement>
>(({ className, ...props }, ref) => {
  const { formDescriptionId, registerDescription } = useFormField();
  const descriptionId = props.id ?? formDescriptionId;
  React.useLayoutEffect(() => {
    registerDescription('description', descriptionId);
    return () => registerDescription('description', null);
  }, [descriptionId, registerDescription]);
  return (
    <p
      ref={ref}
      id={descriptionId}
      className={cn('text-xs text-muted-foreground', className)}
      {...props}
    />
  );
});
FormDescription.displayName = 'FormDescription';

export const FormMessage = React.forwardRef<
  HTMLParagraphElement,
  React.HTMLAttributes<HTMLParagraphElement>
>(({ className, children, ...props }, ref) => {
  const { error, formMessageId, registerDescription } = useFormField();
  const body = error ? String(error.message ?? '') : children;
  const messageId = props.id ?? formMessageId;
  const present = Boolean(body);
  React.useLayoutEffect(() => {
    if (!present) return;
    registerDescription('message', messageId);
    return () => registerDescription('message', null);
  }, [present, messageId, registerDescription]);

  if (!body) return null;

  return (
    <p
      ref={ref}
      id={messageId}
      role={error ? 'alert' : undefined}
      className={cn('text-xs font-medium text-destructive', className)}
      {...props}
    >
      {body}
    </p>
  );
});
FormMessage.displayName = 'FormMessage';
