import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { RhythmFields } from '@/features/lake/components/RhythmFields';
import type { Rhythm } from '@/features/lake/types';
import { useCurrentOrganization } from '@/features/settings/queries';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { type DataTest, useSaveTest } from './api';
import { useProblem } from './problem';

interface Named {
  name: string;
  label: string;
}

/** An empty box is no limit, and not zero. */
const limitOf = (text: string) => (text.trim() === '' ? null : Number(text));

export function TestDialog({
  model,
  test,
  metrics,
  segments,
  onClose,
}: {
  model: string;
  test: DataTest | null;
  metrics: Named[];
  segments: Named[];
  onClose: () => void;
}) {
  const { t } = useTranslation('dataTests');
  const { t: tCommon } = useTranslation('common');
  const problem = useProblem();
  const save = useSaveTest(model, test?.ulid ?? null);
  const timezone = useCurrentOrganization().data?.timezone ?? 'America/Sao_Paulo';
  const [name, setName] = useState(test?.name ?? '');
  const [metric, setMetric] = useState(test?.metric ?? '');
  const [segment, setSegment] = useState(test?.segment ?? '');
  const [least, setLeast] = useState(test?.least?.toString() ?? '');
  const [most, setMost] = useState(test?.most?.toString() ?? '');
  const [schedule, setSchedule] = useState<Rhythm | null>(
    test ? test.schedule : { kind: 'daily', hour: 6, weekday: null, monthday: null, timezone },
  );
  const limits = [limitOf(least), limitOf(most)];
  const ready =
    name.trim() !== '' &&
    limits.some((limit) => limit !== null) &&
    limits.every((limit) => limit === null || Number.isFinite(limit));

  return (
    <Dialog open onOpenChange={(open) => !open && !save.isPending && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t(test ? 'edit' : 'add')}</DialogTitle>
          <DialogDescription>{t('dialogHint')}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="test-name">{t('name')}</Label>
          <Input
            id="test-name"
            maxLength={120}
            value={name}
            placeholder={t('namePlaceholder')}
            onChange={(event) => setName(event.target.value)}
          />
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="flex min-w-0 flex-col gap-1.5">
            <Label htmlFor="test-metric">{t('number')}</Label>
            <NativeSelect
              id="test-metric"
              value={metric}
              onChange={(event) => setMetric(event.target.value)}
            >
              <option value="">{t('rows')}</option>
              <Options of={metrics} chosen={metric} />
            </NativeSelect>
          </div>
          <div className="flex min-w-0 flex-col gap-1.5">
            <Label htmlFor="test-segment">{t('segment')}</Label>
            <NativeSelect
              id="test-segment"
              value={segment}
              onChange={(event) => setSegment(event.target.value)}
            >
              <option value="">{t('everything')}</option>
              <Options of={segments} chosen={segment} />
            </NativeSelect>
          </div>
          <div className="flex min-w-0 flex-col gap-1.5">
            <Label htmlFor="test-least">{t('least')}</Label>
            <Input
              id="test-least"
              type="number"
              step="any"
              value={least}
              onChange={(event) => setLeast(event.target.value)}
            />
          </div>
          <div className="flex min-w-0 flex-col gap-1.5">
            <Label htmlFor="test-most">{t('most')}</Label>
            <Input
              id="test-most"
              type="number"
              step="any"
              value={most}
              onChange={(event) => setMost(event.target.value)}
            />
          </div>
        </div>
        <p className="text-xs text-muted-foreground">{t('limitsHint')}</p>
        <RhythmFields
          title={t('when')}
          value={schedule}
          shortest={15}
          timezone={timezone}
          onChange={setSchedule}
        />
        {save.isError && (
          <p role="alert" className="text-sm font-medium text-destructive">
            {problem(save.error)}
          </p>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {tCommon('cancel')}
          </Button>
          <Button
            disabled={!ready || save.isPending}
            onClick={() =>
              save.mutate(
                {
                  name: name.trim(),
                  metric: metric || null,
                  segment: segment || null,
                  least: limitOf(least),
                  most: limitOf(most),
                  schedule,
                },
                { onSuccess: onClose },
              )
            }
          >
            {tCommon('save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** The one that was chosen stays in the list when the model does not have it any more. */
function Options({ of, chosen }: { of: Named[]; chosen: string }) {
  const missing = chosen !== '' && !of.some(({ name }) => name === chosen);
  return (
    <>
      {missing && <option value={chosen}>{chosen}</option>}
      {of.map(({ name, label }) => (
        <option key={name} value={name}>
          {label}
        </option>
      ))}
    </>
  );
}
