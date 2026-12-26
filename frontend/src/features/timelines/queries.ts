// TanStack Query bindings for timelines & events.
//
// Every mutation invalidates BOTH the timeline lists and the widget renders:
// a marker is part of the block payload, so adding an event has to redraw the
// charts that now carry it. That is the whole reason the feature feels
// instant — you mark a deploy and the line already has it.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { dashboardsApi } from '@/features/dashboards/api';
import type { LinkOf } from '@/features/dashboards/queries';
import type { PublicLinkPayload } from '@/features/dashboards/types';
import {
  timelineEventsApi,
  timelinesApi,
  type TimelineFilters,
  type TimelineTokenPayload,
} from './api';
import type { EventPayload, TimelinePayload } from './types';

export const timelineKeys = {
  all: ['timelines'] as const,
  list: (filters: TimelineFilters) => ['timelines', 'list', filters] as const,
  links: (ulid: string) => ['timeline-links', ulid] as const,
  sites: (ulid: string) => ['timeline-sites', ulid] as const,
  tokens: (ulid: string) => ['timeline-tokens', ulid] as const,
  events: (timelineUlid?: string) => ['timelines', 'events', timelineUlid ?? 'all'] as const,
};

function useInvalidate() {
  const queryClient = useQueryClient();
  return () => {
    void queryClient.invalidateQueries({ queryKey: timelineKeys.all });
    // Markers ride INSIDE the block payload, so every chart on screen has to
    // refetch. A widget render key is ['widgets', ulid, 'render', …] — there
    // is no shared prefix across widgets, hence the predicate.
    void queryClient.invalidateQueries({
      predicate: (query) => query.queryKey[0] === 'widgets' && query.queryKey[2] === 'render',
    });
  };
}

export function useTimelines(filters: TimelineFilters = {}, enabled = true) {
  return useQuery({
    queryKey: timelineKeys.list(filters),
    queryFn: () => timelinesApi.list(filters),
    // `enabled` is load-bearing for the chart flow: a dashboard mounts one
    // MarkEventLauncher per cell, and none of them may fetch the timeline list
    // until somebody actually opens the dialog.
    enabled,
  });
}

export function useTimelineEvents(timelineUlid?: string, enabled = true) {
  return useQuery({
    queryKey: timelineKeys.events(timelineUlid),
    queryFn: () => timelineEventsApi.list(timelineUlid),
    enabled,
  });
}

export function useCreateTimeline() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (payload: TimelinePayload) => timelinesApi.create(payload),
    onSuccess: invalidate,
  });
}

export function useUpdateTimeline() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ ulid, payload }: { ulid: string; payload: Partial<TimelinePayload> }) =>
      timelinesApi.update(ulid, payload),
    onSuccess: invalidate,
  });
}

export function useDeleteTimeline() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (ulid: string) => timelinesApi.remove(ulid),
    onSuccess: invalidate,
  });
}

/** The public links of a timeline: one for anybody, and one for each customer. */
export function useTimelineLinks(ulid: string) {
  return useQuery({ queryKey: timelineKeys.links(ulid), queryFn: () => timelinesApi.links(ulid) });
}

export function useSaveTimelineLink(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: PublicLinkPayload) => timelinesApi.saveLink(ulid, payload),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: timelineKeys.links(ulid) }),
  });
}

export function useRevokeTimelineLink(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ customer }: LinkOf) => timelinesApi.revokeLink(ulid, customer),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: timelineKeys.links(ulid) }),
  });
}

export function useTimelineSites(ulid: string) {
  return useQuery({ queryKey: timelineKeys.sites(ulid), queryFn: () => timelinesApi.sites(ulid) });
}

export function useSaveTimelineSites(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (origins: string[]) => timelinesApi.saveSites(ulid, origins),
    onSuccess: (sites) => queryClient.setQueryData(timelineKeys.sites(ulid), sites),
  });
}

/** The tokens that open it inside of a site and still work. */
export function useTimelineTokens(ulid: string) {
  return useQuery({
    queryKey: timelineKeys.tokens(ulid),
    queryFn: () => timelinesApi.tokens(ulid),
  });
}

export function useCreateTimelineToken(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (payload: TimelineTokenPayload) => timelinesApi.createToken(ulid, payload),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: timelineKeys.tokens(ulid) }),
  });
}

export function useRevokeTimelineToken(ulid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (jti: string) => dashboardsApi.revokeEmbedToken(jti),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: timelineKeys.tokens(ulid) }),
  });
}

export function useCreateEvent() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ timeline, payload }: { timeline: string; payload: EventPayload }) =>
      timelineEventsApi.create(timeline, payload),
    onSuccess: invalidate,
  });
}

export function useUpdateEvent() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ ulid, payload }: { ulid: string; payload: Partial<EventPayload> }) =>
      timelineEventsApi.update(ulid, payload),
    onSuccess: invalidate,
  });
}

export function useDeleteEvent() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (ulid: string) => timelineEventsApi.remove(ulid),
    onSuccess: invalidate,
  });
}

export function useImportEvents() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: ({ timeline, csv }: { timeline: string; csv: string }) =>
      timelineEventsApi.import(timeline, csv),
    onSuccess: invalidate,
  });
}
