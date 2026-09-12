import i18n from '@/app/i18n';
import { api } from '@/lib/http';
import type {
  OnboardingIntent,
  OnboardingSnapshot,
  OnboardingStep,
  SampleDataResult,
} from './types';

const BASE = '/api/v1/onboarding';

export const onboardingApi = {
  /** Read-only: opening the studio must never silence the prompt by itself. */
  get: () => api.get<OnboardingSnapshot>(BASE),

  /** "I opened the flow" — this is what makes the auto-redirect fire once. */
  start: () => api.post<OnboardingSnapshot>(`${BASE}/start`),

  setIntent: (intent: OnboardingIntent | null) =>
    api.post<OnboardingSnapshot>(`${BASE}/intent`, { intent }),

  completeStep: (step: OnboardingStep) => api.post<OnboardingSnapshot>(`${BASE}/steps/${step}`),

  skip: () => api.post<OnboardingSnapshot>(`${BASE}/skip`),

  reset: () => api.post<OnboardingSnapshot>(`${BASE}/reset`),

  /** Idempotent server-side: a second call answers with the same ulids. */
  sampleData: () =>
    api.post<SampleDataResult>(`${BASE}/sample-data`, {
      profile: 'business',
      locale: i18n.resolvedLanguage ?? 'en',
    }),
};
