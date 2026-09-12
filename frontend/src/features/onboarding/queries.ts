/**
 * TanStack Query layer for the first-run flow.
 *
 * The snapshot is fetched once per studio session and written back from every
 * mutation's response (`setQueryData`) instead of being invalidated: each
 * endpoint already answers with the full, authoritative snapshot, so a refetch
 * would be a second round trip for data we are holding.
 */
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { browseKeys } from '@/features/browse/queries';
import { dashboardKeys } from '@/features/dashboards/queries';
import { datasetKeys } from '@/features/datasets/queries';
import { datasourceKeys } from '@/features/datasources/queries';
import { widgetKeys } from '@/features/widgets/queries';
import { onboardingApi } from './api';
import type { OnboardingIntent, OnboardingSnapshot, OnboardingStep } from './types';

export const onboardingKeys = {
  all: ['onboarding'] as const,
  snapshot: () => [...onboardingKeys.all, 'snapshot'] as const,
};

export function useOnboarding(enabled = true) {
  return useQuery({
    queryKey: onboardingKeys.snapshot(),
    queryFn: () => onboardingApi.get(),
    enabled,
    // Cheap (four indexed exists() probes) but not free, and the answer only
    // moves when the user acts — every action writes the result back.
    staleTime: 60_000,
    retry: false,
  });
}

function useSnapshotWriter() {
  const queryClient = useQueryClient();

  return (snapshot: OnboardingSnapshot) => {
    queryClient.setQueryData(onboardingKeys.snapshot(), snapshot);
  };
}

export function useStartOnboarding() {
  const write = useSnapshotWriter();

  return useMutation({
    mutationFn: () => onboardingApi.start(),
    onSuccess: write,
  });
}

export function useOnboardingIntent() {
  const write = useSnapshotWriter();
  return useMutation({
    mutationFn: (intent: OnboardingIntent | null) => onboardingApi.setIntent(intent),
    onSuccess: write,
  });
}

export function useCompleteOnboardingStep() {
  const write = useSnapshotWriter();

  return useMutation({
    mutationFn: (step: OnboardingStep) => onboardingApi.completeStep(step),
    onSuccess: write,
  });
}

export function useSkipOnboarding() {
  const write = useSnapshotWriter();

  return useMutation({
    mutationFn: () => onboardingApi.skip(),
    onSuccess: write,
  });
}

export function useResetOnboarding() {
  const write = useSnapshotWriter();

  return useMutation({
    mutationFn: () => onboardingApi.reset(),
    onSuccess: write,
  });
}

/**
 * Loads the sample warehouse. It mints a connection, two models, seven widgets
 * and a published dashboard in one call, so every list in the studio moves —
 * and the onboarding snapshot itself is re-read rather than guessed.
 */
export function useLoadSampleData() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () => onboardingApi.sampleData(),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: onboardingKeys.all });
      void queryClient.invalidateQueries({ queryKey: dashboardKeys.all });
      void queryClient.invalidateQueries({ queryKey: widgetKeys.all });
      void queryClient.invalidateQueries({ queryKey: datasetKeys.all });
      void queryClient.invalidateQueries({ queryKey: datasourceKeys.all });
      void queryClient.invalidateQueries({ queryKey: browseKeys.all });
    },
  });
}
