// First-run setup — mirrors App\Services\Onboarding\OnboardingService::snapshot().

/** Steps the flow walks, in order. `invite` is explicitly optional. */
export const ONBOARDING_STEPS = ['connect', 'dashboard', 'invite'] as const;
export type OnboardingStep = (typeof ONBOARDING_STEPS)[number];

/** Steps that must be done before the flow counts as finished. */
export const REQUIRED_STEPS: OnboardingStep[] = ['connect', 'dashboard'];

/** What the workspace actually contains right now, computed server-side. */
export interface OnboardingFacts {
  hasDataSource: boolean;
  hasModel: boolean;
  hasDashboard: boolean;
  hasPublishedDashboard: boolean;
  sampleData: boolean;
  /**
   * ulid of the sample dashboard / model when this workspace has them. An
   * empty list only offers "ver exemplo" when there is genuinely an example
   * to open — a dead link to a demo nobody installed is worse than no link.
   */
  sampleDashboard: string | null;
  sampleModel: string | null;
  memberCount: number;
}

export type OnboardingIntent = 'business' | 'embed';

export interface OnboardingSnapshot {
  /** Personal preference per organization; does not grant access or complete steps. */
  intent: OnboardingIntent | null;
  /** ISO-8601 per step, or null when the flow never recorded it. */
  steps: Record<OnboardingStep, string | null>;
  startedAt: string | null;
  skippedAt: string | null;
  completedAt: string | null;
  sampleDataAt: string | null;
  /**
   * Step → done. Broader than `steps`: a step whose outcome already exists in
   * the workspace reads as done even if nobody clicked it, which is what makes
   * the checklist resumable rather than a script.
   */
  done: Record<OnboardingStep, boolean>;
  /** First step still open, or null when everything is done. */
  nextStep: OnboardingStep | null;
  facts: OnboardingFacts;
  requiredDone: boolean;
  /** The ONLY flag the auto-redirect reads. */
  shouldPrompt: boolean;
}

export interface SampleDataResult {
  dataSource: { ulid: string; name: string };
  dataset: { ulid: string; name: string };
  dashboard: { ulid: string; name: string };
  /** false when the sample was already installed — a repeat click is a no-op. */
  created: boolean;
}
