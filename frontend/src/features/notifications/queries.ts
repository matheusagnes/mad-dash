// TanStack Query bindings for notifications.
//
// Both resources are scoped to their parent (a dashboard's subscriptions, a
// widget's alerts) and every mutation invalidates exactly that list — the
// server recomputes derived fields (`nextRunAt`, `lastValue`) on write, so
// optimistic cache patching would show stale derivations.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { alertsApi, channelsApi, noticesApi, subscriptionsApi } from './api';
import type { AlertCondition, ChannelPayload, AlertPayload, SubscriptionPayload } from './types';

export const subscriptionKeys = {
  all: ['subscriptions'] as const,
  list: (dashboardUlid: string) => ['subscriptions', dashboardUlid] as const,
};

export const alertKeys = {
  all: ['alerts'] as const,
  list: (widgetUlid: string) => ['alerts', widgetUlid] as const,
  metrics: (widgetUlid: string) => ['alert-metrics', widgetUlid] as const,
};

export const noticeKeys = {
  of: (dashboard: string) => ['notices', dashboard] as const,
  metrics: (dashboard: string, widget: string) => ['notices', dashboard, 'card', widget] as const,
};

export const channelKeys = {
  all: ['notification-channels'] as const,
};

// ---- what a reader asked for themselves -----------------------------------

export const useNotices = (dashboard: string) =>
  useQuery({ queryKey: noticeKeys.of(dashboard), queryFn: () => noticesApi.of(dashboard) });

export const useNoticeMetrics = (dashboard: string, widget: string) =>
  useQuery({
    queryKey: noticeKeys.metrics(dashboard, widget),
    queryFn: () => noticesApi.metrics(dashboard, widget),
    enabled: widget !== '',
  });

export function useNoticeChange<T>(dashboard: string, change: (value: T) => Promise<unknown>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: change,
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: noticeKeys.of(dashboard), exact: true }),
  });
}

export function useRecipientGroups() {
  return useQuery({ queryKey: ['recipient-groups'], queryFn: channelsApi.groups });
}

// ---- subscriptions ---------------------------------------------------------

export function useSubscriptions(dashboardUlid: string, enabled = true) {
  return useQuery({
    queryKey: subscriptionKeys.list(dashboardUlid),
    queryFn: () => subscriptionsApi.list(dashboardUlid),
    enabled: enabled && dashboardUlid !== '',
    refetchInterval: enabled ? 30_000 : false,
    refetchIntervalInBackground: false,
  });
}

export function useCreateSubscription(dashboardUlid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: SubscriptionPayload) => subscriptionsApi.create(dashboardUlid, payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: subscriptionKeys.list(dashboardUlid) });
    },
  });
}

export function useUpdateSubscription(dashboardUlid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, payload }: { ulid: string; payload: Partial<SubscriptionPayload> }) =>
      subscriptionsApi.update(dashboardUlid, ulid, payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: subscriptionKeys.list(dashboardUlid) });
    },
  });
}

export function useSendSubscription(dashboardUlid: string) {
  const queryClient = useQueryClient();
  const refresh = () =>
    void queryClient.invalidateQueries({ queryKey: subscriptionKeys.list(dashboardUlid) });
  return useMutation({
    mutationFn: (ulid: string) => subscriptionsApi.send(dashboardUlid, ulid),
    onSuccess: () => {
      refresh();
      // How it went is there a moment later; after that the list asks by itself.
      setTimeout(refresh, 4_000);
    },
  });
}

export function useDeleteSubscription(dashboardUlid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => subscriptionsApi.remove(dashboardUlid, ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: subscriptionKeys.list(dashboardUlid) });
    },
  });
}

// ---- alerts ----------------------------------------------------------------

export function useAlertMetrics(widgetUlid: string, enabled: boolean) {
  return useQuery({
    queryKey: alertKeys.metrics(widgetUlid),
    queryFn: () => alertsApi.preview(widgetUlid),
    enabled: enabled && widgetUlid !== '',
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
}

export function usePreviewAlert(widgetUlid: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (condition: AlertCondition) => alertsApi.preview(widgetUlid, condition),
    onSuccess: (result) => client.setQueryData(alertKeys.metrics(widgetUlid), result),
  });
}

export function useAlerts(widgetUlid: string, enabled = true) {
  return useQuery({
    queryKey: alertKeys.list(widgetUlid),
    queryFn: () => alertsApi.list(widgetUlid),
    refetchInterval: enabled ? 30_000 : false,
    refetchIntervalInBackground: false,
    enabled: enabled && widgetUlid !== '',
  });
}

export function useCreateAlert(widgetUlid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: AlertPayload) => alertsApi.create(widgetUlid, payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: alertKeys.list(widgetUlid) });
    },
  });
}

export function useUpdateAlert(widgetUlid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, payload }: { ulid: string; payload: Partial<AlertPayload> }) =>
      alertsApi.update(widgetUlid, ulid, payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: alertKeys.list(widgetUlid) });
    },
  });
}

export function useDeleteAlert(widgetUlid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => alertsApi.remove(widgetUlid, ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: alertKeys.list(widgetUlid) });
    },
  });
}

// ---- channels --------------------------------------------------------------

/**
 * One organization-wide list, shared by the settings panel and by every
 * channel picker — so opening a subscription dialog after visiting settings
 * costs no request.
 */
export function useChannels(enabled = true) {
  return useQuery({
    queryKey: channelKeys.all,
    queryFn: () => channelsApi.list(),
    enabled,
  });
}

export function useWhatsApp(ulid: string, enabled = true) {
  return useQuery({
    queryKey: [...channelKeys.all, ulid, 'whatsapp'],
    queryFn: () => channelsApi.whatsapp(ulid),
    enabled,
  });
}

export function useWhatsAppTemplates() {
  return useMutation({ mutationFn: channelsApi.whatsappTemplates });
}

export function useCreateChannel() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: ChannelPayload) => channelsApi.create(payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: channelKeys.all });
    },
  });
}

export function useUpdateChannel() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, payload }: { ulid: string; payload: Partial<ChannelPayload> }) =>
      channelsApi.update(ulid, payload),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: channelKeys.all });
    },
  });
}

export function useDeleteChannel() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => channelsApi.remove(ulid),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: channelKeys.all });
    },
  });
}

/**
 * A test send is a real delivery, so it moves `lastDeliveryAt`/`lastError` on
 * the row — the list is invalidated whether the send succeeded or not.
 */
export function useTestChannel() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => channelsApi.test(ulid),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: channelKeys.all });
    },
  });
}
