import { api } from '@/lib/http';

export interface IntegrationReport {
  version: number;
  widgets: { ulid: string; name: string; parameters: string[] }[];
  parameters: { name: string; complete: boolean; missing: string[] }[];
}
export interface PreviewSession {
  token: string;
  jti: string;
  expiresIn: number;
}
export const integrationApi = {
  report: (dashboard: string) =>
    api.get<IntegrationReport>(`/api/v1/dashboards/${dashboard}/integration`),
  preview: (dashboard: string, parameter: string, values: [string, string], version: number) =>
    api.post<{ version: number; sessions: PreviewSession[] }>(
      `/api/v1/dashboards/${dashboard}/integration-preview`,
      { parameter, values, version },
    ),
  revoke: (jti: string) => api.delete(`/api/v1/embed-tokens/${jti}`),
};
