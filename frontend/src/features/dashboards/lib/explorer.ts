import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { toast } from 'sonner';
import { questionFromWidget } from '@/features/explore/lib/from-widget';
import { encodeQuestion, QUESTION_PARAM } from '@/features/explore/lib/url-state';
import { nextStepId } from '@/features/explore/store';
import type { WidgetSpec } from '@/features/widgets/types';
import type { Point } from '@/shared/points/points';
import { opened } from '@/shared/table/reading';
import { type AskedWidget, dashboardsApi } from '../api';

/** Goes on in the explorer from a point of a card, with the filters that it was read with. */
export function useOpenInExplorer(asked: AskedWidget) {
  const { t } = useTranslation('dash');
  const navigate = useNavigate();
  return async (point: Point) => {
    try {
      const reading = Object.keys(point.at).some((name) => name.startsWith('@'))
        ? opened(asked.reading ?? {}, { at: point.at })
        : asked.reading;
      const { datasetUlid, spec } = await dashboardsApi.question({ ...asked, reading });
      const question = questionFromWidget(
        { dataset: { ulid: datasetUlid }, spec: spec as WidgetSpec },
        nextStepId,
      );
      if (question) void navigate(`/explore?${QUESTION_PARAM}=${encodeQuestion(question)}`);
    } catch {
      toast.error(t('widget.error'));
    }
  };
}
