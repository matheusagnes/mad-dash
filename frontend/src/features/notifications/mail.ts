import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { ApiError, api } from '@/lib/http';

const PATH = '/api/v1/organizations/current/mail';
const KEY = ['organization', 'mail'] as const;

export const MAIL_STYLES = ['separate', 'cc', 'bcc'] as const;
export const MAIL_ENCRYPTIONS = ['starttls', 'tls', 'none'] as const;

export interface MailServer {
  host: string;
  port: number;
  encryption: (typeof MAIL_ENCRYPTIONS)[number];
  username: string;
  hasPassword: boolean;
  senderAddress: string;
}

export interface MailSettings {
  senderName: string | null;
  replyTo: string | null;
  style: (typeof MAIL_STYLES)[number];
  /** The only ones that may receive, beside the members. Empty is for any. */
  domains: string[];
  /** Null is for the server of the installation. */
  server: MailServer | null;
}

export type MailPayload = Omit<MailSettings, 'server'> & {
  server: (Omit<MailServer, 'hasPassword'> & { password?: string }) | null;
};

export const useMailSettings = () =>
  useQuery({ queryKey: KEY, queryFn: () => api.get<MailSettings>(PATH) });

export function useSaveMail() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: MailPayload) => api.put<MailSettings>(PATH, payload),
    onSuccess: (saved) => client.setQueryData(KEY, saved),
  });
}

export const useTestMail = () =>
  useMutation({
    mutationFn: (payload: MailPayload) =>
      api.post<{ ok: boolean; error: string | null; to: string }>(`${PATH}/test`, payload),
  });

/** Why some addresses were not saved, or null when that is not what went wrong. */
export function refusedRecipients(error: unknown, t: TFunction): string | null {
  if (!(error instanceof ApiError) || error.details?.reason !== 'domain_not_approved') return null;
  const list = (value: unknown) => (Array.isArray(value) ? value.join(', ') : '');
  return t('channels:mail.refused', {
    refused: list(error.details.refused),
    domains: list(error.details.domains),
  });
}
