import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/http';

export interface SlackApp {
  /** Null while there is no app. */
  team: string | null;
  inChannels: boolean;
  /** What to paste in Slack to make the app. */
  manifest: string;
}

export interface MySlack {
  /** Null when the organization has no app. */
  team: string | null;
  linked: boolean;
}

export interface SlackChange {
  token?: string;
  signingSecret?: string;
  inChannels: boolean;
}

const path = '/api/v1/ai/slack';
const slackKey = ['slack'] as const;

export const useSlackApp = () =>
  useQuery({ queryKey: [...slackKey, 'app'], queryFn: () => api.get<SlackApp>(path) });

export const useMySlack = (enabled: boolean) =>
  useQuery({
    queryKey: [...slackKey, 'me'],
    queryFn: () => api.get<MySlack>(`${path}/me`),
    enabled,
  });

/** Every change is about what the other panel shows too. */
function useSlackChange<Sent, Got>(mutationFn: (sent: Sent) => Promise<Got>) {
  const client = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: () => client.invalidateQueries({ queryKey: slackKey }),
  });
}

export const useSaveSlack = () =>
  useSlackChange((change: SlackChange) => api.put<SlackApp>(path, change));
export const useRemoveSlack = () => useSlackChange(() => api.delete<null>(path));
export const useLeaveSlack = () => useSlackChange(() => api.delete<null>(`${path}/me`));
export const useSlackCode = () =>
  useMutation({ mutationFn: () => api.post<{ code: string; minutes: number }>(`${path}/me/code`) });
