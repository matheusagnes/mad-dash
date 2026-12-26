import { ApiError, api } from '@/lib/http';
import type { Brand } from '@/shared/look';

const BASE = '/api/v1/customers';

export interface CustomerName {
  ulid: string;
  name: string;
}

export interface CustomerPerson {
  ulid: string;
  name: string;
  email: string;
}

export interface Customer extends CustomerName {
  /** How the systems of the organization know it, in the tables with the rows of many. */
  code: string | null;
  archivedAt: string | null;
  /** How its people see the product: the brand of the organization with this one over it. */
  brand: Brand | null;
  counts: { dashboards: number; collections: number; dataSources: number };
  team: CustomerPerson[];
  people: CustomerPerson[];
  /** Deliveries that stopped when it was archived, and that nobody turned on again. */
  waiting: number;
  createdAt: string | null;
}

export interface PausedDelivery extends CustomerName {
  kind: 'alert' | 'outlet' | 'subscription';
}

export interface CustomerDetail extends Customer {
  /** What it has of its own. The files are ULIDs, and empty is the one of the organization. */
  own: { accent: string; logo: string; logoDark: string };
  /** Whether its people take results out in files. */
  downloads: boolean;
  collections: CustomerName[];
  dataSources: CustomerName[];
  paused: PausedDelivery[];
}

export interface CustomerPayload {
  name?: string;
  code?: string | null;
  accent?: string | null;
  logo?: string | null;
  logoDark?: string | null;
  downloads?: boolean;
}

export const customersApi = {
  list: () => api.get<Customer[]>(BASE),
  show: (ulid: string) => api.get<CustomerDetail>(`${BASE}/${ulid}`),
  create: (payload: CustomerPayload) => api.post<CustomerDetail>(BASE, payload),
  update: (ulid: string, payload: CustomerPayload) =>
    api.patch<CustomerDetail>(`${BASE}/${ulid}`, payload),
  remove: (ulid: string) => api.delete<void>(`${BASE}/${ulid}`),
  archive: (ulid: string) => api.post<CustomerDetail>(`${BASE}/${ulid}/archive`),
  reopen: (ulid: string) => api.post<CustomerDetail>(`${BASE}/${ulid}/reopen`),
  resume: (ulid: string, chosen: string[]) =>
    api.post<CustomerDetail>(`${BASE}/${ulid}/resume`, { chosen }),
  setTeam: (ulid: string, userIds: string[]) =>
    api.put<CustomerDetail>(`${BASE}/${ulid}/team`, { userIds }),
  /** Nothing comes back when they were already of another customer: there is no invitation. */
  invite: (ulid: string, email: string) =>
    api.post<{ email: string } | undefined>(`${BASE}/${ulid}/people`, { email }),
  removePerson: (ulid: string, person: string) =>
    api.delete<void>(`${BASE}/${ulid}/people/${person}`),
};

/** What the people of a customer would read every row of. Without tables, it is all of them. */
export interface SharedRows {
  dataSource: CustomerName;
  customer: CustomerName;
  tables?: string[];
}

/** What the server wants somebody to confirm, or null when the error is about something else. */
export function sharedRowsOf(error: unknown): SharedRows[] | null {
  if (!(error instanceof ApiError) || error.details?.reason !== 'shared_rows') return null;
  return (error.details.opens as SharedRows[] | undefined) ?? [];
}

/** The rule that a field broke, as in `{name: ['unique']}`. */
export function brokenRule(error: unknown, field: string): string | undefined {
  const rules = error instanceof ApiError ? error.details?.[field] : undefined;
  return Array.isArray(rules) && typeof rules[0] === 'string' ? rules[0] : undefined;
}
