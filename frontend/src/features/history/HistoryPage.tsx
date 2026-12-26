/**
 * /models/:ulid/versions and /widgets/:ulid/versions — who saved what, and going back.
 *
 * Nothing is ever lost here: going back saves a new version. In a model, `?name=` follows only
 * one metric, field or segment, and going back then brings only it.
 */
import { ArrowLeft, History, Loader2, Undo2, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { relativeTime } from '@/features/dashboards/lib/time';
import { useModelStore } from '@/features/datasets/model-store';
import { useDataset } from '@/features/datasets/queries';
import { BrokenRefs, type BrokenRef } from '@/features/lineage/components/BrokenRefs';
import { useBuilderStore } from '@/features/widgets/builder-store';
import { useWidget } from '@/features/widgets/queries';
import { ApiError } from '@/lib/http';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import {
  useRestoreVersion,
  useVersions,
  type ContentVersion,
  type HistoryOf,
  type VersionChange,
} from './api';

/** The parts of a model that have a name, and so a history of their own. */
const NAMED = ['fields', 'metrics', 'segments'];
const HOWS = ['added', 'changed', 'removed'] as const;

function Changes({
  changes,
  onPick,
}: {
  changes: VersionChange[];
  onPick: ((name: string) => void) | null;
}) {
  const { t } = useTranslation('history');
  const section = (name: string) => t([`sections.${name}`, `semanticCode:sections.${name}`]);

  if (changes.length === 0) return null;
  return (
    <ul className="mt-2 flex flex-col gap-1 text-sm text-muted-foreground">
      {changes.flatMap((change) => {
        const parts = HOWS.filter((how) => change[how]?.length);
        if (parts.length === 0) {
          return <li key={change.section}>{t('changed', { what: section(change.section) })}</li>;
        }
        return parts.map((how) => (
          <li key={change.section + how} className="flex flex-wrap items-center gap-1">
            <span>{t(`how.${how}`, { what: section(change.section) })}</span>
            {change[how]!.map((name) => {
              if (name === '(order)') return <span key={name}>{t('order')}</span>;
              return onPick && NAMED.includes(change.section) ? (
                <button
                  key={name}
                  type="button"
                  title={t('onlyThis', { name })}
                  className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-foreground hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  onClick={() => onPick(name)}
                >
                  {name}
                </button>
              ) : (
                <span key={name} className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">
                  {name}
                </span>
              );
            })}
          </li>
        ));
      })}
    </ul>
  );
}

function RestoreDialog({
  of,
  ulid,
  version,
  name,
  onClose,
}: {
  of: HistoryOf;
  ulid: string;
  version: ContentVersion;
  name: string;
  onClose: () => void;
}) {
  const { t } = useTranslation('history');
  const { t: tErrors } = useTranslation('errors');
  const navigate = useNavigate();
  const restore = useRestoreVersion(of, ulid);
  const error = restore.error instanceof ApiError ? restore.error : null;
  const breaks =
    error?.code === 'version.breaks' ? (error.details?.consequences as BrokenRef[]) : null;

  const confirm = () =>
    restore.mutate(
      {
        version: version.version,
        ...(name ? { name } : {}),
        ...(breaks ? { anyway: true } : {}),
      },
      {
        onSuccess: () => {
          // The draft of the editor was made of what is no longer the current version.
          if (of === 'datasets') useModelStore.getState().init();
          else useBuilderStore.getState().init({ kind: 'sql' });
          toast.success(t('restored', { version: version.version }));
          void navigate(of === 'datasets' ? `/models/${ulid}` : `/widgets/${ulid}/edit`);
        },
      },
    );

  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            {name
              ? t('confirm.titleOne', { name, version: version.version })
              : t('confirm.title', { version: version.version })}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t(breaks ? 'confirm.breaks' : 'confirm.description')}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {breaks && <BrokenRefs broken={breaks} />}
        {restore.isError && !breaks && (
          <p role="alert" className="text-sm text-destructive">
            {tErrors(error?.code ?? 'http.unexpected', {
              defaultValue: error?.message ?? tErrors('http.unexpected'),
            })}
          </p>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={restore.isPending}>{t('common:cancel')}</AlertDialogCancel>
          <AlertDialogAction
            disabled={restore.isPending}
            onClick={(event) => {
              event.preventDefault();
              confirm();
            }}
          >
            {restore.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
            {t(breaks ? 'confirm.anyway' : 'confirm.action')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

export function HistoryPage({ of }: { of: HistoryOf }) {
  const { ulid = '' } = useParams();
  const { t, i18n } = useTranslation('history');
  const [params, setParams] = useSearchParams();
  const [target, setTarget] = useState<ContentVersion | null>(null);
  const isModel = of === 'datasets';
  const name = isModel ? (params.get('name') ?? '') : '';
  const dataset = useDataset(isModel ? ulid : undefined);
  const widget = useWidget(isModel ? undefined : ulid);
  const subject = isModel ? dataset.data : widget.data;
  const canEdit = subject !== undefined && subject.permissions?.canEdit !== false;
  const query = useVersions(of, ulid, name);
  const versions = query.data?.pages.flatMap((page) => page.data) ?? [];
  const follow = (next: string) => setParams(next ? { name: next } : {}, { replace: true });

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-4">
      <Button variant="ghost" size="sm" asChild className="self-start">
        <Link to={isModel ? `/models/${ulid}?tab=metrics` : `/widgets/${ulid}/edit`}>
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('back')}
        </Link>
      </Button>
      <header className="flex flex-col gap-1">
        <h1 className="break-words text-xl font-semibold">
          {subject ? t('title', { name: subject.name }) : t('open')}
        </h1>
        <p className="text-sm text-muted-foreground">{t('description')}</p>
      </header>
      {name && (
        <p className="flex flex-wrap items-center gap-2 text-sm">
          {t('only')}
          <Badge variant="secondary" className="font-mono">
            {name}
          </Badge>
          <Button variant="ghost" size="sm" onClick={() => follow('')}>
            <X aria-hidden className="h-4 w-4" />
            {t('showAll')}
          </Button>
        </p>
      )}

      {query.isPending && <Skeleton className="h-40 w-full" />}
      {query.isError && (
        <div role="alert" className="flex flex-col items-start gap-3 text-sm">
          <p className="text-destructive">{t('failed')}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.isSuccess && versions.length === 0 && (
        <EmptyState icon={History} title={t(name ? 'emptyName' : 'empty', { name })} />
      )}
      <ol className="flex flex-col gap-2">
        {versions.map((version) => (
          <li key={version.version} className="rounded-lg border border-border p-4">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-semibold">{t('version', { version: version.version })}</span>
              {version.current && <Badge>{t('current')}</Badge>}
              {version.restoredFrom !== null && (
                <Badge variant="outline">{t('from', { version: version.restoredFrom })}</Badge>
              )}
              <span className="text-sm text-muted-foreground">
                {version.createdBy?.name ?? t('nobody')} ·{' '}
                <time
                  dateTime={version.createdAt ?? undefined}
                  title={
                    version.createdAt
                      ? new Date(version.createdAt).toLocaleString(i18n.language)
                      : undefined
                  }
                >
                  {relativeTime(version.createdAt, i18n.language)}
                </time>
              </span>
              {canEdit && !version.current && (
                <Button
                  variant="outline"
                  size="sm"
                  className="ml-auto"
                  aria-label={t('restoreLabel', { version: version.version })}
                  onClick={() => setTarget(version)}
                >
                  <Undo2 aria-hidden className="h-4 w-4" />
                  {t('restore')}
                </Button>
              )}
            </div>
            {version.version === 1 && (
              <p className="mt-2 text-sm text-muted-foreground">{t('created')}</p>
            )}
            <Changes changes={version.changes} onPick={isModel ? follow : null} />
          </li>
        ))}
      </ol>
      {query.hasNextPage && (
        <Button
          variant="outline"
          className="self-center"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {t('more')}
        </Button>
      )}
      {target && (
        <RestoreDialog
          of={of}
          ulid={ulid}
          version={target}
          name={name}
          onClose={() => setTarget(null)}
        />
      )}
    </div>
  );
}

export const ModelHistoryPage = () => <HistoryPage of="datasets" />;
export const WidgetHistoryPage = () => <HistoryPage of="widgets" />;
