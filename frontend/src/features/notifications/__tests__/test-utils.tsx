import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import type { DashboardFilterDef } from '@/features/dashboards/types';
import type {
  DashboardSubscription,
  NotificationChannel,
  RecipientGroup,
  WidgetAlert,
} from '../types';

// jsdom has no ResizeObserver; Radix dialogs expect one.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

/**
 * Fresh QueryClient (no retries). i18n uses the app's global instance.
 *
 * The MemoryRouter is not decoration: these panels live inside the studio's
 * router, and their delete dialogs carry the shared TrashNotice — a <Link> to
 * the trash — which throws outside a router context.
 */
export function renderWithProviders(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return {
    queryClient,
    ...render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>{ui}</MemoryRouter>
      </QueryClientProvider>,
    ),
  };
}

export const DASH_ULID = '01jd0000000000000000dash01';
export const WIDGET_ULID = '01jd0000000000000000widg01';
export const CHANNEL_ULID = '01jd0000000000000000chan01';

export function makeChannel(overrides: Partial<NotificationChannel> = {}): NotificationChannel {
  return {
    ulid: CHANNEL_ULID,
    type: 'slack',
    name: '#vendas',
    enabled: true,
    summary: 'hooks.slack.com',
    hasSecret: false,
    recipients: [],
    recipientCount: 0,
    lastDeliveryAt: null,
    lastError: null,
    lastErrorAt: null,
    createdAt: '2026-08-16T10:00:00+00:00',
    updatedAt: '2026-08-16T10:00:00+00:00',
    ...overrides,
  };
}

/**
 * Default handler for the org-wide channel list.
 *
 * Every notification form now mounts a ChannelPicker, so the request fires in
 * suites that are not about channels at all — and MSW is configured to ERROR
 * on an unhandled request. Passing this to setupTestServer() as a default keeps
 * those suites honest without each of them having to know about channels.
 */
export function channelsHandler(channels: NotificationChannel[] = []) {
  return http.get('*/api/v1/notification-channels', () => HttpResponse.json({ data: channels }));
}

/** The groups that every form asks for. */
export function groupsHandler(groups: RecipientGroup[] = []) {
  return http.get('*/api/v1/recipient-groups', () => HttpResponse.json({ data: groups }));
}

/** The dashboard of a subscription, for the filters that the form offers. */
export function dashboardHandler(filters: DashboardFilterDef[] = []) {
  return http.get(`*/api/v1/dashboards/${DASH_ULID}`, () =>
    HttpResponse.json({ data: { ulid: DASH_ULID, name: 'Vendas', filters } }),
  );
}

export function makeSubscription(
  overrides: Partial<DashboardSubscription> = {},
): DashboardSubscription {
  return {
    ulid: '01jd00000000000000000sub01',
    mode: 'digest',
    insight: { drill: true },
    recipients: ['ana@example.com'],
    channels: [],
    groups: [],
    attachments: [],
    filters: {},
    charts: true,
    onlyWithRows: false,
    subject: null,
    replyTo: null,
    summary: null,
    scheduleKind: 'daily',
    hour: 8,
    weekday: null,
    monthday: null,
    timezone: 'America/Sao_Paulo',
    enabled: true,
    lastSentAt: null,
    nextRunAt: '2026-08-17T11:00:00+00:00',
    createdAt: '2026-08-16T10:00:00+00:00',
    updatedAt: '2026-08-16T10:00:00+00:00',
    ...overrides,
  };
}

export function makeAlert(overrides: Partial<WidgetAlert> = {}): WidgetAlert {
  return {
    ulid: '01jd0000000000000000alrt01',
    metricPath: 'revenue',
    operator: 'gt',
    threshold: 1000,
    aggregation: 'max',
    recipients: ['ops@example.com'],
    channels: [],
    groups: [],
    schedule: {
      kind: 'minutes',
      every: 15,
      hour: 0,
      weekday: null,
      monthday: null,
      timezone: 'UTC',
    },
    nextCheckAt: '2026-08-16T10:15:00+00:00',
    cooldownMinutes: 60,
    once: false,
    attachments: [],
    summary: null,
    enabled: true,
    lastTriggeredAt: null,
    lastValue: null,
    createdAt: '2026-08-16T10:00:00+00:00',
    updatedAt: '2026-08-16T10:00:00+00:00',
    ...overrides,
  };
}
