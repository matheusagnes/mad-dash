/** /metrics/compare — several metrics side by side, also of different models. */
import { ArrowLeft, Plus, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { useMetrics, useOpenMetrics } from './api';
import { MOST_COMPARED, readAddress } from './lib/address';
import { MetricExplorer } from './MetricExplorer';
import { idOf } from './MetricList';

function AddMetric({ chosen, onAdd }: { chosen: string[]; onAdd: (id: string) => void }) {
  const { t } = useTranslation('metrics');
  const [isOpen, setIsOpen] = useState(false);
  const { data } = useMetrics();
  if (!isOpen)
    return (
      <Button variant="outline" size="sm" onClick={() => setIsOpen(true)}>
        <Plus aria-hidden className="h-4 w-4" />
        {t('compare.add')}
      </Button>
    );
  return (
    <NativeSelect
      autoFocus
      aria-label={t('compare.add')}
      value=""
      className="max-w-full"
      onChange={({ target }) => {
        onAdd(target.value);
        setIsOpen(false);
      }}
    >
      <option value="">{t('compare.pick')}</option>
      {(data?.metrics ?? [])
        .filter((metric) => !chosen.includes(idOf(metric)))
        .map((metric) => (
          <option key={idOf(metric)} value={idOf(metric)}>
            {`${metric.label} · ${metric.dataset.name}`}
          </option>
        ))}
    </NativeSelect>
  );
}

export function ComparePage() {
  const { t } = useTranslation('metrics');
  const [params, setParams] = useSearchParams();
  const { metrics: refs } = readAddress(params);
  const queries = useOpenMetrics(refs);
  const metrics = queries.flatMap(({ data }) => (data ? [data] : []));
  const chosen = refs.map(({ dataset, name }) => `${dataset}.${name}`);
  const choose = (ids: string[]) =>
    setParams((before) => {
      const next = new URLSearchParams(before);
      next.delete('m');
      ids.forEach((id) => next.append('m', id));
      return next;
    });

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-5">
      <Button variant="ghost" size="sm" asChild className="self-start">
        <Link to="/metrics">
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('back')}
        </Link>
      </Button>
      <header>
        <h1 className="text-xl font-semibold">{t('compare.title')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">{t('compare.description')}</p>
      </header>
      <ul className="flex flex-wrap items-center gap-2">
        {refs.map((ref, index) => {
          const { data, error } = queries[index];
          const label = data?.label ?? ref.name;
          return (
            <li
              key={chosen[index]}
              className="flex max-w-full items-center gap-1 rounded-md border border-border pl-3 text-sm"
            >
              <span className="min-w-0 truncate">{label}</span>
              {error && <span className="text-destructive">{errorText(error)}</span>}
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8"
                aria-label={t('compare.remove', { name: label })}
                onClick={() => choose(chosen.filter((_, at) => at !== index))}
              >
                <X aria-hidden className="h-4 w-4" />
              </Button>
            </li>
          );
        })}
        {refs.length < MOST_COMPARED && (
          <li>
            <AddMetric chosen={chosen} onAdd={(id) => choose([...chosen, id])} />
          </li>
        )}
      </ul>
      {queries.some(({ isPending }) => isPending) && <Skeleton className="h-64 w-full" />}
      {metrics.length > 0 && <MetricExplorer metrics={metrics} />}
    </div>
  );
}
