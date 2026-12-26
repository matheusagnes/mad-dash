// REST client for notifications. Two sibling resources with the same shape:
// subscriptions hang off a dashboard, alerts off a widget.
import { api } from '@/lib/http';
import type {
  Following,
  FollowingPayload,
  Notices,
  OwnAlert,
  OwnAlertPayload,
  AlertCondition,
  AlertPreview,
  AlertPayload,
  ChannelPayload,
  ChannelTestResult,
  ChannelWithSecret,
  DashboardSubscription,
  NotificationChannel,
  RecipientGroup,
  Said,
  SubscriptionPayload,
  WidgetAlert,
  WhatsAppDetails,
  WhatsAppTemplates,
} from './types';

/**
 * Subscription payloads carry the delivery `mode` (`digest` | `insight`) and
 * the `insight` knobs on every write — the server keeps both, so flipping a
 * schedule to the AI report and back never loses what was configured.
 */
export const subscriptionsApi = {
  list: (dashboardUlid: string) =>
    api.get<DashboardSubscription[]>(`/api/v1/dashboards/${dashboardUlid}/subscriptions`),

  create: (dashboardUlid: string, payload: SubscriptionPayload) =>
    api.post<DashboardSubscription>(`/api/v1/dashboards/${dashboardUlid}/subscriptions`, payload),

  update: (dashboardUlid: string, ulid: string, payload: Partial<SubscriptionPayload>) =>
    api.patch<DashboardSubscription>(
      `/api/v1/dashboards/${dashboardUlid}/subscriptions/${ulid}`,
      payload,
    ),

  /** With everything as the schedule would. The answer comes before it is sent. */
  send: (dashboardUlid: string, ulid: string) =>
    api.post<DashboardSubscription>(
      `/api/v1/dashboards/${dashboardUlid}/subscriptions/${ulid}/send`,
    ),

  /** What the summary would say now, and the names that it may have. Nothing is stored. */
  summary: (
    dashboardUlid: string,
    asked: { summary: string; filters: Record<string, string>; customerUlid?: string },
  ) => api.post<Said>(`/api/v1/dashboards/${dashboardUlid}/subscriptions/summary`, asked),

  remove: (dashboardUlid: string, ulid: string) =>
    api.delete<null>(`/api/v1/dashboards/${dashboardUlid}/subscriptions/${ulid}`),
};

export const alertsApi = {
  preview: (widgetUlid: string, condition?: AlertCondition & { summary?: string }) =>
    api.post<AlertPreview>(`/api/v1/widgets/${widgetUlid}/alerts/preview`, condition ?? {}),

  list: (widgetUlid: string) => api.get<WidgetAlert[]>(`/api/v1/widgets/${widgetUlid}/alerts`),

  create: (widgetUlid: string, payload: AlertPayload) =>
    api.post<WidgetAlert>(`/api/v1/widgets/${widgetUlid}/alerts`, payload),

  update: (widgetUlid: string, ulid: string, payload: Partial<AlertPayload>) =>
    api.patch<WidgetAlert>(`/api/v1/widgets/${widgetUlid}/alerts/${ulid}`, payload),

  remove: (widgetUlid: string, ulid: string) =>
    api.delete<null>(`/api/v1/widgets/${widgetUlid}/alerts/${ulid}`),
};

/** What a reader asked to be told of one dashboard, by email and only to them. */
export const noticesApi = {
  of: (dashboard: string) => api.get<Notices>(noticesOf(dashboard)),

  metrics: (dashboard: string, widget: string) =>
    api.get<{ metrics: string[]; dateMetrics: string[] }>(
      `${noticesOf(dashboard)}/cards/${widget}`,
    ),

  follow: (dashboard: string, payload: FollowingPayload) =>
    api.put<Following>(`${noticesOf(dashboard)}/subscription`, payload),

  unfollow: (dashboard: string) => api.delete<null>(`${noticesOf(dashboard)}/subscription`),

  add: (dashboard: string, payload: OwnAlertPayload) =>
    api.post<OwnAlert>(`${noticesOf(dashboard)}/alerts`, payload),

  turn: (dashboard: string, ulid: string, enabled: boolean) =>
    api.patch<OwnAlert>(`${noticesOf(dashboard)}/alerts/${ulid}`, { enabled }),

  remove: (dashboard: string, ulid: string) =>
    api.delete<null>(`${noticesOf(dashboard)}/alerts/${ulid}`),
};

const noticesOf = (dashboard: string) => `/api/v1/dashboards/${dashboard}/notices`;

/**
 * Channels are ORGANIZATION-level, not per dashboard/widget — hence a flat
 * resource. Reading is open to every member (the pickers need it); writing and
 * test-sending are admin-only server-side.
 */
export const channelsApi = {
  groups: () => api.get<RecipientGroup[]>('/api/v1/recipient-groups'),

  list: () => api.get<NotificationChannel[]>('/api/v1/notification-channels'),

  create: (payload: ChannelPayload) =>
    api.post<ChannelWithSecret>('/api/v1/notification-channels', payload),

  update: (ulid: string, payload: Partial<ChannelPayload>) =>
    api.patch<ChannelWithSecret>(`/api/v1/notification-channels/${ulid}`, payload),

  remove: (ulid: string) => api.delete<null>(`/api/v1/notification-channels/${ulid}`),

  whatsapp: (ulid: string) =>
    api.get<WhatsAppDetails>(`/api/v1/notification-channels/${ulid}/whatsapp`),

  whatsappTemplates: (of: { channel?: string; business: string; token: string }) =>
    api.post<WhatsAppTemplates>('/api/v1/notification-channels/whatsapp/templates', of),

  /** Real delivery. Resolves with `{ok:false}` on a failed send — not a throw. */
  test: (ulid: string) => api.post<ChannelTestResult>(`/api/v1/notification-channels/${ulid}/test`),
};
