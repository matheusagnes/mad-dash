/** What the words of the organization mean, for its people and for the assistant. */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';

export interface Term {
  ulid: string;
  name: string;
  definition: string;
}

const BASE = '/api/v1/glossary';
export const glossaryKeys = ['glossary'];

export function useGlossary() {
  return useQuery({ queryKey: glossaryKeys, queryFn: () => api.get<Term[]>(BASE) });
}

function useWrite<T, R>(write: (value: T) => Promise<R>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: write,
    onSuccess: () => client.invalidateQueries({ queryKey: glossaryKeys }),
  });
}

/** Without a ulid it is a new term. */
export const useSaveTerm = () =>
  useWrite(({ ulid, ...term }: Omit<Term, 'ulid'> & { ulid?: string }) =>
    ulid ? api.patch<Term>(`${BASE}/${ulid}`, term) : api.post<Term>(BASE, term),
  );

export const useDeleteTerm = () => useWrite((ulid: string) => api.delete<null>(`${BASE}/${ulid}`));
