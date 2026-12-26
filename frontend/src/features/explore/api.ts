/**
 * Explore's single API call: the widgets PREVIEW endpoint.
 *
 * It is the same POST /widgets/preview the builder uses — ephemeral questions
 * deliberately share the compile → guard → transport → blocks pipeline (and
 * its no-SQL-to-clients guarantee) rather than opening a second, weaker path.
 * Two things differ from the widgets client: the additive `table` input (an
 * ad-hoc question over a raw connection table) and an AbortSignal, because
 * exploring means changing your mind mid-query.
 */
import { http } from '@/lib/http';
import type { PreviewMeta, PreviewResult, WidgetKind, WidgetSpec } from '@/features/widgets/types';

export interface ExplorePreviewInput {
  kind: WidgetKind;
  /** kind=dataset source. */
  datasetUlid?: string | null;
  /** kind=table source (with `table`), and the scope of an ad-hoc question. */
  dataSourceUlid?: string | null;
  table?: string | null;
  spec: WidgetSpec;
  /** Only the first rows of a table. */
  size?: number;
}

export const exploreApi = {
  preview: async (input: ExplorePreviewInput, signal?: AbortSignal): Promise<PreviewResult> => {
    const envelope = await http<{
      block: PreviewResult['block'];
      columns: PreviewResult['columns'];
    }>('/api/v1/widgets/preview', {
      method: 'POST',
      signal,
      body: {
        kind: input.kind,
        spec: input.spec,
        ...(input.datasetUlid ? { datasetUlid: input.datasetUlid } : {}),
        ...(input.dataSourceUlid ? { dataSourceUlid: input.dataSourceUlid } : {}),
        ...(input.table ? { table: input.table } : {}),
        ...(input.size ? { reading: { size: input.size } } : {}),
      },
    });
    return {
      block: envelope.data.block,
      columns: envelope.data.columns,
      meta: (envelope.meta ?? {}) as unknown as PreviewMeta,
    };
  },
};
