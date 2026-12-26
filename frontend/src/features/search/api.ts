import { api, http } from '@/lib/http';
import { SEARCH_GROUPS, type FoundRecords, type SearchResults } from './types';

/** Every group present and empty — the shape the UI renders against. */
export function emptySearchResults(): SearchResults {
  const empty = {} as SearchResults;
  for (const group of SEARCH_GROUPS) empty[group] = [];
  return empty;
}

export const searchApi = {
  records: async (term: string, signal?: AbortSignal) => {
    const answer = await http<FoundRecords[]>(
      `/api/v1/search/records?q=${encodeURIComponent(term)}`,
      { method: 'GET', signal },
    );
    // Not whole when a database took too long, or there are more models than fit.
    return { records: answer.data, whole: answer.meta?.whole !== false };
  },

  query: async (term: string): Promise<SearchResults> => {
    const results = await api.get<Partial<SearchResults>>(
      `/api/v1/search?q=${encodeURIComponent(term)}`,
    );

    // Defensive merge: a group the server omits stays an empty list.
    return { ...emptySearchResults(), ...results };
  },
};
