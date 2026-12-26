import { useCallback } from 'react';
import { dashboardsApi } from '../api';

/** Brings the quotes and the weather of a dashboard, by the id of the card. Who only reads may have no others. */
export function useLiveCards(dashUlid: string, isDraft = false) {
  return useCallback(
    (item: string, locale: string) => dashboardsApi.liveOf(dashUlid, item, locale, isDraft),
    [dashUlid, isDraft],
  );
}
