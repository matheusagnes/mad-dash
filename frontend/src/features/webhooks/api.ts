import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';

export interface Webhook {
  ulid: string;
  name: string;
  /** All that is shown of the address: the rest may be a secret. */
  host: string;
  events: string[];
  enabled: boolean;
  stoppedFor: 'gone' | 'failing' | null;
  lastDeliveredAt: string | null;
  lastError: string | null;
  /** Until when the secret before this one signs too. */
  oldSecretUntil: string | null;
  createdAt: string;
  createdBy: string | null;
}

export interface WebhookDelivery {
  ulid: string;
  event: string;
  status: 'waiting' | 'delivered' | 'failed';
  attempts: number;
  httpStatus: number | null;
  error: string | null;
  nextAttemptAt: string | null;
  deliveredAt: string | null;
  createdAt: string;
  body: string;
}

export interface WebhookPayload {
  name: string;
  url?: string;
  events: string[];
}

const path = '/api/v1/webhooks';
const webhooksKey = ['webhooks'] as const;

export function useWebhooks() {
  return useQuery({
    queryKey: webhooksKey,
    queryFn: () => api.get<{ webhooks: Webhook[]; events: string[] }>(path),
  });
}

/** The answers with the secret stay out of the cache. */
export function useSaveWebhook(ulid: string | null) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: WebhookPayload) =>
      ulid === null
        ? api.post<Webhook & { secret?: string }>(path, payload)
        : api.patch<Webhook & { secret?: string }>(`${path}/${ulid}`, payload),
    gcTime: 0,
    onSuccess: () => client.invalidateQueries({ queryKey: webhooksKey }),
  });
}

export function useRenewSecret() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => api.post<Webhook & { secret: string }>(`${path}/${ulid}/secret`),
    gcTime: 0,
    onSuccess: () => client.invalidateQueries({ queryKey: webhooksKey }),
  });
}

export function useTurnWebhook() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ ulid, enabled }: { ulid: string; enabled: boolean }) =>
      api.patch<Webhook>(`${path}/${ulid}`, { enabled }),
    onSuccess: () => client.invalidateQueries({ queryKey: webhooksKey }),
  });
}

export function useDeleteWebhook() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => api.delete<null>(`${path}/${ulid}`),
    onSuccess: () => client.invalidateQueries({ queryKey: webhooksKey }),
  });
}

export function useTestWebhook() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (ulid: string) => api.post<WebhookDelivery>(`${path}/${ulid}/test`),
    onSettled: () => client.invalidateQueries({ queryKey: webhooksKey }),
  });
}

export function useDeliveries(ulid: string) {
  return useQuery({
    queryKey: [...webhooksKey, ulid, 'deliveries'],
    queryFn: () => api.get<WebhookDelivery[]>(`${path}/${ulid}/deliveries`),
    staleTime: 0,
  });
}

export function useResend(ulid: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (delivery: string) =>
      api.post<WebhookDelivery>(`${path}/${ulid}/deliveries/${delivery}/resend`),
    onSettled: () => client.invalidateQueries({ queryKey: webhooksKey }),
  });
}
