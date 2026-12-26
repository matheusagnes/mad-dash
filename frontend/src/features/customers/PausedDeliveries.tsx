import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { toast } from '@/shared/ui/sonner';
import { type CustomerDetail, customersApi } from './api';
import { problemOf } from './problem';
import { useCustomerChange } from './queries';

/** What was sent by itself until the customer was archived. Nothing goes on until somebody says. */
export function PausedDeliveries({ customer }: { customer: CustomerDetail }) {
  const { t } = useTranslation('customers');
  const [chosen, setChosen] = useState<string[]>([]);
  const resume = useCustomerChange(customer.ulid, (ulids: string[]) =>
    customersApi.resume(customer.ulid, ulids),
  );
  const answer = (ulids: string[]) =>
    resume.mutate(ulids, {
      onSuccess: () => toast.success(t(ulids.length > 0 ? 'done.resume' : 'done.forget')),
      onError: (error) => toast.error(problemOf(error, t)),
    });
  return (
    <section
      aria-labelledby="customer-paused"
      className="flex flex-col gap-3 rounded-lg border border-primary/50 bg-primary/5 p-4"
    >
      <div>
        <h2 id="customer-paused" className="text-base font-semibold">
          {t('paused.title')}
        </h2>
        <p className="text-sm text-muted-foreground">{t('paused.hint')}</p>
      </div>
      <ul className="flex flex-col">
        {customer.paused.map((delivery) => (
          <li key={delivery.ulid}>
            <label className="flex min-h-11 cursor-pointer items-center gap-3 text-sm">
              <Checkbox
                checked={chosen.includes(delivery.ulid)}
                disabled={resume.isPending}
                onCheckedChange={(isChosen) =>
                  setChosen(
                    isChosen === true
                      ? [...chosen, delivery.ulid]
                      : chosen.filter((ulid) => ulid !== delivery.ulid),
                  )
                }
              />
              <span className="min-w-0 break-words">
                {delivery.name}
                <span className="text-muted-foreground"> · {t(`paused.${delivery.kind}`)}</span>
              </span>
            </label>
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          disabled={chosen.length === 0 || resume.isPending}
          onClick={() => answer(chosen)}
        >
          {t('paused.resume', { count: chosen.length })}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          disabled={chosen.length > 0 || resume.isPending}
          onClick={() => answer([])}
        >
          {t('paused.forget')}
        </Button>
      </div>
    </section>
  );
}
