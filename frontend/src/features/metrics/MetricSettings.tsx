/** What a person says about a metric: its date, what it is seen by, and the library. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from '@/shared/ui/sonner';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { useCurrentRole } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Switch } from '@/shared/ui/switch';
import { refOf, useChangeMetric, type OpenMetric } from './api';

const isDate = (type: string) => type === 'date' || type === 'datetime';

function SettingsForm({ metric, onDone }: { metric: OpenMetric; onDone: () => void }) {
  const { t } = useTranslation('metrics');
  const { can } = useCurrentRole();
  const isAnalyst = can('data');
  const change = useChangeMetric(refOf(metric));
  const [dateField, setDateField] = useState(metric.chosen.dateField ? metric.dateField : null);
  const [dimensions, setDimensions] = useState(
    metric.chosen.dimensions ? metric.dimensions.map(({ name }) => name) : [],
  );
  const [library, setLibrary] = useState(metric.library);

  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(event) => {
        event.preventDefault();
        change.mutate(
          { changes: { dateField, dimensions, ...(isAnalyst ? { library } : {}) } },
          {
            onSuccess: () => {
              toast.success(t('settings.saved'));
              onDone();
            },
          },
        );
      }}
    >
      <label className="flex flex-col gap-1.5 text-sm font-medium">
        {t('settings.date')}
        <NativeSelect
          value={dateField ?? ''}
          onChange={({ target }) => setDateField(target.value || null)}
        >
          <option value="">{t('settings.dateOfModel')}</option>
          {metric.fields
            .filter(({ type }) => isDate(type))
            .map(({ name, label }) => (
              <option key={name} value={name}>
                {label}
              </option>
            ))}
        </NativeSelect>
      </label>
      <fieldset className="flex min-w-0 flex-col gap-1.5">
        <legend className="text-sm font-medium">{t('settings.dimensions')}</legend>
        <p className="text-xs text-muted-foreground">{t('settings.dimensionsHint')}</p>
        <div className="mt-1 flex max-h-56 flex-col gap-2 overflow-y-auto rounded-md border border-border p-3">
          {metric.fields
            .filter(({ type }) => !isDate(type))
            .map(({ name, label }) => (
              <label key={name} className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={dimensions.includes(name)}
                  onCheckedChange={(checked) =>
                    setDimensions((before) =>
                      checked === true ? [...before, name] : before.filter((one) => one !== name),
                    )
                  }
                />
                <span className="min-w-0 break-words">{label}</span>
              </label>
            ))}
        </div>
      </fieldset>
      {isAnalyst && (
        <label className="flex items-start justify-between gap-3 text-sm">
          <span>
            <span className="block font-medium">{t('settings.library')}</span>
            <span className="block text-xs text-muted-foreground">{t('settings.libraryHint')}</span>
          </span>
          <Switch checked={library} onCheckedChange={setLibrary} />
        </label>
      )}
      {change.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(change.error)}
        </p>
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={onDone}>
          {t('common:cancel')}
        </Button>
        <Button type="submit" disabled={change.isPending}>
          {t('common:save')}
        </Button>
      </div>
    </form>
  );
}

export function MetricSettings({
  metric,
  isOpen,
  onOpenChange,
}: {
  metric: OpenMetric;
  isOpen: boolean;
  onOpenChange: (isOpen: boolean) => void;
}) {
  const { t } = useTranslation('metrics');
  return (
    <Dialog open={isOpen} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('settings.title')}</DialogTitle>
          <DialogDescription>{t('settings.description')}</DialogDescription>
        </DialogHeader>
        <SettingsForm metric={metric} onDone={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}
