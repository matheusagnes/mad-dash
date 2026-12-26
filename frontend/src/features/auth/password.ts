import { useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { ApiError } from '@/lib/http';
import { authApi } from './api';

/** What this installation offers to somebody who has not signed in. It only changes on deploy. */
export function useAuthOptions() {
  return useQuery({
    queryKey: ['auth', 'sso-config'],
    queryFn: () => authApi.ssoConfig(),
    staleTime: Infinity,
    retry: false,
  });
}

/** The server decides; until it answers, the smallest one it accepts anywhere. */
export function usePasswordMin(): number {
  return useAuthOptions().data?.passwordMin ?? 8;
}

/** The first rule that a field broke, as the server names it: `min:12`, `common`. */
export function brokenRule(error: unknown, field: string): string | null {
  const rules = error instanceof ApiError ? error.details?.[field] : null;
  return Array.isArray(rules) && typeof rules[0] === 'string' ? rules[0] : null;
}

/** Why a new password was refused, or null when that is not what went wrong. */
export function passwordProblem(error: unknown, t: TFunction, field = 'password'): string | null {
  const [rule, parameter] = brokenRule(error, field)?.split(':') ?? [];
  if (rule === 'min') return t('auth:validation.passwordMin', { min: parameter });
  if (rule === 'different') return t('auth:validation.passwordDifferent');
  if (rule === 'common') return t('auth:validation.passwordCommon');
  if (rule === 'current_password') return t('auth:validation.passwordWrong');
  return null;
}

/** Any other failure of the sign-in screens. */
export function authProblem(error: unknown, t: TFunction): string {
  const code = error instanceof ApiError ? error.code : 'http.unexpected';
  const seconds = error instanceof ApiError ? error.details?.retryAfterSeconds : undefined;
  return t(`errors:${code}`, {
    defaultValue: t('errors:http.unexpected'),
    minutes: typeof seconds === 'number' ? Math.max(1, Math.ceil(seconds / 60)) : 1,
  });
}
