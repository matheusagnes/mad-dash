/**
 * /primeiros-passos — the first-run flow.
 *
 * The promise it has to keep: a fresh self-hosted install goes from "empty
 * studio" to "a dashboard with real numbers" in under a minute, without
 * reading anything first.
 *
 * Design constraints, all of them load-bearing:
 *  - EVERY step is skippable ("pular por agora" never asks twice) and the
 *    whole flow is resumable — the server derives step completion from the
 *    workspace itself, so a user who wandered off and built a connection by
 *    hand comes back to a checklist that agrees with what they see;
 *  - the sample data is a REAL SQLite database with fictional small-business
 *    records: everything downstream — introspection, models,
 *    X-ray, caching — behaves exactly as it will against a warehouse;
 *  - "gerar um dashboard automaticamente" CALLS the X-ray endpoint the browse
 *    feature owns; nothing about the planner is reimplemented here.
 */
import {
  ArrowRight,
  Cable,
  Database,
  FileSpreadsheet,
  Loader2,
  Sparkles,
  Table2,
  UserPlus,
} from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { useGenerateXray, useBrowseTables } from '@/features/browse/queries';
import { xrayLabels } from '@/features/browse/lib/labels';
import { useDatasets } from '@/features/datasets/queries';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { CsvUploadDialog } from '@/features/uploads/components/CsvUploadDialog';
import { toast } from '@/shared/ui/sonner';
import { IntentChoice } from '../components/IntentChoice';
import { StepCard } from '../components/StepCard';
import {
  useCompleteOnboardingStep,
  useLoadSampleData,
  useOnboarding,
  useSkipOnboarding,
  useStartOnboarding,
} from '../queries';
import { ONBOARDING_STEPS, type OnboardingStep } from '../types';

function message(error: unknown, fallback: string): string {
  if (error instanceof ApiError) return error.message;
  return error instanceof Error ? error.message : fallback;
}

type DashboardSource = {
  key: string;
  label: string;
  target: { dataset: string } | { datasource: string; table: string };
};

