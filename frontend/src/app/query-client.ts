import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query';
import { isAuthStatus } from '@/lib/auth-error';
import { ApiError } from '@/lib/http';

/** The organization began to ask for a second factor: see who is missing one again. */
function onError(error: unknown) {
  if (error instanceof ApiError && error.code === 'auth.second_factor_required') {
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
        // Never retry auth/permission failures — the 401/419 funnel already
        // dropped the session; retrying only spams the API.
        if (error instanceof ApiError && (isAuthStatus(error.status) || error.status === 403)) {
          return false;
        }
        // Never retry a rate limit either. A dashboard fans out one request per
        // cell, so if the bucket is empty EVERY cell retries at once and the
        // retry storm is what keeps it empty. 429 means "come back later", and
        // the user's own refresh is the right "later".
        if (error instanceof ApiError && error.status === 429) {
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
