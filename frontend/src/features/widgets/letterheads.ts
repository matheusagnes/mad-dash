/** The headers and footers that the reports of an organization share. */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';
import { widgetKeys } from './queries';
import type { ReportBand } from './types';

export interface Letterhead {
  ulid: string;
  name: string;
  header: ReportBand | null;
  footer: ReportBand | null;
  /** A picture as a data URI. Without one, the reports have the logo of the organization. */
  logo: string | null;
}

const BASE = '/api/v1/letterheads';
export const letterheadKeys = ['letterheads'];
export const reportPageKeys = [...widgetKeys.all, 'report-pages'];

export function useLetterheads() {
  return useQuery({ queryKey: letterheadKeys, queryFn: () => api.get<Letterhead[]>(BASE) });
}

function useWrite<T, R>(write: (value: T) => Promise<R>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: write,
    onSuccess: () => {
      // The page of the report that is being written has it.
      void client.invalidateQueries({ queryKey: reportPageKeys });
      return client.invalidateQueries({ queryKey: letterheadKeys });
    },
  });
}

/** Without a ulid it is a new one. */
export const useSaveLetterhead = () =>
  useWrite(({ ulid, ...letterhead }: Omit<Letterhead, 'ulid'> & { ulid?: string }) =>
    ulid
      ? api.patch<Letterhead>(`${BASE}/${ulid}`, letterhead)
      : api.post<Letterhead>(BASE, letterhead),
  );

export const useDeleteLetterhead = () =>
  useWrite((ulid: string) => api.delete<null>(`${BASE}/${ulid}`));
