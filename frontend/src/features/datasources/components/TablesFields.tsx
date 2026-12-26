/** Which tables people see, and when the list of them is read again. */
import type { UseFormReturn } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { RhythmFields } from '@/features/lake/components/RhythmFields';
import { useCurrentOrganization } from '@/features/settings/queries';
import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/shared/ui/accordion';
import { FormControl, FormField, FormItem, FormLabel } from '@/shared/ui/form';
import type { ConnectionFormValues } from '../schemas';

export function TablesFields({ form }: { form: UseFormReturn<ConnectionFormValues> }) {
  const { t } = useTranslation('connections');
  const organization = useCurrentOrganization();

  const names = (name: 'tablesOnly' | 'tablesExcept') => (
    <FormField
      control={form.control}
      name={name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{t(`tables.${name}`)}</FormLabel>
          <FormControl>
            <textarea
              rows={3}
              spellCheck={false}
              placeholder={t(`tables.${name}Example`)}
              className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              {...field}
            />
          </FormControl>
        </FormItem>
      )}
    />
  );

  return (
    <Accordion type="single" collapsible className="rounded-md border border-border px-4">
      <AccordionItem value="tables" className="border-b-0">
        <AccordionTrigger className="text-left">{t('tables.section')}</AccordionTrigger>
        <AccordionContent className="flex flex-col gap-4">
          <div className="grid gap-4 sm:grid-cols-2">
            {names('tablesOnly')}
            {names('tablesExcept')}
          </div>
          <p className="text-xs text-muted-foreground">{t('tables.hint')}</p>
          <FormField
            control={form.control}
            name="sync"
            render={({ field }) => (
              <RhythmFields
                title={t('tables.when')}
                manualHint={t('tables.manualHint')}
                value={field.value}
                shortest={15}
                timezone={organization.data?.timezone ?? 'America/Sao_Paulo'}
                onChange={(rhythm) => form.setValue('sync', rhythm, { shouldDirty: true })}
              />
            )}
          />
        </AccordionContent>
      </AccordionItem>
    </Accordion>
  );
}
