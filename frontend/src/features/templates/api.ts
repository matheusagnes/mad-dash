import type { ResourcePermissions } from '@/features/access/permissions';
import type { CustomerName } from '@/features/customers/api';
import { api } from '@/lib/http';

const BASE = '/api/v1/templates';

export interface Template {
  ulid: string;
  name: string;
  description: string | null;
  collection: { ulid: string; name: string } | null;
  permissions: ResourcePermissions;
  /** How many of the customers of the person have one. */
  copies: number;
  updatedAt: string | null;
}

export interface TemplateSource {
  key: string;
  name: string;
  engine: string;
}

export interface SourceChoice extends CustomerName {
  /** False for a connection that others read too. */
  own: boolean;
}

export interface TemplateCustomer {
  customer: CustomerName;
  copy: (CustomerName & { behind: boolean; updatedAt: string | null }) | null;
  /** The connection for each source of the template. Null when somebody has to choose. */
  sources: Record<string, string | null>;
  choices: Record<string, SourceChoice[]>;
  collections: CustomerName[];
}

export interface TemplateDetail extends Template {
  sources: TemplateSource[];
  customers: TemplateCustomer[];
}

export interface CopyOrder {
  customerUlid: string;
  sources?: Record<string, string>;
  collectionUlid?: string;
}

export interface CopyOutcome {
  customer: CustomerName;
  /** Kept is a copy that somebody changed, and stays as it is. */
  status: 'created' | 'updated' | 'unchanged' | 'kept' | 'refused';
  reason?: string;
  changed: string[];
  dashboard: CustomerName | null;
}

export const templatesApi = {
  list: () => api.get<Template[]>(BASE),
  show: (ulid: string) => api.get<TemplateDetail>(`${BASE}/${ulid}`),
  choose: (ulid: string, template: boolean) =>
    api.put<{ template: boolean }>(`${BASE}/${ulid}`, { template }),
  plan: (ulid: string, customers: CopyOrder[]) =>
    api.post<CopyOutcome[]>(`${BASE}/${ulid}/plan`, { customers }),
  apply: (ulid: string, customers: CopyOrder[], publish: boolean) =>
    api.post<CopyOutcome[]>(`${BASE}/${ulid}/copies`, { customers, publish }),
};
