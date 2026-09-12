import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Download, Package, Upload } from 'lucide-react';
import { dashboardsApi } from '@/features/dashboards/api';
import { useDatasources } from '@/features/datasources/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import { ApiError } from '@/lib/http';
import { downloadBlob } from '@/lib/download';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import {
  solutionsApi,
  solutionUpload,
  type SolutionInfo,
  type SolutionPlan,
  type SolutionResult,
} from './api';

const selectClass = 'h-10 w-full rounded-md border border-input bg-background px-3 text-sm';

/** Explicit destination mapping and a review bound to the exact file/configuration. */
export function SolutionPackagesPanel() {
  const { role } = useCurrentRole();
  if (role === null || role === 'viewer') return null;
  return <PackageWorkflow />;
}

function PackageWorkflow() {
  const { t } = useTranslation('solutions');
  const { isAdmin } = useCurrentRole();
  const client = useQueryClient();
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [dashboard, setDashboard] = useState('');
  const list = useQuery({
    queryKey: ['dashboards', 'package-export', search, page],
    queryFn: () => dashboardsApi.list({ search, page, perPage: 20 }),
  });
  const sources = useDatasources();
  const [file, setFile] = useState<File | null>(null);
  const [info, setInfo] = useState<SolutionInfo | null>(null);
  const [mapping, setMapping] = useState<Record<string, string>>({});
  const [key, setKey] = useState('');
  const [preview, setPreview] = useState<SolutionPlan | null>(null);
  const [result, setResult] = useState<SolutionResult | null>(null);
  const [error, setError] = useState('');
  const task = useMutation({ mutationFn: (run: () => Promise<void>) => run() });
  const busy = task.isPending;
  const report = (caught: unknown) => {
    const reason = caught instanceof ApiError ? caught.details?.reason : undefined;
    setError(
      typeof reason === 'string'
        ? t(`reasons.${reason}`, { defaultValue: t('failed') })
        : t('failed'),
    );
  };
  const run = (action: () => Promise<void>) => {
    setError('');
    task.mutate(action, { onError: report });
  };
  const invalidateReview = () => {
    setPreview(null);
    setResult(null);
    setError('');
  };
  const mapped = info?.sources.every((source) => !!mapping[source.key]) ?? false;
  const validKey = /^[a-z0-9][a-z0-9-]{0,79}$/.test(key);

  return (
    <section className="space-y-5 rounded-xl border bg-card p-5" aria-labelledby="solutions-title">
      <header>
        <h3 id="solutions-title" className="flex items-center gap-2 text-lg font-semibold">
          <Package aria-hidden className="h-5 w-5" />
          {t('title')}
        </h3>
        <p className="mt-2 max-w-3xl text-sm text-muted-foreground">{t('description')}</p>
      </header>
      <details className="rounded-lg border p-4">
        <summary className="cursor-pointer font-medium">{t('exportTitle')}</summary>
        <div className="mt-4 space-y-3">
          <p className="text-sm text-muted-foreground">{t('exportHint')}</p>
          <Label htmlFor="package-search">{t('search')}</Label>
          <Input
            id="package-search"
            value={search}
            disabled={busy}
            onChange={(event) => {
              setSearch(event.target.value);
              setPage(1);
              setDashboard('');
            }}
          />
          <Label htmlFor="package-dashboard">{t('dashboard')}</Label>
          <select
            id="package-dashboard"
            className={selectClass}
            value={dashboard}
            disabled={busy || list.isPending}
            onChange={(event) => setDashboard(event.target.value)}
          >
            <option value="">{t('chooseDashboard')}</option>
            {list.data?.items.map((item) => (
              <option key={item.ulid} value={item.ulid}>
                {item.name}
              </option>
            ))}
          </select>
          {list.isError && <p role="alert">{t('failed')}</p>}
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              disabled={page === 1 || busy}
              onClick={() => {
                setPage(page - 1);
                setDashboard('');
              }}
            >
              {t('previous')}
            </Button>
            <Button
              variant="outline"
              disabled={!list.data || page * 20 >= list.data.meta.total || busy}
              onClick={() => {
                setPage(page + 1);
                setDashboard('');
              }}
            >
              {t('next')}
            </Button>
            <Button
              disabled={!dashboard || busy}
              onClick={() =>
                run(async () => {
                  downloadBlob(await solutionsApi.export(dashboard), 'solution.mad-dash.json');
                })
              }
            >
              <Download aria-hidden className="h-4 w-4" />
              {t('download')}
            </Button>
          </div>
        </div>
      </details>
      <div className="space-y-3">
        <h4 className="font-semibold">{t('importTitle')}</h4>
        <p className="text-sm text-muted-foreground">{t('importHint')}</p>
        <Label htmlFor="package-file">{t('file')}</Label>
        <Input
          id="package-file"
          type="file"
          accept=".json,application/json"
          disabled={busy}
          onChange={(event) => {
            const next = event.target.files?.[0] ?? null;
            setFile(next);
            setInfo(null);
            setMapping({});
            setKey('');
            invalidateReview();
            if (!next) return;
            if (next.size > 8 * 1024 * 1024) {
              setError(t('reasons.package_too_large'));
              return;
            }
            run(async () => {
              const inspected = await solutionsApi.inspect(next);
              setInfo(inspected);
              setKey(inspected.key);
            });
          }}
        />
      </div>
      {info && (
        <div className="space-y-4">
          <div className="rounded-lg bg-muted/50 p-4">
            <p className="font-semibold">{info.name}</p>
            <p className="mt-1 text-sm">
              {t('counts', {
                models: t('modelCount', { count: info.counts.models }),
                widgets: t('widgetCount', { count: info.counts.widgets }),
                dashboards: t('dashboardCount', { count: info.counts.dashboards }),
              })}
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="package-key">{t('key')}</Label>
            <Input
              id="package-key"
              value={key}
              disabled={busy}
              onChange={(event) => {
                setKey(event.target.value);
                invalidateReview();
              }}
            />
            <p className="text-xs text-muted-foreground">{t('keyHint')}</p>
          </div>
          <p className="text-sm text-muted-foreground">{t('mappingHint')}</p>
          {info.sources.map((source) => (
            <div key={source.key} className="space-y-2">
              <Label htmlFor={`package-source-${source.key}`}>
                {t('sourceLabel', { name: source.name, engine: source.engine })}
              </Label>
              <select
                id={`package-source-${source.key}`}
                className={selectClass}
                value={mapping[source.key] ?? ''}
                disabled={busy || sources.isPending}
                onChange={(event) => {
                  setMapping({ ...mapping, [source.key]: event.target.value });
                  invalidateReview();
                }}
              >
                <option value="">{t('chooseSource')}</option>
                {sources.data
                  ?.filter((target) => target.engine === source.engine)
                  .map((target) => (
                    <option key={target.ulid} value={target.ulid}>
                      {target.name}
                    </option>
                  ))}
              </select>
            </div>
          ))}
          {sources.isError && (
            <Button variant="outline" onClick={() => void sources.refetch()}>
              {t('common:retry')}
            </Button>
          )}
          <Button
            variant="outline"
            disabled={busy || !mapped || !validKey || !file}
            onClick={() =>
              run(async () => {
                if (!file) return;
                setPreview(null);
                setResult(null);
                setPreview(await solutionsApi.plan(solutionUpload(file, mapping, key)));
              })
            }
          >
            {t('review')}
          </Button>
        </div>
      )}
      {preview && (
        <div className="space-y-3" aria-label={t('reviewTitle')}>
          <h4 className="font-semibold">{t('reviewTitle')}</h4>
          <p className="text-sm text-muted-foreground">{t('reviewHint')}</p>
          <ul className="divide-y rounded-lg border">
            {preview.entries.map((entry) => (
              <li
                key={`${entry.kind}-${entry.key}`}
                className="flex flex-wrap justify-between gap-2 p-3 text-sm"
              >
                <div className="min-w-0">
                  <p className="break-words font-medium">{entry.name}</p>
                  <p className="text-xs text-muted-foreground">{t(`kinds.${entry.kind}`)}</p>
                  {!!entry.changes?.length && (
                    <p className="mt-1 text-xs text-muted-foreground">
                      {t('changed', {
                        fields: entry.changes
                          .map((field) => t(`fields.${field}`, { defaultValue: field }))
                          .join(', '),
                      })}
                    </p>
                  )}
                  {entry.reason && (
                    <p className="mt-1 text-destructive">
                      {t(`reasons.${entry.reason}`, {
                        defaultValue: t('reasons.invalid_definition'),
                      })}
                    </p>
                  )}
                </div>
                <span
                  className={
                    entry.status === 'conflict'
                      ? 'font-medium text-destructive'
                      : 'text-muted-foreground'
                  }
                >
                  {t(`statuses.${entry.status}`)}
                </span>
              </li>
            ))}
          </ul>
          {!preview.canApply && (
            <p role="alert" className="text-sm text-destructive">
              {t('conflicts')}
            </p>
          )}
          {!isAdmin && <p className="text-sm text-muted-foreground">{t('adminOnly')}</p>}
          {isAdmin && (
            <Button
              disabled={busy || !preview.canApply || !!result}
              onClick={() =>
                run(async () => {
                  if (!file) return;
                  try {
                    const applied = await solutionsApi.apply(
                      solutionUpload(file, mapping, key, preview.reviewToken),
                    );
                    setResult(applied);
                    for (const queryKey of [
                      ['dashboards'],
                      ['widgets'],
                      ['datasets'],
                      ['governance'],
                      ['onboarding'],
                    ])
                      await client.invalidateQueries({ queryKey });
                  } catch (caught) {
                    setPreview(null);
                    throw caught;
                  }
                })
              }
            >
              <Upload aria-hidden className="h-4 w-4" />
              {t('apply')}
            </Button>
          )}
        </div>
      )}
      {busy && (
        <p role="status" className="text-sm">
          {t('common:loading')}
        </p>
      )}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      {result && (
        <div
          role="status"
          className="space-y-3 rounded-lg border border-primary/30 bg-primary/5 p-4"
        >
          <p className="font-semibold">{t('success')}</p>
          <p className="text-sm">{t('successHint')}</p>
          <div className="flex flex-wrap gap-2">
            {result.dashboards.map((item) => (
              <Button key={item.ulid} asChild variant="outline">
                <Link to={`/dashboards/${item.ulid}/edit`}>{item.name}</Link>
              </Button>
            ))}
          </div>
        </div>
      )}
    </section>
  );
}
