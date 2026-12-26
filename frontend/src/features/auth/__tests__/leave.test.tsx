/** @vitest-environment jsdom */
import { HttpResponse, http } from 'msw';
import { afterEach, expect, it, vi } from 'vitest';
import { setupTestServer } from '@/test/msw';
import { leave } from '../leave';
import { useSessionStore } from '../session-store';

const server = setupTestServer();
const assign = vi.fn();
vi.stubGlobal('location', { ...window.location, assign });
afterEach(() => assign.mockClear());

const open = () => useSessionStore.setState({ token: 'one' });

it('goes to the provider that the session began with', async () => {
  open();
  server.use(
    http.post('*/api/v1/auth/logout', () =>
      HttpResponse.json({ data: { providerUrl: 'https://idp.example.test/slo?SAMLRequest=a' } }),
    ),
  );
  await leave();
  expect(useSessionStore.getState().token).toBeNull();
  expect(assign).toHaveBeenCalledWith('https://idp.example.test/slo?SAMLRequest=a');
});

it.each([204, 500])('only leaves here after a %s', async (status) => {
  open();
  server.use(http.post('*/api/v1/auth/logout', () => new HttpResponse(null, { status })));
  await leave();
  expect(useSessionStore.getState().token).toBeNull();
  expect(assign).not.toHaveBeenCalled();
});
