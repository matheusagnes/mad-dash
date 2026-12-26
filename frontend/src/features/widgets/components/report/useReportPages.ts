import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { widgetsApi } from '../../api';
import { draftSpec, useBuilderStore } from '../../builder-store';
import { stableStringify } from '../../lib/spec-hash';
import { widgetKeys } from '../../queries';

/** The first page of the report in the editor, a moment after the last change. */
export function useReportPages(enabled: boolean) {
  const { i18n } = useTranslation();
  const kind = useBuilderStore((s) => s.kind);
  const draft = useBuilderStore((s) => s.draft);
  const input = useMemo(
    () => ({
      kind,
      name: draft.name,
      locale: i18n.language,
      spec: draftSpec(draft, kind),
      ...(kind === 'sql'
        ? { dataSourceUlid: draft.dataSourceUlid ?? '' }
        : { datasetUlid: draft.model.datasetUlid ?? '' }),
    }),
    [kind, draft, i18n.language],
  );
  const [asked, setAsked] = useState(input);
  useEffect(() => {
    const later = setTimeout(() => setAsked(input), 700);
    return () => clearTimeout(later);
  }, [input]);
  return useQuery({
    queryKey: [...widgetKeys.all, 'report-pages', stableStringify(asked)],
    queryFn: async ({ signal }) => (await widgetsApi.previewReport(asked, signal)).data,
    enabled,
    placeholderData: keepPreviousData,
    staleTime: 60_000,
    gcTime: 5 * 60_000, // they are images
    retry: false,
  });
}
