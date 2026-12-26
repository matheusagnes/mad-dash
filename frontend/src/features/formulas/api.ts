/** The language of the formulas, as the server knows it. It is the only one that reads them. */
import type { FieldType } from '@/features/datasets/types';
import { api } from '@/lib/http';

/** field: a value for each row. metric: over other metrics. summary: a metric of a question. */
export type FormulaKind = 'field' | 'metric' | 'summary';

export interface FormulaFunction {
  name: string;
  group: 'text' | 'number' | 'date' | 'empty' | 'summary';
  /** One with ? may be left out, and there may be more like one with …. */
  arguments: string[];
  units?: string[];
  in: FormulaKind[];
}

/** A name that a formula can use. */
export interface FormulaName {
  name: string;
  label: string;
  type: FieldType;
  metric?: boolean;
}

export interface FormulaProblem {
  message: string;
  details: { reason: string; line: number; col: number; token: string | null } & Record<
    string,
    unknown
  >;
}

export interface CheckedFormula {
  text: string;
  type: FieldType | null;
  problem: FormulaProblem | null;
}

interface Asked {
  kind: FormulaKind;
  names: FormulaName[];
  text: string;
}

export const formulasApi = {
  functions: () => api.get<FormulaFunction[]>('/api/v1/formulas/functions'),
  check: (asked: Asked) => api.post<CheckedFormula>('/api/v1/formulas/check', asked),
  draft: (asked: Asked & { ask: string }) =>
    api.post<{ text: string }>('/api/v1/formulas/draft', asked),
};
