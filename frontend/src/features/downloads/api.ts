import { useQuery } from '@tanstack/react-query';
import { organizationKeys, MEMBERSHIP_STALE_MS } from '@/features/organizations/queries';
import { organizationsApi } from '@/features/organizations/api';
import { api, ApiError, errorKey } from '@/lib/http';
import i18n from '@/app/i18n';
import { toast } from '@/shared/ui/sonner';

export interface Download {
  format: 'csv' | 'xlsx' | 'png' | 'pdf';
  widget?: string;
  dashboard?: string;
  /** What is being edited, and not what readers see. */
  mode?: 'draft';
}

/** Whether to show the buttons. The API is what refuses. */
export function useMayDownload(): boolean {
  const query = useQuery({
    queryKey: organizationKeys.membership(),
    queryFn: () => organizationsApi.membership(),
    staleTime: MEMBERSHIP_STALE_MS,
  });

  return query.data?.organizations.find((one) => one.current)?.downloads !== false;
}

/** Asks before the browser makes a file of what is on the screen, which leaves a trail. */
export const askDownload = (file: Download) => api.post<undefined>('/api/v1/downloads', file);

/** Asks and makes it, or tells why not. */
export async function download(
  file: Download,
  make: () => void | Promise<unknown>,
  failed: string,
): Promise<void> {
  try {
    await askDownload(file);
    await make();
  } catch (error) {
    toast.error(
      error instanceof ApiError
        ? i18n.t(`errors:${errorKey(error)}`, { defaultValue: failed })
        : failed,
    );
  }
}
