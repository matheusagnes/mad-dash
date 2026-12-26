import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '@/app/i18n';
import { AppProviders } from '@/app/providers';
import { queryClient } from '@/app/query-client';
import { keepNothing, useSessionStore } from '@/features/auth/session-store';
import { setupTestServer } from '@/test/msw';
import { InsideApp } from './InsideApp';

const HOST = 'https://erp.example';
const entered: string[] = [];
let can: string[] = [];
const page = (items: object[]) => ({
  data: items,
  meta: { page: 1, perPage: 50, total: items.length, lastPage: 1 },
});
setupTestServer(
  http.post('*/api/embed/v1/session', async ({ request }) => {
    const { jwt } = (await request.json()) as { jwt: string };
    entered.push(jwt);
    if (jwt === 'bad') {
      return HttpResponse.json(
        { error: { code: 'embed.invalid_token', message: 'Invalid embed token.' } },
        { status: 401 },
      );
    }
    const expiresAt = new Date(Date.now() + 3_600_000).toISOString();
    return HttpResponse.json({ data: { token: `token-of-${jwt}`, expiresAt, can } });
  }),
  http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({
      data: {
        user: { ulid: 'U1', name: 'Pia', email: 'pia@one.example', locale: 'en', timezone: 'UTC' },
        organizations: [{ ulid: 'O1', name: 'One', role: 'viewer', current: true, can }],
      },
    }),
  ),
  http.get('*/api/v1/collections', () =>
    HttpResponse.json({
      data: [{ ulid: 'C1', name: 'Finance', parent: null, parentUlid: null, color: null }],
    }),
  ),
  http.get('*/api/v1/dashboards', () =>
    HttpResponse.json(page([{ ulid: 'D1', name: 'Sales', description: null, favorite: false }])),
  ),
);

const told: Array<Record<string, unknown>> = [];
const host = {
  postMessage: (message: Record<string, unknown>) => void told.push(message),
} as unknown as Window;
const says = (message: object, origin = HOST) =>
  act(async () => {
    window.dispatchEvent(
      new MessageEvent('message', { data: { v: 1, ...message }, origin, source: host }),
    );
  });

beforeEach(() => {
  can = [];
  entered.length = told.length = 0;
  keepNothing();
  vi.spyOn(window, 'parent', 'get').mockReturnValue(host);
});
afterEach(() => {
  vi.restoreAllMocks();
  queryClient.clear();
  useSessionStore.setState({ phase: 'unauthed', token: null, user: null });
});

const open = () =>
  render(
    <AppProviders>
      <InsideApp />
    </AppProviders>,
  );

describe('the pages of a person inside of another system', () => {
  it('shows the folders only when the session has them, and keeps no token in the browser', async () => {
    can = ['browse'];
    open();
    await says({ type: 'host:enter', jwt: 'one', locale: 'en' });
    expect(await screen.findByRole('link', { name: /Sales/ })).toHaveAttribute(
      'href',
      '/dashboards/D1',
    );
    expect(screen.getByRole('link', { name: 'Finance' })).toBeInTheDocument();
    expect(entered).toEqual(['one']);
    expect(told.map(({ type }) => type)).toContain('embed:loaded');
    expect(JSON.stringify([{ ...localStorage }, { ...sessionStorage }])).not.toContain('token-of');
  });

  it('looks for nothing without them', async () => {
    open();
    await says({ type: 'host:enter', jwt: 'one', locale: 'en' });
    expect(await screen.findByText('Choose a dashboard on this page.')).toBeInTheDocument();
    expect(screen.queryByRole('searchbox')).not.toBeInTheDocument();
  });

  it('says that it did not work, and works with the next word', async () => {
    can = ['browse'];
    open();
    await says({ type: 'host:enter', jwt: 'bad', locale: 'en' });
    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(told).toContainEqual(
      expect.objectContaining({ type: 'embed:error', code: 'embed.invalid_token' }),
    );
    await says({ type: 'host:enter', jwt: 'two', locale: 'en' });
    expect(await screen.findByRole('link', { name: /Sales/ })).toBeInTheDocument();
  });

  it('changes the session under what the person is doing', async () => {
    can = ['browse'];
    open();
    await says({ type: 'host:enter', jwt: 'one', locale: 'en' });
    await userEvent.type(await screen.findByRole('searchbox'), 'sal');
    await says({ type: 'host:enter', jwt: 'two', locale: 'en' });
    await waitFor(() => expect(useSessionStore.getState().token).toBe('token-of-two'));
    expect(screen.getByRole('searchbox')).toHaveValue('sal');
  });
});
