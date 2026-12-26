/**
 * Retry policy. The rate-limit rule is the load-bearing one: a dashboard fans
 * out one request per cell, so if the bucket is empty EVERY cell retries at
 * once and the retry storm is what keeps it empty.
 */
import { describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/http';
import { queryClient } from './query-client';

const shouldRetry = (failureCount: number, error: unknown): boolean => {
  const retry = queryClient.getDefaultOptions().queries?.retry;
  if (typeof retry !== 'function') throw new Error('retry must be a predicate');
  return retry(failureCount, error as Error) as boolean;
};

const apiError = (status: number, code: string) => new ApiError(status, code, 'boom');

describe('query retry policy', () => {
  it('never retries a rate limit — the retry storm IS the problem', () => {
    expect(shouldRetry(0, apiError(429, 'rate_limit.exceeded'))).toBe(false);
  });

  it('never retries auth or permission failures', () => {
    expect(shouldRetry(0, apiError(401, 'auth.unauthenticated'))).toBe(false);
    expect(shouldRetry(0, apiError(403, 'auth.forbidden'))).toBe(false);
  });

  it('says at once what the server refused', () => {
    expect(shouldRetry(0, apiError(404, 'resource.not_found'))).toBe(false);
    expect(shouldRetry(0, apiError(422, 'params.invalid'))).toBe(false);
  });

  it('still retries an ordinary failure once', () => {
    expect(shouldRetry(0, apiError(500, 'server.error'))).toBe(true);
    expect(shouldRetry(1, apiError(500, 'server.error'))).toBe(false);
  });
});
