import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/http';

export type RowValue = string | number | boolean;
export interface RowGrant {
  user?: string;
  group?: string;
  values: RowValue[];
}
export interface RowRule {
  name: string;
  schema?: string | null;
  mode: 'all' | 'filter';
  column?: string;
  grants?: RowGrant[];
}
export interface RowPolicyDocument {
  source: { ulid: string; name: string };
  enabled: boolean;
  connectionReviewed: boolean;
  baseline: string;
  rules: RowRule[];
  invalidStoredRules: boolean;
  defaultSchema: string | null;
  schemaAvailable: boolean;
  tables: {
    name: string;
    type: string;
    eligible: boolean;
    columns: { name: string; type: string; inputKind: 'text' | 'boolean' | 'unsupported' }[];
  }[];
  members: { ulid: string; name: string; email: string; role: string; active: boolean }[];
  groups: { ulid: string; name: string }[];
}
export interface RowPolicyReview {
  reviewToken: string;
  rules: RowRule[];
  rulesCount: number;
  enabled: boolean;
  connectionReviewed: boolean;
}
export interface RowPolicyPreview {
  person: string;
  tableIndex: number;
  mode: 'filtered' | 'all' | 'administrator' | 'no_assignment' | 'no_resource_access';
  columns: { name: string; type: string }[];
  rows: unknown[][];
  meta: { limit: number; rowCount: number; truncated: boolean; truncatedCells: number };
}
export const rowPolicyPath = (source: string) => `/api/v1/datasources/${source}/row-policy`;
export function useRowPolicy(source: string) {
  return useQuery({
    queryKey: ['row-policy', source],
    queryFn: () => api.get<RowPolicyDocument>(rowPolicyPath(source)),
    // Editing must never be reset by an incidental background refresh.
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
}
export interface DraftGrant extends RowGrant {
  key: string;
  text: string;
  originalText: string;
}
export interface DraftRule extends Omit<RowRule, 'grants'> {
  key: string;
  grants: DraftGrant[];
}
export function draftGrant(grant: RowGrant): DraftGrant {
  const text = grant.values.map(String).join('\n');
  return { ...grant, key: crypto.randomUUID(), text, originalText: text };
}
export function draftRules(rules: RowRule[]): DraftRule[] {
  return rules.map((rule) => ({
    ...rule,
    key: crypto.randomUUID(),
    grants: (rule.grants ?? []).map(draftGrant),
  }));
}
export function serializeRules(rules: DraftRule[], tables: RowPolicyDocument['tables']): RowRule[] {
  return rules.map((rule) => {
    const base = { name: rule.name, schema: rule.schema ?? null, mode: rule.mode };
    if (rule.mode === 'all') return base;
    const boolean =
      tables
        .find((table) => table.name === rule.name)
        ?.columns.find((column) => column.name === rule.column)?.inputKind === 'boolean';
    return {
      ...base,
      column: rule.column ?? '',
      grants: rule.grants.map((grant) => ({
        ...(grant.user ? { user: grant.user } : grant.group ? { group: grant.group } : {}),
        // Preserve existing scalar types and multiline/empty strings until edited.
        values:
          grant.text === grant.originalText
            ? grant.values
            : grant.text
                .split(/\r?\n/)
                .filter((value) => value !== '')
                .map((value) =>
                  boolean && (value === 'true' || value === 'false') ? value === 'true' : value,
                ),
      })),
    };
  });
}
