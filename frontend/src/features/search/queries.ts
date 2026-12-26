/**
 * Global search query layer. The term is DEBOUNCED by the caller (the palette
 * waits 250 ms after the last keystroke) and results are cached per term, so
 * backspacing through a word is answered from cache instead of re-hitting the
 * `md-search` bucket.
 */
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { searchApi } from './api';
import { SEARCH_MIN_LENGTH, type SearchFilters } from './types';

export const searchKeys = {
  all: ['search'] as const,
  term: (term: string) => [...searchKeys.all, term] as const,
};

export function useGlobalSearch(term: string, enabled = true) {
  const trimmed = term.trim();

  return useQuery({
    queryKey: searchKeys.term(trimmed),
    queryFn: () => searchApi.query(trimmed),
    enabled: enabled && trimmed.length >= SEARCH_MIN_LENGTH,
    // Results stay on screen while the next term loads — no flash of empty.
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });
}

export function useFilteredSearch(filters: SearchFilters, enabled: boolean) {
  return useQuery({
    queryKey: [...searchKeys.all, 'filtered', filters],
    queryFn: () => searchApi.filtered(filters),
    enabled,
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });
}
