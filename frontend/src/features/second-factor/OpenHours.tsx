import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { authProblem } from '@/features/auth/password';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { toast } from '@/shared/ui/sonner';
import { useUpdateSignInRules, type Hours, type SignInRules } from './api';

const business: Hours = { days: [1, 2, 3, 4, 5], from: '08:00', to: '18:00' };

/** When the organization opens for whoever is not an owner, in its time zone. */
export function OpenHours({ rules }: { rules: SignInRules }) {
  const { t, i18n } = useTranslation('account');
  const id = useId();
  const update = useUpdateSignInRules();
  const [changed, setChanged] = useState<Hours[] | null>(null);
  const hours = changed ?? rules.openHours;
  const day = new Intl.DateTimeFormat(i18n.language, { weekday: 'short', timeZone: 'UTC' });
  const full = new Intl.DateTimeFormat(i18n.language, { weekday: 'long', timeZone: 'UTC' });
  // 4 January 1970 was a Sunday.
  const date = (number: number) => new Date(Date.UTC(1970, 0, 4 + number));

  const edit = (index: number, change: Partial<Hours>) =>
    setChanged(hours.map((one, at) => (at === index ? { ...one, ...change } : one)));
  const ready = hours.every((one) => one.days.length > 0 && one.from !== '' && one.to !== '');

  return (
    <form
      className="flex flex-col gap-4 rounded-lg border p-4 text-sm"
      onSubmit={(event) => {
        event.preventDefault();
        if (!ready || update.isPending) return;
        update.mutate(
          { openHours: hours },
          {
            onSuccess: () => {
              setChanged(null);
              toast.success(t('rules.saved'));
            },
          },
        );
      }}
    >
      <div>
        <h4 className="font-medium">{t('rules.hours')}</h4>
        <p className="max-w-prose text-muted-foreground">
          {t('rules.hoursHint', { zone: rules.timezone })}
        </p>
      </div>
      {hours.length === 0 && <p>{t('rules.always')}</p>}
      {hours.map((one, index) => (
        <fieldset key={index} className="flex flex-col gap-3 rounded-md border p-3">
          <legend className="px-1 font-medium">{t('rules.period', { number: index + 1 })}</legend>
          <div className="flex flex-wrap gap-1">
            {[1, 2, 3, 4, 5, 6, 0].map((number) => {
              const on = one.days.includes(number);
              return (
                <Button
                  key={number}
                  type="button"
                  size="sm"
                  variant={on ? 'default' : 'outline'}
                  aria-pressed={on}
                  aria-label={full.format(date(number))}
                  onClick={() =>
                    edit(index, {
                      days: on
                        ? one.days.filter((other) => other !== number)
                        : [...one.days, number].sort(),
                    })
                  }
                >
                  {day.format(date(number))}
                </Button>
              );
            })}
          </div>
          <div className="flex flex-wrap items-end gap-3">
            {(['from', 'to'] as const).map((end) => (
              <div key={end} className="flex flex-col gap-1">
                <Label htmlFor={`${id}-${index}-${end}`}>{t(`rules.${end}`)}</Label>
                <Input
                  id={`${id}-${index}-${end}`}
                  type="time"
                  className="w-32"
                  value={one[end]}
                  onChange={(event) => edit(index, { [end]: event.target.value })}
                />
              </div>
            ))}
            <Button
              type="button"
              variant="ghost"
              onClick={() => setChanged(hours.filter((_, at) => at !== index))}
            >
              {t('rules.removePeriod')}
            </Button>
          </div>
          {one.from !== '' && one.to !== '' && one.to <= one.from && (
            <p className="text-muted-foreground">{t('rules.nextDay')}</p>
          )}
        </fieldset>
      ))}
      {update.isError && (
        <p role="alert" className="font-medium text-destructive">
          {authProblem(update.error, t)}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        {hours.length < 7 && (
          <Button
            type="button"
            variant="outline"
            onClick={() =>
              setChanged([...hours, hours.length === 0 ? business : { ...business, days: [6] }])
            }
          >
            {t(hours.length === 0 ? 'rules.limitHours' : 'rules.addPeriod')}
          </Button>
        )}
        {changed !== null && (
          <>
            <Button type="submit" disabled={!ready || update.isPending}>
              {t('rules.saveHours')}
            </Button>
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                setChanged(null);
                update.reset();
              }}
            >
              {t('common:cancel')}
            </Button>
          </>
        )}
      </div>
    </form>
  );
}
