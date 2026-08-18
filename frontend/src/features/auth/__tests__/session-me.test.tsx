/**
 * `/auth/me` has two consumers — the session store (who is signed in) and
 * useCurrentRole (what role they hold) — and it used to be requested twice on
 * every page load. Both now go through ONE query in the shared client.
 */
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { expect, it } from 'vitest';
import { queryClient } from '@/app/query-client';
import { useCurrentRole } from '@/features/organizations/queries';
import { setupTestServer } from '@/test/msw';
import { useSessionStore } from '../session-store';

const ME = '*/api/v1/auth/me';

let calls = 0;

const server = setupTestServer(
  http.get(ME, () => {
    calls += 1;
    return HttpResponse.json({
      data: {
        user: { ulid: 'usr_1', name: 'Demo', email: 'demo@mad-dash.dev' },
        organizations: [{ ulid: 'org_1', name: 'Demo', slug: 'demo', role: 'admin', current: true }],
      },
    });
  }),
);

function RoleProbe() {
  const { role, isPending } = useCurrentRole();
  return <span>{isPending ? 'pending' : (role ?? 'none')}</span>;
}

it('resolves the session and the role from a single /auth/me request', async () => {
  server.resetHandlers();
  sessionStorage.setItem('md.session.token', 'tok_1');
  useSessionStore.setState({ token: 'tok_1', user: null, phase: 'resolving' });

  await useSessionStore.getState().bootstrap();

  expect(useSessionStore.getState().phase).toBe('authed');
  expect(useSessionStore.getState().user?.email).toBe('demo@mad-dash.dev');
  expect(calls).toBe(1);

  // The role consumer mounts afterwards and finds the answer already cached.
  render(
    <QueryClientProvider client={queryClient}>
      <RoleProbe />
    </QueryClientProvider>,
  );

  expect(await screen.findByText('admin')).toBeInTheDocument();
  expect(calls).toBe(1);
});
