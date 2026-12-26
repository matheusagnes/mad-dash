/** What the assistant was used for in a month: by where the questions came from, and by whom. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import type { AssistantLimits, AssistantUsage } from '../api';
import { useAssistantUsage } from '../queries';

const LIMIT_OF: Partial<Record<AssistantUsage['origins'][number]['origin'], keyof AssistantLimits>> = {
  studio_assistant: 'studio',
  embed_assistant: 'embed',
  link_assistant: 'link',
  digest: 'digest',
};

const cell = 'px-3 py-2 text-right tabular-nums';

export function UsagePanel({ limits }: { limits: AssistantLimits }) {
  const { t } = useTranslation('assistant');
  const [now] = useState(() => new Date().toISOString().slice(0, 7));
  const [period, setPeriod] = useState(now);
  const usage = useAssistantUsage(period);

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0 flex-1 basis-72">
          <h3 className="text-base font-semibold">{t('usage.title')}</h3>
          <p className="max-w-prose text-sm text-muted-foreground">{t('usage.hint')}</p>
        </div>
        <label className="flex flex-col gap-1 text-sm">
          {t('usage.month')}
          <Input
            type="month"
            className="dark:[color-scheme:dark]"
            max={now}
            value={period}
            onChange={(event) => {
              if (/^\d{4}-\d{2}$/.test(event.target.value)) setPeriod(event.target.value);
            }}
          />
        </label>
      </header>
      {usage.isPending && <Skeleton className="h-40 w-full" />}
      {usage.isError && <LoadFailed retry={() => void usage.refetch()} />}
      {usage.isSuccess && (
        <div aria-busy={usage.isPlaceholderData} className="flex flex-col gap-4">
          <Origins usage={usage.data} limits={limits} />
          <People people={usage.data.people} />
        </div>
      )}
    </section>
  );
}

function Origins({ usage, limits }: { usage: AssistantUsage; limits: AssistantLimits }) {
  const { t, i18n } = useTranslation('assistant');
  const number = (value: number) => value.toLocaleString(i18n.language);
  return (
    <div className="overflow-x-auto rounded-lg border border-border">
      <table className="w-full text-sm">
        <thead className="text-xs text-muted-foreground">
          <tr className="border-b border-border">
            <th scope="col" className="px-3 py-2 text-left font-medium">
              {t('usage.origin')}
            </th>
            <th scope="col" className={`${cell} font-medium`}>
              {t('usage.questions')}
            </th>
            <th scope="col" className={`${cell} font-medium`}>
              {t('usage.tokens')}
            </th>
          </tr>
        </thead>
        <tbody>
          {usage.origins.map((origin) => {
            const name = LIMIT_OF[origin.origin];
            const limit = name && limits[name];
            return (
              <tr key={origin.origin} className="border-b border-border last:border-0">
                <th scope="row" className="px-3 py-2 text-left font-normal">
                  {t(`usage.origins.${origin.origin}`)}
                </th>
                <td className={cell}>
                  {limit === undefined || limit === null
                    ? number(origin.questions)
                    : t('usage.ofLimit', {
                        used: number(origin.questions),
                        limit: number(limit),
                      })}
                </td>
                <td className={cell}>{number(origin.inputTokens + origin.outputTokens)}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function People({ people }: { people: AssistantUsage['people'] }) {
  const { t, i18n } = useTranslation('assistant');
  const number = (value: number) => value.toLocaleString(i18n.language);
  if (people.length === 0) {
    return (
      <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
        {t('usage.empty')}
      </p>
    );
  }
  return (
    <div className="overflow-x-auto rounded-lg border border-border">
      <table className="w-full text-sm">
        <thead className="text-xs text-muted-foreground">
          <tr className="border-b border-border">
            <th scope="col" className="px-3 py-2 text-left font-medium">
              {t('usage.person')}
            </th>
            {['questions', 'tokens', 'good', 'bad'].map((column) => (
              <th key={column} scope="col" className={`${cell} font-medium`}>
                {t(`usage.${column}`)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {people.map((person) => (
            <tr key={person.ulid} className="border-b border-border last:border-0">
              <th scope="row" className="max-w-56 truncate px-3 py-2 text-left font-normal">
                <span title={person.email}>{person.name}</span>
              </th>
              <td className={cell}>{number(person.questions)}</td>
              <td className={cell}>{number(person.inputTokens + person.outputTokens)}</td>
              <td className={cell}>{number(person.good)}</td>
              <td className={cell}>{number(person.bad)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
