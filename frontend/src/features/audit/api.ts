import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { getBlob, http } from '@/lib/http';

const PATH = '/api/v1/organizations/current/audit';

export interface AuditEvent {
  id: number;
  at: string;
  action: string;
  channel: 'studio' | 'api' | 'mcp' | 'assistant' | 'embed' | 'public' | 'scim' | 'server';
  /** The name of whoever did it, at that moment. */
  actor: string | null;
  /** The same person now, while the account exists. */
  person: { ulid: string; name: string; email: string } | null;
  subject: { kind: string; ref: string | null; name: string | null } | null;
  details: Record<string, unknown>;
  ipAddress: string | null;
}

export interface AuditFilters {
  person?: string;
  action?: string;
  from?: string;
  to?: string;
}

interface Page {
  items: AuditEvent[];
  actions: string[];
  retentionDays: number;
  pages: number;
}

function query(filters: AuditFilters, more: Record<string, string>): string {
  const chosen = Object.entries({ ...filters, ...more }).filter(([, value]) => value);
  return `?${new URLSearchParams(chosen as [string, string][])}`;
}

export function useAudit(filters: AuditFilters, page: number) {
  return useQuery({
    queryKey: ['audit', filters, page],
    queryFn: async (): Promise<Page> => {
      const { data, meta } = await http<AuditEvent[]>(
        PATH + query(filters, { page: String(page) }),
      );
      return {
        items: data,
        actions: (meta?.actions as string[]) ?? [],
        retentionDays: Number(meta?.retentionDays ?? 0),
        pages: Math.max(1, Math.ceil(Number(meta?.total ?? 0) / Number(meta?.perPage ?? 1))),
      };
    },
    placeholderData: keepPreviousData,
  });
}

export const auditFile = (filters: AuditFilters, format: 'csv' | 'json') =>
  getBlob(`${PATH}/file${query(filters, { format })}`);
