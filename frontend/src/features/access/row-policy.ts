import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/http';

export type RowValue = string | number | boolean;
export interface RowGrant {
  user?: string;
  group?: string;
  /** Every row, whatever its value. */
  every?: boolean;
  values: RowValue[];
}
/** A column hidden from some groups, or from everybody but them. */
export interface HiddenColumn {
  column: string;
  everyone: boolean;
  groups: string[];
}
export interface RowRule {
  name: string;
  schema?: string | null;
  /** Chosen is the whole table for who is in the grants. To everybody else it is not there. */
  mode: 'all' | 'chosen' | 'filter';
  column?: string;
  /** Each person reads the rows that have the value of this attribute of theirs. */
  attribute?: string;
  grants?: RowGrant[];
  hidden?: HiddenColumn[];
}
export interface RowPolicyDocument {
  source: { ulid: string; name: string };
  enabled: boolean;
  /** The attribute of each person with their role in the database, which decides in place of the rules. */
  roleAttribute: string | null;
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
  groups: { ulid: string; name: string; part?: 'team' | 'people' }[];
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
  mode:
    | 'filtered'
    | 'all'
    | 'administrator'
    | 'no_assignment'
    | 'no_column'
    | 'no_table'
    | 'no_resource_access';
  columns: { name: string; type: string }[];
  rows: unknown[][];
  meta: { limit: number; rowCount: number; truncated: boolean; truncatedCells: boolean };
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
export interface DraftRule extends Omit<RowRule, 'grants' | 'hidden'> {
  key: string;
  grants: DraftGrant[];
  hidden: (HiddenColumn & { key: string })[];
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
    hidden: (rule.hidden ?? []).map((column) => ({ ...column, key: crypto.randomUUID() })),
  }));
}
export function serializeRules(rules: DraftRule[], tables: RowPolicyDocument['tables']): RowRule[] {
  return rules.map((rule) => {
    const base = {
      name: rule.name,
      schema: rule.schema ?? null,
      mode: rule.mode,
      ...(rule.hidden.length
        ? {
            hidden: rule.hidden.map(({ column, everyone, groups }) => ({
              column,
              everyone,
              groups,
            })),
          }
        : {}),
    };
    if (rule.mode === 'all') return base;
    if (rule.mode === 'chosen') {
      return {
        ...base,
        grants: rule.grants.map(({ user, group }) => ({
          ...(user ? { user } : { group }),
          every: true,
          values: [],
        })),
      };
    }
    const boolean =
      tables
        .find((table) => table.name === rule.name)
        ?.columns.find((column) => column.name === rule.column)?.inputKind === 'boolean';
    return {
      ...base,
      column: rule.column ?? '',
      ...(rule.attribute?.trim() ? { attribute: rule.attribute.trim() } : {}),
      grants: rule.grants.map((grant) => ({
        ...(grant.user ? { user: grant.user } : grant.group ? { group: grant.group } : {}),
        ...(grant.every ? { every: true } : {}),
        // Preserve existing scalar types and multiline/empty strings until edited.
        values: grant.every
          ? []
          : grant.text === grant.originalText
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
