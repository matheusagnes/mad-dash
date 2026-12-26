import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query';
import { ApiError } from '@/lib/http';

const rules = [
  'auth.second_factor_required',
  'auth.network_refused',
  'auth.outside_hours',
  'auth.sso_required',
];

/** A rule of the organization began to keep the person out: see which one. */
function onError(error: unknown) {
  if (error instanceof ApiError && rules.includes(error.code)) {
    void queryClient.invalidateQueries({ queryKey: ['organizations', 'membership'] });
  }
}

export const queryClient: QueryClient = new QueryClient({
  queryCache: new QueryCache({ onError }),
  mutationCache: new MutationCache({ onError }),
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      refetchOnWindowFocus: false,
      retry: (failureCount, error) => {
        if (error instanceof DOMException && error.name === 'AbortError') return false;
        // What the server refused it would refuse again: the person would only
        // wait longer to read why. For a rate limit it is worse, since a
        // dashboard asks once per card and all of them would come back at once.
        if (error instanceof ApiError && error.status >= 400 && error.status < 500) {
          return false;
        }
        return failureCount < 1;
      },
    },
    mutations: {
      retry: false,
    },
  },
});
