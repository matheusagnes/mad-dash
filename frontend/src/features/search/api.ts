import { api } from '@/lib/http';
import { SEARCH_GROUPS, type SearchResults } from './types';

/** Every group present and empty — the shape the UI renders against. */
export function emptySearchResults(): SearchResults {
  const empty = {} as SearchResults;
  for (const group of SEARCH_GROUPS) empty[group] = [];
  return empty;
}

export const searchApi = {
  query: async (term: string): Promise<SearchResults> => {
    const results = await api.get<Partial<SearchResults>>(
      `/api/v1/search?q=${encodeURIComponent(term)}`,
    );

    // Defensive merge: a group the server omits stays an empty list.
    return { ...emptySearchResults(), ...results };
  },
};
