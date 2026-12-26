import { useCallback } from 'react';
import { getBlob } from '@/lib/http';

/** Brings the pictures of a dashboard. Only who sees it may have them. */
export function usePictures(dashUlid: string, isDraft = false) {
  return useCallback(
    (picture: string) =>
      getBlob(
        `/api/v1/dashboards/${encodeURIComponent(dashUlid)}/pictures/${encodeURIComponent(picture)}${isDraft ? '?mode=draft' : ''}`,
      ),
    [dashUlid, isDraft],
  );
}
