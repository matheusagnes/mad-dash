/** What a draft is about: a model, or a connection for SQL and for a saved question. */
import type { BuilderDraft } from '../builder-store';
import type { WidgetKind } from '../types';
import { asksQuestion } from './steps';

export type WidgetScope = { datasetUlid: string } | { dataSourceUlid: string };

export function scopeOf(kind: WidgetKind, draft: BuilderDraft): WidgetScope | null {
  const { dataSourceUlid } = draft;
  const model = kind === 'sql' ? null : draft[kind];
  if (model === null || asksQuestion(model.written))
    return dataSourceUlid === null ? null : { dataSourceUlid };
  return model.datasetUlid === null ? null : { datasetUlid: model.datasetUlid };
}

export const scopeUlid = (scope: WidgetScope | null): string =>
  scope === null ? '' : 'datasetUlid' in scope ? scope.datasetUlid : scope.dataSourceUlid;