export function SetupPage() {
  const { t } = useTranslation('onboarding');
  const { t: tXray } = useTranslation('xray');
  const navigate = useNavigate();

  const snapshot = useOnboarding();
  const start = useStartOnboarding();
  const complete = useCompleteOnboardingStep();
  const skip = useSkipOnboarding();
  const sample = useLoadSampleData();
  const xray = useGenerateXray();

  // Opening the flow is what silences the prompt for good — server-side, per
  // member per workspace. Fired once, on mount, and never again.
  const started = snapshot.data?.startedAt ?? null;
  const startMutate = start.mutate;
  useEffect(() => {
    if (snapshot.isSuccess && started === null && !start.isPending && start.isIdle) {
      startMutate();
    }
  }, [snapshot.isSuccess, started, start.isPending, start.isIdle, startMutate]);

  const data = snapshot.data;
  const done = data?.done;

  /** Which step the page has expanded. Follows the server until the user picks. */
  const [openStep, setOpenStep] = useState<OnboardingStep | null>(null);
  // `nextStep` is null only when everything is done, and undefined only while
  // the snapshot is in flight. Those two cases need OPPOSITE defaults: a page
  // that opens on its last step before it has loaded tells a brand-new user
  // they are nearly finished.
  const current: OnboardingStep =
    openStep ?? data?.nextStep ?? (data === undefined ? 'connect' : 'invite');

  const [uploadOpen, setUploadOpen] = useState(false);
  const [sourceSearch, setSourceSearch] = useState('');
  const [sourcePage, setSourcePage] = useState(1);
  const [selectedSource, setSelectedSource] = useState<DashboardSource | null>(null);
  const models = useDatasets();
  const tables = useBrowseTables({ page: sourcePage, q: sourceSearch });
  const sources = useMemo<DashboardSource[]>(
    () => [
      ...(models.data ?? [])
        .filter((model) => model.name.toLowerCase().includes(sourceSearch.toLowerCase()))
        .map((model) => ({
          key: `model:${model.ulid}`,
          label: `${model.name} · ${model.dataSource?.name ?? t('source.model')}`,
          target: { dataset: model.ulid },
        })),
      ...(tables.data?.tables ?? []).flatMap((table) =>
        table.dataSource.ulid
          ? [
              {
                key: JSON.stringify([table.dataSource.ulid, table.name]),
                label: `${table.displayName || table.name} · ${table.dataSource.name}`,
                target: { datasource: table.dataSource.ulid, table: table.name },
              },
            ]
          : [],
      ),
    ],
    [models.data, tables.data, sourceSearch, t],
  );
  const canGenerate = selectedSource !== null;

  const onSample = () => {
    sample.mutate(undefined, {
      onSuccess: (result) => {
        toast.success(
          result.created ? t('steps.connect.sampleDone') : t('steps.connect.sampleAlready'),
        );
        void navigate(`/dashboards/${result.dashboard.ulid}`);
      },
      onError: (error) => toast.error(message(error, t('steps.connect.sampleFailed'))),
    });
  };

  const onGenerate = () => {
    if (selectedSource === null) return;
    const payload = {
      ...selectedSource.target,
      name: tXray('generatedName', { table: selectedSource.label }),
    };

    xray.mutate(
      { ...payload, labels: xrayLabels(tXray) },
      {
        onSuccess: (result) => {
          complete.mutate('dashboard');
          toast.success(tXray('done'));
          void navigate(`/dashboards/${result.dashboardUlid}`);
        },
        onError: (error) => toast.error(message(error, tXray('failed'))),
      },
    );
  };

  const onSkip = () => {
    skip.mutate(undefined, {
      onSuccess: () => {
        toast.success(t('skipped'));
        void navigate('/dashboards');
      },
    });
  };

  /**
   * Progress is an OUTCOME count, never a click count.
   *
   * The server already answers with the truth — `done[step]` is
   * `hasDataSource` / `hasDashboard` / `memberCount > 1`, ORed with a step the
   * flow itself recorded — but the page used to mark a step complete the
   * moment its link was CLICKED. A fresh workspace could therefore read
   * "2 de 3" with nothing in it, directly contradicting the step below saying
   * "conecte um banco". Only an action that actually produces the outcome
   * records a step now: loading the sample warehouse (which really does mint a
   * connection) and generating the X-ray dashboard (which really does create a
   * dashboard). Everything else is derived.
   */
  const doneCount = ONBOARDING_STEPS.filter((step) => done?.[step] === true).length;

  return (
    <div className="mx-auto flex max-w-2xl flex-col gap-5">
      <header className="flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1">
          <h1 className="text-xl font-bold text-foreground">{t('title')}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        <Button variant="ghost" onClick={onSkip} disabled={skip.isPending}>
          {t('skip')}
        </Button>
      </header>

      <IntentChoice
        snapshot={snapshot}
        starting={start.isPending || (started === null && start.isIdle)}
      />

      <div
        className="flex items-center gap-3"
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={ONBOARDING_STEPS.length}
        aria-valuenow={doneCount}
        aria-label={t('progress', { done: doneCount, total: ONBOARDING_STEPS.length })}
      >
        <span className="h-1.5 flex-1 overflow-hidden rounded-full bg-secondary">
          <span
            className="block h-full rounded-full bg-primary transition-[width] duration-300"
            style={{ width: `${(doneCount / ONBOARDING_STEPS.length) * 100}%` }}
          />
        </span>
        <span className="shrink-0 text-xs font-medium text-muted-foreground">
          {t('progress', { done: doneCount, total: ONBOARDING_STEPS.length })}
        </span>
      </div>

      {/* ---- 1. connect ---- */}
      <StepCard
        index={1}
        title={t('steps.connect.title')}
        why={t('steps.connect.why')}
        done={done?.connect === true}
        current={current === 'connect'}
        onOpen={() => setOpenStep('connect')}
      >
        <div className="flex flex-wrap gap-2">
          <Button onClick={() => setUploadOpen(true)}>
            <FileSpreadsheet className="h-4 w-4" /> {t('steps.connect.csv')}
          </Button>
          {/* No complete.mutate here: OPENING the connection form is not
              connecting a database. The step ticks when `facts.hasDataSource`
              says one exists — see the note above `doneCount`. */}
          <Button asChild variant="outline">
            <Link to="/connections/new">
              <Cable className="h-4 w-4" /> {t('steps.connect.action')}
            </Link>
          </Button>
          <Button variant="outline" onClick={onSample} disabled={sample.isPending}>
            {sample.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Database className="h-4 w-4" />
            )}
            {data?.facts.sampleData === true
              ? t('steps.connect.sampleReload')
              : t('steps.connect.sample')}
          </Button>
        </div>
        <p className="text-xs text-muted-foreground">{t('steps.connect.sampleHint')}</p>
      </StepCard>

      {/* ---- 2. dashboard ---- */}
      <StepCard
        index={2}
        title={t('steps.dashboard.title')}
        why={t('steps.dashboard.why')}
        done={done?.dashboard === true}
        current={current === 'dashboard'}
        onOpen={() => setOpenStep('dashboard')}
      >
        <div className="space-y-2">
          <Label htmlFor="onboarding-source-search">{t('source.search')}</Label>
          <Input
            id="onboarding-source-search"
            value={sourceSearch}
            onChange={(event) => {
              setSourceSearch(event.target.value);
              setSourcePage(1);
            }}
          />
          <Label htmlFor="onboarding-source">{t('source.label')}</Label>
          <select
            id="onboarding-source"
            className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm"
            value={selectedSource?.key ?? ''}
            disabled={xray.isPending}
            onChange={(event) => {
              setSelectedSource(
                sources.find((source) => source.key === event.target.value) ?? null,
              );
            }}
          >
            <option value="">{t('source.placeholder')}</option>
            {selectedSource && !sources.some((source) => source.key === selectedSource.key) && (
              <option value={selectedSource.key}>{selectedSource.label}</option>
            )}
            {sources.map((source) => (
              <option key={source.key} value={source.key}>
                {source.label}
              </option>
            ))}
          </select>
          <p className="text-xs text-muted-foreground">{t('source.hint')}</p>
          {(tables.isError || models.isError) && (
            <p role="alert" className="text-sm text-destructive">
              {t('source.error')}{' '}
              <Button
                variant="link"
                onClick={() => {
                  void tables.refetch();
                  void models.refetch();
                }}
              >
                {t('common:retry')}
              </Button>
            </p>
          )}
          {(tables.data?.meta.total ?? 0) > (tables.data?.meta.perPage ?? 25) && (
            <div className="flex items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={sourcePage <= 1 || tables.isFetching}
                onClick={() => setSourcePage((page) => page - 1)}
              >
                {t('source.previous')}
              </Button>
              <span className="text-xs">{t('source.page', { page: sourcePage })}</span>
              <Button
                variant="outline"
                size="sm"
                disabled={
                  sourcePage * (tables.data?.meta.perPage ?? 25) >=
                    (tables.data?.meta.total ?? 0) || tables.isFetching
                }
                onClick={() => setSourcePage((page) => page + 1)}
              >
                {t('source.next')}
              </Button>
            </div>
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button onClick={onGenerate} disabled={!canGenerate || xray.isPending}>
            {xray.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Sparkles className="h-4 w-4" />
            )}
            {t('steps.dashboard.action')}
          </Button>
          <Button variant="outline" asChild>
            <Link to="/browse">
              <Table2 className="h-4 w-4" /> {t('steps.dashboard.pick')}
            </Link>
          </Button>
        </div>
        <p className="text-xs text-muted-foreground">
          {canGenerate
            ? t('steps.dashboard.hint')
            : sources.length > 0
              ? t('source.hint')
              : t('steps.dashboard.needsData')}
        </p>
        {xray.isPending && (
          <p className="flex items-center gap-2 text-xs text-muted-foreground" role="status">
            <Loader2 aria-hidden className="h-3.5 w-3.5 animate-spin" /> {tXray('progress')}
          </p>
        )}
      </StepCard>

      {/* ---- 3. invite (optional) ---- */}
      <StepCard
        index={3}
        title={t('steps.invite.title')}
        why={t('steps.invite.why')}
        done={done?.invite === true}
        current={current === 'invite'}
        optional
        onOpen={() => setOpenStep('invite')}
      >
        <div className="flex flex-wrap gap-2">
          {/* Same rule: walking to the members screen is not inviting anyone.
              The step ticks when the workspace has a second member. */}
          <Button variant="outline" asChild>
            <Link to="/settings">
              <UserPlus className="h-4 w-4" /> {t('steps.invite.action')}
            </Link>
          </Button>
          <Button variant="ghost" asChild>
            <Link to="/dashboards">
              {t('finish')} <ArrowRight className="h-4 w-4" />
            </Link>
          </Button>
        </div>
      </StepCard>

      {data?.requiredDone === true && (
        <p className="text-center text-sm text-muted-foreground">
          {t('done.description')}{' '}
          <Link to="/dashboards" className="font-medium text-primary hover:underline">
            {t('done.action')}
          </Link>
        </p>
      )}
      {uploadOpen && (
        <CsvUploadDialog
          open
          onOpenChange={setUploadOpen}
          onUploaded={(result) => {
            setSelectedSource({
              key: JSON.stringify([result.dataSource.ulid, result.table]),
              label: result.table,
              target: { datasource: result.dataSource.ulid, table: result.table },
            });
            setOpenStep('dashboard');
          }}
        />
      )}
    </div>
  );
}
