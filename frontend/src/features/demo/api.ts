import i18n from '@/app/i18n';
import { api } from '@/lib/http';
import type { SessionUser } from '@/features/auth/session-store';

export interface DemoStatus {
  expiresAt: string;
  dashboardUlid: string;
}

export interface DemoStart {
  token: string;
  user: SessionUser;
  demo: DemoStatus;
}

export const demoApi = {
  config: () =>
    api.get<{ enabled: boolean; runtimeSupported: boolean; minutes: number }>(
      '/api/v1/demo/config',
    ),
  start: () =>
    api.post<DemoStart>('/api/v1/demo/sessions', { locale: i18n.resolvedLanguage ?? 'en' }),
  reset: () => api.post<DemoStart>('/api/v1/demo/reset'),
};

export const INSTALL_URL = 'https://github.com/matheusagnes/mad-dash#quickstart';
