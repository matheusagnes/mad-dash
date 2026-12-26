import { api, http } from '@/lib/http';
import {
  SEARCH_GROUPS,
  type FoundRecords,
  type SearchFilters,
  type SearchResults,
} from './types';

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

  /** Up to a hundred of each kind. */
  filtered: async (filters: SearchFilters): Promise<SearchResults> => {
    const asked = new URLSearchParams({ limit: '100' });
    if (filters.q) asked.set('q', filters.q);
    if (filters.in) asked.set('in', filters.in);
    // Nobody verifies a connection nor a collection.
    const types = filters.type || (filters.verified ? 'dashboards,widgets,datasets' : '');
    if (types) asked.set('types', types);
    if (filters.author) asked.set('author', filters.author);
    if (filters.from) asked.set('from', filters.from);
    if (filters.to) asked.set('to', filters.to);
    if (filters.verified) asked.set('verified', '1');
    return {
      ...emptySearchResults(),
      ...(await api.get<Partial<SearchResults>>(`/api/v1/search?${asked}`)),
    };
  },
};
