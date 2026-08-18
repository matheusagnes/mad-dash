/**
 * The naming vocabulary the server composes generated CONTENT from.
 *
 * The API has no translation catalog of its own, and a generated widget name
 * or metric label is content the user will rename, not a UI string — so the
 * studio hands the server the words in the reader's language and the server
 * assembles "Receita por país" / "Revenue by country" and "Soma de total" /
 * "Sum of total" from them.
 *
 * Two halves, one vocabulary: {@link xrayLabels} is what X-ray needs (widget
 * titles, which are composed FROM metric labels — so it carries both halves),
 * {@link modelLabels} is the metric half alone, which is all
 * "criar modelo a partir desta tabela" builds.
 */
import type { TFunction } from 'i18next';
import type { ModelLabels, XrayLabels } from '../types';

export function modelLabels(t: TFunction): ModelLabels {
  return {
    rowCount: t('labels.rowCount'),
    sum: t('labels.sum'),
    avg: t('labels.avg'),
    of: t('labels.of'),
  };
}

export function xrayLabels(t: TFunction): XrayLabels {
  return {
    kpis: t('labels.kpis'),
    overTime: t('labels.overTime'),
    by: t('labels.by'),
    sample: t('labels.sample'),
    ...modelLabels(t),
  };
}
