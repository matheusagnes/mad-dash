/**
 * "The assistant knows where you are" — a muted line above the composer.
 *
 * The context itself is already sent with every turn; this only makes it
 * VISIBLE, because an assistant that silently resolves "este dashboard" is
 * indistinguishable from one that guessed.
 *
 * Names come from the TanStack cache FIRST (the dashboard/model page the user
 * is looking at has already fetched them, so the chip is instant and costs no
 * request) and fall back to a fetch keyed the SAME way, which then also warms
 * that page's cache. While a name is in flight the chip shows the generic page
 * label rather than flashing an empty quote.
 */
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Database,
  LayoutDashboard,
  LayoutGrid,
  Settings,
  Sparkles,
  Table2,
  type LucideIcon,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { dashboardsApi } from '@/features/dashboards/api';
import { dashboardKeys } from '@/features/dashboards/queries';
import { datasetsApi } from '@/features/datasets/api';
import { datasetKeys } from '@/features/datasets/queries';
import { widgetsApi } from '@/features/widgets/api';
import { widgetKeys } from '@/features/widgets/queries';
import type { ChatContext } from '../api';
import type { Dashboard } from '@/features/dashboards/types';

const PAGE_ICONS: Record<string, LucideIcon> = {
  dashboards: LayoutDashboard,
  widgets: LayoutGrid,
  models: Table2,
  connections: Database,
  settings: Settings,
};

/** Route → the generic label used when nothing more specific is known. */
export function pageSegment(route: string): string {
  const segment = route.split('/').filter(Boolean)[0] ?? '';
  return segment in PAGE_ICONS ? segment : 'home';
}

export function pageLabelKey(route: string): string {
  return `assistant:context.pages.${pageSegment(route)}`;
}

function Chip({ icon: Icon, text }: { icon: LucideIcon; text: string }) {
  return (
    <span className="flex min-w-0 items-center gap-1" title={text}>
      <Icon className="h-3 w-3 shrink-0" aria-hidden />
      <span className="truncate">{text}</span>
    </span>
  );
}

function DashboardChip({ ulid }: { ulid: string }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  // Keyed like the VIEW page, seeded from the EDIT page's draft: the two are
  // different documents but carry the same name, so the editor's cache spares
  // the chip a request it would otherwise make on every dashboard edit.
  const { data } = useQuery({
    queryKey: dashboardKeys.one(ulid),
    queryFn: () => dashboardsApi.get(ulid),
    initialData: () => queryClient.getQueryData<Dashboard>(dashboardKeys.draft(ulid)),
    initialDataUpdatedAt: () => queryClient.getQueryState(dashboardKeys.draft(ulid))?.dataUpdatedAt,
    staleTime: 60_000,
    retry: false,
  });

  return (
    <Chip
      icon={LayoutDashboard}
      text={
        data?.name
          ? t('assistant:context.dashboard', { name: data.name })
          : t('assistant:context.pages.dashboards')
      }
    />
  );
}

function DatasetChip({ ulid }: { ulid: string }) {
  const { t } = useTranslation();
  const { data } = useQuery({
    queryKey: datasetKeys.detail(ulid),
    queryFn: () => datasetsApi.get(ulid),
    staleTime: 60_000,
    retry: false,
  });

  return (
    <Chip
      icon={Table2}
      text={
        data?.name
          ? t('assistant:context.dataset', { name: data.name })
          : t('assistant:context.pages.models')
      }
    />
  );
}

function WidgetChip({ ulid }: { ulid: string }) {
  const { t } = useTranslation();
  const { data } = useQuery({
    queryKey: widgetKeys.detail(ulid),
    queryFn: () => widgetsApi.get(ulid),
    staleTime: 60_000,
    retry: false,
  });

  return (
    <Chip
      icon={LayoutGrid}
      text={
        data?.name
          ? t('assistant:context.widget', { name: data.name })
          : t('assistant:context.pages.widgets')
      }
    />
  );
}

/**
 * The primary anchor (dashboard > dataset > plain page), plus the focused
 * widget when a dashboard cell handed one over. Two chips at most — this is a
 * status line, not a breadcrumb trail.
 */
export function ContextChip({ context }: { context: ChatContext | null }) {
  const { t } = useTranslation();

  if (context === null) return null;

  const PageIcon = PAGE_ICONS[pageSegment(context.route)] ?? Sparkles;

  return (
    <p
      className="flex min-w-0 items-center gap-2 px-1 pb-1 text-[10px] text-muted-foreground"
      aria-label={t('assistant:context.label')}
      data-testid="assistant-context-chip"
    >
      {context.dashboardUlid !== undefined ? (
        <DashboardChip ulid={context.dashboardUlid} />
      ) : context.datasetUlid !== undefined ? (
        <DatasetChip ulid={context.datasetUlid} />
      ) : (
        <Chip icon={PageIcon} text={t(pageLabelKey(context.route))} />
      )}
      {context.widgetUlid !== undefined && <WidgetChip ulid={context.widgetUlid} />}
    </p>
  );
}
